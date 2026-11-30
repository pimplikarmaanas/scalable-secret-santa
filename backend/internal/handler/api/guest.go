package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const NoteAlertCooldown = 30 * time.Minute

const messageTimeLayout = "2006-01-02T15:04:05.000Z"

var errNotAssigned = apiErr(http.StatusConflict, "NOT_ASSIGNED", "names haven't been drawn yet")

func getMe(s *Server, ctx context.Context, c *call) (Response, error) {
	if !c.me.Joined {
		if err := s.Store.MarkJoined(ctx, c.event.ID, c.me.ID); err != nil {
			return Response{}, err
		}
		c.me.Joined = true
	}
	hostInfo := map[string]string{}
	h, err := s.Store.GetHost(ctx, c.event.HostID)
	if err != nil && !errors.Is(err, models.ErrNotFound) {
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

func unread(p models.Participant) map[string]bool {
	return map[string]bool{"santa": p.AlertFromSanta != "", "santee": p.AlertFromSantee != ""}
}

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
	// The note is saved; a 500 here would make the guest post it twice.
	if err := s.alertNewNote(ctx, c, in.With, santaID, santeeID); err != nil {
		s.Log.ErrorContext(ctx, "note saved but its alert email wasn't queued", "eventId", c.event.ID, "error", err)
	}
	return jsonResponse(http.StatusCreated, map[string]any{"message": m}), nil
}

func (s *Server) alertNewNote(ctx context.Context, c *call, with, santaID, santeeID string) error {
	alert := models.NewJob(models.JobMessageAlert)
	alert.EventID = c.event.ID
	if with == "santee" {
		alert.ParticipantID, alert.From = santeeID, models.NotesFromSanta
	} else {
		alert.ParticipantID, alert.From = santaID, models.NotesFromSantee
	}
	first, lastSent, err := s.Store.ClaimNoteAlert(ctx, c.event.ID, alert.ParticipantID, alert.From, alert.ID)
	if err != nil || !first {
		return err
	}
	if last, err := time.Parse(time.RFC3339, lastSent); err == nil {
		if until := last.Add(NoteAlertCooldown); until.After(s.now()) {
			alert.NotBefore = until.Format(time.RFC3339)
			alert.Delay = min(until.Sub(s.now()), models.MaxJobDelay)
		}
	}
	if err := s.Queue.Enqueue(ctx, alert); err != nil {
		_ = s.Store.ClearNoteAlert(ctx, c.event.ID, alert.ParticipantID, alert.From)
		return err
	}
	return nil
}
