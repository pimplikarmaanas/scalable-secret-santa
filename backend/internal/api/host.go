package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // the Lambda image may not have zoneinfo
	"unicode/utf8"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/draw"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

const (
	loginLinkLifetime = 15 * time.Minute
	signInEmailEvery  = time.Minute // at most one sign-in email per address per minute
	sessionLifetime   = 30 * 24 * time.Hour
	inviteMinLifetime = 90 * 24 * time.Hour
	inviteAfterEvent  = 30 * 24 * time.Hour
)

const (
	dateLayout = "2006-01-02"
	timeLayout = "15:04"
)

func text(field, value string, maxLen int, required bool) (string, error) {
	value = strings.TrimSpace(value)
	if required && value == "" {
		return "", badRequest(field + " is required")
	}
	if utf8.RuneCountInString(value) > maxLen {
		return "", badRequest(field + " is too long")
	}
	return value, nil
}

func emailAddress(value string) (string, error) {
	value = auth.NormalizeEmail(value)
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address != value || len(value) > 254 {
		return "", badRequest("email is not a valid address")
	}
	return value, nil
}

// --- email sign-in ---

func startEmailSignIn(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		Email string `json:"email"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	email, err := emailAddress(in.Email)
	if err != nil {
		return Response{}, err
	}
	// Always the same answer, so the endpoint doesn't reveal anything or get
	// used to flood someone's inbox.
	accepted := jsonResponse(http.StatusAccepted, map[string]string{"status": "sent"})

	rateKey := "signin#" + email
	ok, err := s.Store.AllowOnce(ctx, rateKey, signInEmailEvery)
	if err != nil || !ok {
		return accepted, err
	}
	token := auth.NewToken(auth.LoginPrefix)
	job := jobs.New(jobs.SignIn)
	job.Email, job.Link = email, s.SiteURL+"/signin?token="+token
	err = s.Store.PutLogin(ctx, token, email, s.now().Add(loginLinkLifetime))
	if err == nil {
		err = s.Queue.Enqueue(ctx, job)
	}
	if err != nil {
		// Nothing was sent, so let them ask again right away.
		if clearErr := s.Store.ClearRate(ctx, rateKey); clearErr != nil {
			s.Log.ErrorContext(ctx, "could not clear sign-in rate limit", "error", clearErr)
		}
		return Response{}, err
	}
	return accepted, nil
}

func verifyEmailSignIn(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		Token string `json:"token"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	invalid := apiErr(http.StatusUnauthorized, "UNAUTHORIZED", "sign-in link is invalid, used or expired")
	if !strings.HasPrefix(in.Token, auth.LoginPrefix) {
		return Response{}, invalid
	}
	email, err := s.Store.ConsumeLogin(ctx, in.Token)
	if errors.Is(err, store.ErrNotFound) {
		return Response{}, invalid
	}
	if err != nil {
		return Response{}, err
	}
	h := models.Host{ID: auth.HostID(email), Email: email, Provider: models.ProviderEmail}
	if err := s.Store.PutHost(ctx, h); err != nil {
		return Response{}, err
	}
	// Pick up a name saved earlier, so the page knows whether to ask for one.
	if h, err = s.Store.GetHost(ctx, h.ID); err != nil {
		return Response{}, err
	}
	h.Provider = models.ProviderEmail
	return s.startSession(ctx, h)
}

// startSession gives a signed-in host a 30-day ses_ token. Email links and
// Google sign-in both end here.
func (s *Server) startSession(ctx context.Context, h models.Host) (Response, error) {
	session := auth.NewToken(auth.SessionPrefix)
	expires := s.now().Add(sessionLifetime)
	if err := s.Store.PutSession(ctx, session, h, expires); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"sessionToken": session,
		"expiresAt":    expires.Format(time.RFC3339),
		"host":         h,
	}), nil
}

