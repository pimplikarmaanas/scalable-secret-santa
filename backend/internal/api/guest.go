package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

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
	for i := range ms {
		ms[i].From = "them"
		if ms[i].FromID == c.me.ID {
			ms[i].From = "me"
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{"messages": ms}), nil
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

	alert := jobs.New(jobs.MessageAlert)
	alert.EventID = c.event.ID
	if in.With == "santee" {
		alert.ParticipantID, alert.From = santeeID, jobs.FromSanta
	} else {
		alert.ParticipantID, alert.From = santaID, jobs.FromSantee
	}
	if err := s.Queue.Enqueue(ctx, alert); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusCreated, map[string]any{"message": m}), nil
}
