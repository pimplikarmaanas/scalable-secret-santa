package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/mail"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the Lambda image may not have zoneinfo
	"unicode/utf8"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/draw"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const (
	loginLinkLifetime = 15 * time.Minute
	signInEmailEvery  = time.Minute
	// Sign-in emails anyone can ask for: per caller, and in total. The total stays well under the worker's sending rate
	// (about 60 a minute), so a flood can't hold up everyone else's email.
	signInsPerIP       = 10
	signInsPerIPWindow = 10 * time.Minute
	signInsPerMinute   = 20
	sessionLifetime    = 30 * 24 * time.Hour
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

var errTooManySignIns = apiErr(http.StatusTooManyRequests, "RATE_LIMITED", "too many sign-in emails were requested; try again in a few minutes")

// callerKey is the caller's address for rate limits. One IPv6 customer gets a whole /64, so that counts as one caller.
func callerKey(sourceIP string) string {
	ip, err := netip.ParseAddr(sourceIP)
	if err != nil {
		return ""
	}
	if ip = ip.Unmap(); ip.Is6() {
		if p, err := ip.WithZone("").Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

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
	// Only the local server has no source IP; API Gateway always sets it.
	if caller := callerKey(c.req.RequestContext.HTTP.SourceIP); caller != "" {
		ok, err := s.Store.AllowN(ctx, "signin-ip#"+caller, signInsPerIP, signInsPerIPWindow)
		if err != nil {
			return Response{}, err
		}
		if !ok {
			return Response{}, errTooManySignIns
		}
	}
	// The same answer for every address, so the endpoint can't probe addresses or flood inboxes.
	accepted := jsonResponse(http.StatusAccepted, map[string]string{"status": "sent"})

	rateKey := "signin#" + email
	ok, err := s.Store.AllowOnce(ctx, rateKey, signInEmailEvery)
	if err != nil || !ok {
		return accepted, err
	}
	token := auth.NewToken(auth.LoginPrefix)
	job := models.NewJob(models.JobSignIn)
	job.Email, job.Link = email, s.SiteURL+"/signin?token="+token
	ok, err = s.Store.AllowN(ctx, "signin-all", signInsPerMinute, time.Minute)
	if err == nil && !ok {
		err = errTooManySignIns
	}
	if err == nil {
		err = s.Store.PutLogin(ctx, token, email, s.now().Add(loginLinkLifetime))
	}
	if err == nil {
		err = s.Queue.Enqueue(ctx, job)
	}
	if err != nil {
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
	if errors.Is(err, models.ErrNotFound) {
		return Response{}, invalid
	}
	if err != nil {
		return Response{}, err
	}
	h := models.Host{ID: auth.HostID(email), Email: email, Provider: models.ProviderEmail}
	if err := s.Store.PutHost(ctx, h); err != nil {
		return Response{}, err
	}
	if h, err = s.Store.GetHost(ctx, h.ID); err != nil {
		return Response{}, err
	}
	h.Provider = models.ProviderEmail
	return s.startSession(ctx, h)
}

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
	if h, err = s.Store.GetHost(ctx, h.ID); err != nil {
		return Response{}, err
	}
	h.Provider = models.ProviderGoogle
	return s.startSession(ctx, h)
}

func authMe(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.host.Provider == models.ProviderGoogle {
		if err := s.Store.PutHost(ctx, c.host); err != nil {
			return Response{}, err
		}
	}
	h, err := s.Store.GetHost(ctx, c.host.ID)
	if errors.Is(err, models.ErrNotFound) {
		h, err = c.host, nil
	}
	if err != nil {
		return Response{}, err
	}
	h.Provider = c.host.Provider
	return jsonResponse(http.StatusOK, map[string]any{"host": h}), nil
}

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
	if err := s.Store.PutHost(ctx, c.host); err != nil {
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

// A date is past only once it has ended everywhere (UTC-12).
func earliestToday(now time.Time) string {
	return now.In(time.FixedZone("UTC-12", -12*60*60)).Format(dateLayout)
}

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
			s.Log.ErrorContext(ctx, "event saved but its emails weren't queued", "eventId", ev.ID, "error", err)
			return Response{}, apiErr(http.StatusInternalServerError, "EMAILS_NOT_SENT", "the event was saved, but the emails didn't send")
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{"event": saved, "emailsQueued": queued}), nil
}

func guestDetails(ev models.Event) models.EventDetails {
	return models.EventDetails{Date: ev.Date, Time: ev.Time, TimeZone: ev.TimeZone, Location: ev.Location, CallURL: ev.CallURL, Budget: ev.Budget, Virtual: ev.Virtual}
}