// googleSignIn trades a Google ID token for a session. Google's tokens last an
// hour, so a page that kept sending them would sign the host out mid-task.
func googleSignIn(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		IDToken string `json:"idToken"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	if !auth.IsJWT(in.IDToken) {
		return Response{}, errHostSignIn
	}
	h, err := s.Google.Verify(ctx, in.IDToken)
	if err != nil {
		s.Log.WarnContext(ctx, "google token rejected", "error", err)
		return Response{}, errHostSignIn
	}
	if err := s.Store.PutHost(ctx, h); err != nil {
		return Response{}, err
	}
	// The saved profile has the name the host chose, if any.
	if h, err = s.Store.GetHost(ctx, h.ID); err != nil {
		return Response{}, err
	}
	h.Provider = models.ProviderGoogle
	return s.startSession(ctx, h)
}

// authMe saves the profile on a Google sign-in and returns it as stored, with
// the name the host chose. An empty name means the page should ask for one.
func authMe(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.host.Provider == models.ProviderGoogle {
		if err := s.Store.PutHost(ctx, c.host); err != nil {
			return Response{}, err
		}
	}
	h, err := s.Store.GetHost(ctx, c.host.ID)
	if errors.Is(err, store.ErrNotFound) {
		h, err = c.host, nil
	}
	if err != nil {
		return Response{}, err
	}
	h.Provider = c.host.Provider
	return jsonResponse(http.StatusOK, map[string]any{"host": h}), nil
}

// updateAuthMe sets the name guests see ("hosted by …").
func updateAuthMe(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	name, err := text("name", in.Name, 100, true)
	if err != nil {
		return Response{}, err
	}
	if err := s.Store.PutHost(ctx, c.host); err != nil { // a Google host may not have a profile yet
		return Response{}, err
	}
	before, err := s.Store.GetHost(ctx, c.host.ID)
	if err != nil {
		return Response{}, err
	}
	h, err := s.Store.SetHostName(ctx, c.host.ID, name)
	if err != nil {
		return Response{}, err
	}
	s.renameHostInEvents(ctx, h, before.Name)
	h.Provider = c.host.Provider
	return jsonResponse(http.StatusOK, map[string]any{"host": h}), nil
}

// renameHostInEvents carries a new host name over to the host's own entry in
// each of their events (they're often a guest too), where that entry still has
// the old name. The name change itself is already saved, so a failure here is
// only logged.
func (s *Server) renameHostInEvents(ctx context.Context, h models.Host, oldName string) {
	if oldName == "" || oldName == h.Name {
		return
	}
	evs, err := s.Store.ListEvents(ctx, h.ID)
	if err != nil {
		s.Log.WarnContext(ctx, "could not list events to rename the host", "error", err)
		return
	}
	for _, ev := range evs {
		if _, err := s.Store.RenameParticipantByEmail(ctx, ev.ID, h.Email, oldName, h.Name); err != nil {
			s.Log.WarnContext(ctx, "could not rename the host in an event", "eventId", ev.ID, "error", err)
		}
	}
}

func signOut(s *Server, ctx context.Context, c *call) (Response, error) {
	if strings.HasPrefix(c.hostToken, auth.SessionPrefix) {
		if err := s.Store.DeleteSession(ctx, c.hostToken); err != nil {
			return Response{}, err
		}
	}
	return noContent(), nil
}

// --- events ---

// eventInput is the body of POST and PATCH /v1/events. In a PATCH, a field
// left out stays as it is and "" clears it; name can't be cleared.
type eventInput struct {
	Name          *string `json:"name"`
	Date          *string `json:"date"`
	Time          *string `json:"time"`
	TimeZone      *string `json:"timeZone"`
	Location      *string `json:"location"`
	Virtual       *bool   `json:"virtual"`
	CallURL       *string `json:"callUrl"`
	Budget        *string `json:"budget"`
	Notes         *string `json:"notes"`
	VideoRequired *bool   `json:"videoRequired"`
}

// apply validates each field in the input, copies it onto ev, and returns the
// stored attribute names it set. It then checks the fields fit together.
// A new or changed date can't be in the past; an event's own date may stay
// after it has passed, so its other details can still be edited.
func (in eventInput) apply(ev *models.Event, now time.Time) ([]string, error) {
	var set []string
	savedDate := ev.Date
	for _, f := range []struct {
		dst        *string
		src        *string
		name, attr string
		max        int
	}{
		{&ev.Name, in.Name, "name", "name", 100},
		{&ev.Date, in.Date, "date", "date", 10},
		{&ev.Time, in.Time, "time", "time", 5},
		{&ev.TimeZone, in.TimeZone, "timeZone", "timeZone", 64},
		{&ev.Location, in.Location, "location", "location", 200},
		{&ev.CallURL, in.CallURL, "callUrl", "callUrl", 500},
		{&ev.Budget, in.Budget, "budget", "budget", 50},
		{&ev.Notes, in.Notes, "notes", "notes", 2000},
	} {
		if f.src == nil {
			continue
		}
		v, err := text(f.name, *f.src, f.max, false)
		if err != nil {
			return nil, err
		}
		*f.dst = v
		set = append(set, f.attr)
	}
	for _, f := range []struct {
		dst  *bool
		src  *bool
		attr string
	}{
		{&ev.Virtual, in.Virtual, "virtual"},
		{&ev.VideoRequired, in.VideoRequired, "videoRequired"},
	} {
		if f.src != nil {
			*f.dst = *f.src
			set = append(set, f.attr)
		}
	}
	if err := validateEvent(*ev); err != nil {
		return nil, err
	}
	if ev.Date != "" && ev.Date != savedDate && ev.Date < earliestToday(now) {
		return nil, badRequest("date can't be in the past")
	}
	return set, nil
}

// earliestToday is today's date where the calendar is furthest behind
// (UTC-12). The host's own zone isn't known when there's no time, so a date
// counts as past only once it has ended everywhere: a host east of UTC is
// never refused today.
func earliestToday(now time.Time) string {
	return now.In(time.FixedZone("UTC-12", -12*60*60)).Format(dateLayout)
}

// validateEvent checks the event's details as a whole, after an edit.
func validateEvent(ev models.Event) error {
	if ev.Name == "" {
		return badRequest("name is required")
	}
	if ev.Date != "" {
		if _, err := time.Parse(dateLayout, ev.Date); err != nil {
			return badRequest("date must be YYYY-MM-DD")
		}
	}
	if ev.Time != "" {
		if _, err := time.Parse(timeLayout, ev.Time); err != nil {
			return badRequest("time must be HH:MM (24-hour)")
		}
		if ev.Date == "" {
			return badRequest("time needs a date")
		}
		if ev.TimeZone == "" {
			return badRequest("time needs a timeZone")
		}
	}
	if ev.TimeZone != "" {
		// LoadLocation accepts "Local" and "" too; neither means anything to guests.
		if _, err := time.LoadLocation(ev.TimeZone); err != nil || ev.TimeZone == "Local" {
			return badRequest("timeZone must be an IANA name like America/New_York")
		}
		if ev.Time == "" {
			return badRequest("timeZone needs a time")
		}
	}
	if ev.CallURL != "" {
		u, err := url.Parse(ev.CallURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return badRequest("callUrl must be an http or https link")
		}
	}
	return nil
}

func createEvent(s *Server, ctx context.Context, c *call) (Response, error) {
	var in eventInput
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ev := models.Event{
		ID: auth.NewID("evt_"), HostID: c.host.ID,
		Status: models.StatusDraft, CreatedAt: s.now().Format(time.RFC3339),
	}
	if _, err := in.apply(&ev, s.now()); err != nil {
		return Response{}, err
	}
	if err := s.Store.CreateEvent(ctx, ev); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusCreated, map[string]any{"event": ev}), nil
}

// updateEvent changes the event's details. It works in any status: the draw,
// pairs and videos don't depend on them. If when, where or the budget changed,
// every invited guest is emailed the new details.
func updateEvent(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	var in eventInput
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	before := ev
	set, err := in.apply(&ev, s.now())
	if err != nil {
		return Response{}, err
	}
	// Mark the guests' emails as owed in the same write as the change, so a
	// failure to queue them is retried by the next save.
	if guestDetails(before) != guestDetails(ev) {
		ev.DetailEmailsPending = auth.NewID("upd_")
		set = append(set, "detailEmailsPending")
	}
	saved := ev
	if len(set) > 0 {
		if saved, err = s.Store.UpdateEventDetails(ctx, ev, set); err != nil {
			return Response{}, err
		}
	}
	queued := 0
	if saved.DetailEmailsPending != "" {
		if queued, err = s.emailDetailsChanged(ctx, saved); err != nil {
			return Response{}, err
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{"event": saved, "emailsQueued": queued}), nil
}

// eventDetails are the parts of an event that guests are emailed about when
// they change. Name, notes and videoRequired aren't: guests see those on the page.
type eventDetails struct {
	Date, Time, TimeZone, Location, CallURL, Budget string
	Virtual                                         bool
}

func guestDetails(ev models.Event) eventDetails {
	return eventDetails{ev.Date, ev.Time, ev.TimeZone, ev.Location, ev.CallURL, ev.Budget, ev.Virtual}
}

// emailDetailsChanged emails every participant who has been sent an invite
// about the edit ev.DetailEmailsPending. Anyone not invited yet will see the
// new details in their invite. The worker reads the event when it sends, so a
// burst of edits all show the latest.
func (s *Server) emailDetailsChanged(ctx context.Context, ev models.Event) (int, error) {
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return 0, err
	}
	var js []jobs.Job
	for _, p := range ps {
		if p.InvitedAt != "" {
			j := drawJob(jobs.EventUpdated, ev.ID, p.ID)
			j.ID = "updated-" + ev.DetailEmailsPending + "-" + p.ID // a retry sends once
			js = append(js, j)
		}
	}
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return 0, err
	}
	if err := s.Store.ClearDetailEmailsPending(ctx, ev.ID, ev.DetailEmailsPending); err != nil {
		// The next save queues them again; the fixed job IDs stop a second send.
		s.Log.ErrorContext(ctx, "detail emails queued but not marked", "eventId", ev.ID, "error", err)
	}
	return len(js), nil
}

func listEvents(s *Server, ctx context.Context, c *call) (Response, error) {
	evs, err := s.Store.ListEvents(ctx, c.host.ID)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"events": evs}), nil
}

// deleteEvent removes the event, everyone in it, their links, notes and
// videos. Guests aren't emailed. Queued emails for it are dropped by the
// worker, which skips jobs whose event is gone.
func deleteEvent(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	// Videos first: if that fails the event is still there to delete again.
	// Anything the records don't name (an upload still arriving, say) is
	// dropped by the transcoder and expires under the bucket's rules.
	vs, err := s.Store.ListVideos(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	var keys []string
	for _, v := range vs {
		keys = append(keys, v.Files()...)
	}
	if err := s.deleteVideoFiles(ctx, keys, true); err != nil {
		return Response{}, err
	}
	if err := s.Store.DeleteEvent(ctx, ev.ID); err != nil {
		return Response{}, err
	}
	return noContent(), nil
}

// ownedEvent loads the event in the path. Someone else's event is a 404, not a 403,
// so event IDs can't be probed.
func ownedEvent(s *Server, ctx context.Context, c *call) (models.Event, error) {
	ev, err := s.Store.GetEvent(ctx, c.params["eventId"])
	if err == nil && ev.HostID != c.host.ID {
		err = store.ErrNotFound
	}
	return ev, err
}

func getEvent(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	// Participant JSON never includes pairs: the host doesn't see who has whom.
	return jsonResponse(http.StatusOK, map[string]any{"event": ev, "participants": ps}), nil
}

// --- participants ---

func addParticipant(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	var in struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	p := models.Participant{ID: auth.NewID("p_"), EventID: ev.ID}
	if p.Name, err = text("name", in.Name, 100, true); err != nil {
		return Response{}, err
	}
	if p.Email, err = emailAddress(in.Email); err != nil {
		return Response{}, err
	}
	if ev.Status != models.StatusDraft {
		return Response{}, errEventLocked
	}
	if ev.ParticipantCount >= models.MaxParticipants {
		return Response{}, errEventFull
	}
	if err := s.Store.AddParticipant(ctx, p); err != nil {
		return Response{}, participantError(err)
	}
	return jsonResponse(http.StatusCreated, map[string]any{"participant": p}), nil
}

func removeParticipant(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	p, err := s.Store.GetParticipant(ctx, ev.ID, c.params["participantId"])
	if err != nil {
		return Response{}, err
	}
	if ev.Status != models.StatusDraft {
		return Response{}, errEventLocked
	}
	if err := s.Store.RemoveParticipant(ctx, p); err != nil {
		return Response{}, participantError(err)
	}
	return jsonResponse(http.StatusOK, map[string]any{"emailsQueued": 0}), nil
}

var errEventFull = apiErr(http.StatusConflict, "EVENT_FULL", store.ErrEventFull.Error())

// errEventLocked: once names are drawn the flock is fixed. Nobody can be
// added or removed, so the pairs (and the party's reveal order) never change.
var errEventLocked = apiErr(http.StatusConflict, "EVENT_LOCKED", "names have already been drawn")

func participantError(err error) error {
	switch {
	case errors.Is(err, store.ErrDuplicateEmail):
		return apiErr(http.StatusConflict, "DUPLICATE_EMAIL", "that email is already in this event")
	case errors.Is(err, store.ErrEventFull):
		return errEventFull
	case errors.Is(err, store.ErrEventLocked):
		// The draw happened between our read and write.
		return store.ErrConflict
	}
	return err
}

func drawError(err error) error {
	if errors.Is(err, draw.ErrTooFewParticipants) {
		return badRequest(err.Error())
	}
	return err
}

func santaOf(pairs models.SanteeBySanta) map[string]string {
	out := make(map[string]string, len(pairs))
	for santa, santee := range pairs {
		out[santee] = santa
	}
	return out
}

// pairsFor turns the draw into each participant's new santee and santa.
func pairsFor(ps []models.Participant, pairs models.SanteeBySanta) map[string]store.Pair {
	santas := santaOf(pairs)
	out := make(map[string]store.Pair, len(ps))
	for _, p := range ps {
		out[p.ID] = store.Pair{SanteeID: pairs[p.ID], SantaID: santas[p.ID]}
	}
	return out
}

func drawJob(t jobs.Type, eventID, participantID string) jobs.Job {
	j := jobs.New(t)
	j.EventID, j.ParticipantID = eventID, participantID
	return j
}

// --- invites and the draw ---

func (s *Server) inviteExpiry(ev models.Event) time.Time {
	expires := s.now().Add(inviteMinLifetime)
	if d, err := time.Parse(dateLayout, ev.Date); err == nil {
		if after := d.Add(inviteAfterEvent); after.After(expires) {
			expires = after
		}
	}
	return expires
}

// sendInvites gives each chosen participant a new invite link (the old one
// stops working) and emails it. With no participantIds, everyone is invited.
func sendInvites(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	var in struct {
		ParticipantIDs []string `json:"participantIds"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	if len(in.ParticipantIDs) > 0 {
		byID := make(map[string]models.Participant, len(ps))
		for _, p := range ps {
			byID[p.ID] = p
		}
		ps = ps[:0]
		seen := map[string]bool{}
		for _, id := range in.ParticipantIDs {
			p, ok := byID[id]
			if !ok {
				return Response{}, badRequest("participant " + id + " is not in this event")
			}
			if !seen[id] {
				seen[id] = true
				ps = append(ps, p)
			}
		}
	}

	invited, failed, err := s.invite(ctx, ev, ps)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"invited": invited, "failed": failed}), nil
}

