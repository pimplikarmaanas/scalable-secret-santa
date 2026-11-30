package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

// NoteAlertCooldown is the least time between two new-note emails to the
// same person about the same thread.
const NoteAlertCooldown = 30 * time.Minute

// Sorts as text and has a fixed width, unlike RFC3339Nano.
const messageTimeLayout = "2006-01-02T15:04:05.000Z"

var errNotAssigned = apiErr(http.StatusConflict, "NOT_ASSIGNED", "names haven't been drawn yet")

func getMe(s *Server, ctx context.Context, c *call) (Response, error) {
	if !c.me.Joined {
		if err := s.Store.MarkJoined(ctx, c.event.ID, c.me.ID); err != nil {
			return Response{}, err
		}
		c.me.Joined = true
	}
	// The host's name for "hosted by …". Hosts who haven't set one show none.
	hostInfo := map[string]string{}
	h, err := s.Store.GetHost(ctx, c.event.HostID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Response{}, err
	}
	if h.Name != "" {
		hostInfo["name"] = h.Name
	}
	return jsonResponse(http.StatusOK, map[string]any{"event": c.event, "me": c.me, "host": hostInfo}), nil
}

func getSantee(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	santee, err := s.Store.GetParticipant(ctx, c.event.ID, c.me.SanteeID)
	if err != nil {
		return Response{}, err
	}
	wishes, err := s.Store.ListWishes(ctx, c.event.ID, santee.ID)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"santee":   map[string]string{"name": santee.Name},
		"wishlist": wishes,
	}), nil
}

// thread finds the santa and santee IDs for ?with=santee (I'm the santa) or
// ?with=santa (I'm the santee).
func thread(c *call, with string) (santaID, santeeID string, err error) {
	if c.me.SanteeID == "" {
		return "", "", errNotAssigned
	}
	switch with {
	case "santee":
		return c.me.ID, c.me.SanteeID, nil
	case "santa":
		return c.me.SantaID, c.me.ID, nil
	}
	return "", "", badRequest(`"with" must be "santee" or "santa"`)
}

func listMessages(s *Server, ctx context.Context, c *call) (Response, error) {
	santaID, santeeID, err := thread(c, c.req.QueryStringParameters["with"])
	if err != nil {
		return Response{}, err
	}
	ms, err := s.Store.ListThread(ctx, c.event.ID, santaID, santeeID)
	if err != nil {
		return Response{}, err
	}
	// They've seen this thread now, so the next note in it emails them again.
	// Only written when set: the Notes page polls this.
	from := models.NotesFromSanta
	if santaID == c.me.ID {
		from = models.NotesFromSantee
	}
	if pending, _ := c.me.NoteAlert(from); pending != "" {
		if err := s.Store.ClearNoteAlert(ctx, c.event.ID, c.me.ID, from); err != nil {
			return Response{}, err
		}
		if from == models.NotesFromSanta {
			c.me.AlertFromSanta = ""
		} else {
			c.me.AlertFromSantee = ""
		}
	}
	for i := range ms {
		ms[i].From = "them"
		if ms[i].FromID == c.me.ID {
			ms[i].From = "me"
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{"messages": ms, "unread": unread(c.me)}), nil
}

// unread says which of the guest's threads have notes they haven't opened,
// keyed like the "with" parameter. The pending note alert is exactly that: set
// by the first note after they last opened the thread, cleared when they open it.
func unread(p models.Participant) map[string]bool {
	return map[string]bool{"santa": p.AlertFromSanta != "", "santee": p.AlertFromSantee != ""}
}

// getUnread is polled by the guest pages for the dots on Notes.
func getUnread(s *Server, ctx context.Context, c *call) (Response, error) {
	return jsonResponse(http.StatusOK, map[string]any{"unread": unread(c.me)}), nil
}

func sendMessage(s *Server, ctx context.Context, c *call) (Response, error) {
	var in struct {
		With string `json:"with"`
		Body string `json:"body"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	santaID, santeeID, err := thread(c, in.With)
	if err != nil {
		return Response{}, err
	}
	body, err := text("body", in.Body, 2000, true)
	if err != nil {
		return Response{}, err
	}
	m := models.Message{
		ID: auth.NewID("m_"), SantaID: santaID, SanteeID: santeeID, FromID: c.me.ID,
		Body: body, SentAt: s.now().Format(messageTimeLayout), From: "me",
	}
	if err := s.Store.PutMessage(ctx, c.event.ID, m); err != nil {
		return Response{}, err
	}
	// The note is saved, so it's a success whatever happens to the email: a
	// 500 here would make the guest send it again, and post it twice.
	if err := s.alertNewNote(ctx, c, in.With, santaID, santeeID); err != nil {
		s.Log.ErrorContext(ctx, "note saved but its alert email wasn't queued", "eventId", c.event.ID, "error", err)
	}
	return jsonResponse(http.StatusCreated, map[string]any{"message": m}), nil
}

// alertNewNote emails the recipient of a new note, unless an alert is already pending (they haven't
// unless an alert is already pending (they haven't opened the thread since it
// was queued): one email per batch of unread notes. Within the cooldown of the
// last email, the alert waits until the cooldown ends, and the worker drops it
// if they've opened the thread by then.
func (s *Server) alertNewNote(ctx context.Context, c *call, with, santaID, santeeID string) error {
	alert := jobs.New(jobs.MessageAlert)
	alert.EventID = c.event.ID
	if with == "santee" {
		alert.ParticipantID, alert.From = santeeID, jobs.FromSanta
	} else {
		alert.ParticipantID, alert.From = santaID, jobs.FromSantee
	}
	first, lastSent, err := s.Store.ClaimNoteAlert(ctx, c.event.ID, alert.ParticipantID, alert.From, alert.ID)
	if err != nil || !first {
		return err
	}
	if last, err := time.Parse(time.RFC3339, lastSent); err == nil {
		if until := last.Add(NoteAlertCooldown); until.After(s.now()) {
			alert.NotBefore = until.Format(time.RFC3339)
			alert.Delay = min(until.Sub(s.now()), jobs.MaxDelay)
		}
	}
	if err := s.Queue.Enqueue(ctx, alert); err != nil {
		// Let the next note try again.
		_ = s.Store.ClearNoteAlert(ctx, c.event.ID, alert.ParticipantID, alert.From)
		return err
	}
	return nil
}