func (s *Server) emailDetailsChanged(ctx context.Context, ev models.Event) (int, error) {
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return 0, err
	}
	var js []models.Job
	for _, p := range ps {
		if p.InvitedAt != "" {
			j := drawJob(models.JobEventUpdated, ev.ID, p.ID)
			j.ID = "updated-" + ev.DetailEmailsPending + "-" + p.ID
			js = append(js, j)
		}
	}
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return 0, err
	}
	if err := s.Store.ClearDetailEmailsPending(ctx, ev.ID, ev.DetailEmailsPending); err != nil {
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

func deleteEvent(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	vs, err := s.Store.ListVideos(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	var keys []string
	for _, v := range vs {
		keys = append(keys, v.Files()...)
	}
	sc, err := s.Store.GetSupercut(ctx, ev.ID)
	if err != nil && !errors.Is(err, models.ErrNotFound) {
		return Response{}, err
	}
	if sc.OutputKey != "" {
		keys = append(keys, sc.OutputKey)
	}
	if err := s.deleteVideoFiles(ctx, keys, true); err != nil {
		return Response{}, err
	}
	if err := s.Store.DeleteEvent(ctx, ev.ID); err != nil {
		return Response{}, err
	}
	return noContent(), nil
}

func ownedEvent(s *Server, ctx context.Context, c *call) (models.Event, error) {
	ev, err := s.Store.GetEvent(ctx, c.params["eventId"])
	if err == nil && ev.HostID != c.host.ID {
		err = models.ErrNotFound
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
	return jsonResponse(http.StatusOK, map[string]any{"event": ev, "participants": ps}), nil
}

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
	// Already removed; a 500 here would send the host's retry to a 404.
	if err := s.Store.DeleteWishes(ctx, ev.ID, p.ID); err != nil {
		s.Log.ErrorContext(ctx, "participant removed but their wishlist wasn't deleted", "eventId", ev.ID, "error", err)
	}
	return jsonResponse(http.StatusOK, map[string]any{"emailsQueued": 0}), nil
}

var errEventFull = apiErr(http.StatusConflict, "EVENT_FULL", models.ErrEventFull.Error())

var errEventLocked = apiErr(http.StatusConflict, "EVENT_LOCKED", "names have already been drawn")

func participantError(err error) error {
	switch {
	case errors.Is(err, models.ErrDuplicateEmail):
		return apiErr(http.StatusConflict, "DUPLICATE_EMAIL", "that email is already in this event")
	case errors.Is(err, models.ErrEventFull):
		return errEventFull
	case errors.Is(err, models.ErrEventLocked):
		return models.ErrConflict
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

func pairsFor(ps []models.Participant, pairs models.SanteeBySanta) map[string]models.Pair {
	santas := santaOf(pairs)
	out := make(map[string]models.Pair, len(ps))
	for _, p := range ps {
		out[p.ID] = models.Pair{SanteeID: pairs[p.ID], SantaID: santas[p.ID]}
	}
	return out
}

func drawJob(t models.JobType, eventID, participantID string) models.Job {
	j := models.NewJob(t)
	j.EventID, j.ParticipantID = eventID, participantID
	return j
}

func (s *Server) inviteExpiry(ev models.Event) time.Time {
	return auth.InviteExpiry(s.now(), ev.Date)
}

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

// SQS takes 10 messages per request.
const inviteBatch = 10

func (s *Server) invite(ctx context.Context, ev models.Event, ps []models.Participant) (invited int, failed []string, err error) {
	expires := s.inviteExpiry(ev)
	type sent struct {
		p     models.Participant // as it was before the new link
		token string
		job   models.Job
	}
	var out []sent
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
		j := drawJob(models.JobInvite, ev.ID, p.ID)
		j.Link = s.SiteURL + "/join?token=" + token
		out = append(out, sent{p, token, j})
	}
	// One SQS batch at a time, so an error undoes only the invites in the batch that failed.
	for batch := range slices.Chunk(out, inviteBatch) {
		js := make([]models.Job, len(batch))
		for i, o := range batch {
			js[i] = o.job
		}
		err := s.Queue.Enqueue(ctx, js...)
		if err == nil {
			invited += len(batch)
			continue
		}
		s.Log.ErrorContext(ctx, "could not queue invites", "eventId", ev.ID, "invites", len(batch), "error", err)
		firstErr = cmp.Or(firstErr, err)
		for _, o := range batch {
			failed = append(failed, o.p.ID)
			if err := s.Store.UndoInvite(ctx, o.p, o.token, expires); err != nil {
				s.Log.ErrorContext(ctx, "could not undo an invite that wasn't queued", "eventId", ev.ID, "participantId", o.p.ID, "error", err)
			}
		}
	}
	if invited == 0 && firstErr != nil {
		return 0, nil, firstErr
	}
	return invited, failed, nil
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
	if err := s.Store.CommitDraw(ctx, models.DrawCommit{Event: ev, Pairs: pairsFor(ps, pairs), AssignedAt: assignedAt}); err != nil {
		return Response{}, err
	}

	queued, err := s.queueDrawEmails(ctx, ev.ID, ps)
	if err != nil {
		return Response{}, err
	}
	ev.Status, ev.AssignedAt = models.StatusAssigned, assignedAt
	return jsonResponse(http.StatusOK, map[string]any{"event": ev, "emailsQueued": queued}), nil
}

func (s *Server) queueDrawEmails(ctx context.Context, eventID string, ps []models.Participant) (int, error) {
	js := make([]models.Job, len(ps))
	for i, p := range ps {
		js[i] = drawJob(models.JobDraw, eventID, p.ID)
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