// invite gives each participant a new invite link and queues the email. One
// failing doesn't stop the rest: their IDs come back in failed, so the host
// can be told who to try again. It's an error only if nobody was invited.
func (s *Server) invite(ctx context.Context, ev models.Event, ps []models.Participant) (invited int, failed []string, err error) {
	expires := s.inviteExpiry(ev)
	var js []jobs.Job
	failed = []string{}
	var firstErr error
	for _, p := range ps {
		token := auth.NewToken(auth.InvitePrefix)
		if err := s.Store.RotateInvite(ctx, p, token, expires); err != nil {
			s.Log.WarnContext(ctx, "could not rotate an invite", "eventId", ev.ID, "participantId", p.ID, "error", err)
			failed = append(failed, p.ID)
			firstErr = cmp.Or(firstErr, err)
			continue
		}
		j := drawJob(jobs.Invite, ev.ID, p.ID)
		j.Link = s.SiteURL + "/join?token=" + token
		js = append(js, j)
	}
	if len(js) == 0 && firstErr != nil {
		return 0, nil, firstErr
	}
	// The old links are already dead for everyone in js, so their emails must go out.
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return 0, nil, err
	}
	return len(js), failed, nil
}

func assign(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	if ev.Status != models.StatusDraft {
		// Already drawn. If the draw emails didn't queue last time, this is
		// the host trying again: queue them, without drawing again.
		if !ev.DrawEmailsPending {
			return Response{}, errEventLocked
		}
		queued, err := s.queueDrawEmails(ctx, ev.ID, ps)
		if err != nil {
			return Response{}, err
		}
		ev.DrawEmailsPending = false
		return jsonResponse(http.StatusOK, map[string]any{"event": ev, "emailsQueued": queued}), nil
	}
	ids := make([]string, len(ps))
	for i, p := range ps {
		ids[i] = p.ID
	}
	pairs, err := draw.Assign(s.rand(), ids)
	if err != nil {
		return Response{}, drawError(err)
	}
	assignedAt := s.now().Format(time.RFC3339)
	if err := s.Store.CommitDraw(ctx, store.DrawCommit{Event: ev, Pairs: pairsFor(ps, pairs), AssignedAt: assignedAt}); err != nil {
		return Response{}, err
	}

	// On failure the names are drawn but nobody is told: the host sees an
	// error, and drawing again queues the emails (drawEmailsPending).
	queued, err := s.queueDrawEmails(ctx, ev.ID, ps)
	if err != nil {
		return Response{}, err
	}
	ev.Status, ev.AssignedAt = models.StatusAssigned, assignedAt
	return jsonResponse(http.StatusOK, map[string]any{"event": ev, "emailsQueued": queued}), nil
}

// queueDrawEmails emails everyone their santee. Each job has a fixed ID per
// event and person, so a retry after a partial failure sends each one once.
func (s *Server) queueDrawEmails(ctx context.Context, eventID string, ps []models.Participant) (int, error) {
	js := make([]jobs.Job, len(ps))
	for i, p := range ps {
		js[i] = drawJob(jobs.Draw, eventID, p.ID)
		js[i].ID = "draw-" + eventID + "-" + p.ID
	}
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return 0, err
	}
	if err := s.Store.ClearDrawEmailsPending(ctx, eventID); err != nil {
		s.Log.ErrorContext(ctx, "draw emails queued but not marked", "eventId", eventID, "error", err)
	}
	return len(js), nil
}
