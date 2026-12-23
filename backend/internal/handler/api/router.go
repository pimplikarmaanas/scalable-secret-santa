package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/draw"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type (
	Request  = events.APIGatewayV2HTTPRequest
	Response = events.APIGatewayV2HTTPResponse
)

type Server struct {
	Store *clients.DynamoDB
	Queue models.Enqueuer
	// Nil until the supercut queue is deployed; starting a supercut then answers 503.
	Supercuts models.SupercutQueue
	Google    models.GoogleVerifier
	Uploads   models.VideoStorage
	Playback  models.VideoPlayback
	SiteURL   string
	Now       func() time.Time
	Rand      func() *rand.Rand
	Log       *slog.Logger
}

func (s *Server) now() time.Time { return s.Now().UTC() }

func (s *Server) rand() *rand.Rand {
	if s.Rand != nil {
		return s.Rand()
	}
	return draw.NewRand()
}

type access int

const (
	public access = iota
	host
	guest
)

type call struct {
	req       Request
	params    map[string]string
	host      models.Host
	hostToken string
	me        models.Participant
	event     models.Event
}

type handlerFunc func(s *Server, ctx context.Context, c *call) (Response, error)

type route struct {
	method string
	path   string
	access access
	h      handlerFunc
}

var routes = []route{
	{http.MethodGet, "/v1/health", public, health},

	{http.MethodPost, "/v1/auth/email/start", public, startEmailSignIn},
	{http.MethodPost, "/v1/auth/email/verify", public, verifyEmailSignIn},
	{http.MethodPost, "/v1/auth/google", public, googleSignIn},
	{http.MethodGet, "/v1/auth/me", host, authMe},
	{http.MethodPatch, "/v1/auth/me", host, updateAuthMe},
	{http.MethodPost, "/v1/auth/signout", host, signOut},

	{http.MethodGet, "/v1/events", host, listEvents},
	{http.MethodPost, "/v1/events", host, createEvent},
	{http.MethodGet, "/v1/events/{eventId}", host, getEvent},
	{http.MethodPatch, "/v1/events/{eventId}", host, updateEvent},
	{http.MethodDelete, "/v1/events/{eventId}", host, deleteEvent},
	{http.MethodPost, "/v1/events/{eventId}/participants", host, addParticipant},
	{http.MethodDelete, "/v1/events/{eventId}/participants/{participantId}", host, removeParticipant},
	{http.MethodPost, "/v1/events/{eventId}/invites", host, sendInvites},
	{http.MethodPost, "/v1/events/{eventId}/assign", host, assign},
	{http.MethodGet, "/v1/events/{eventId}/videos", host, listEventVideos},
	{http.MethodPost, "/v1/events/{eventId}/reveal/{santeeId}", host, revealSanta},
	{http.MethodGet, "/v1/events/{eventId}/reveal", host, getReveal},
	{http.MethodPost, "/v1/events/{eventId}/unlock", host, unlockVideos},
	{http.MethodGet, "/v1/events/{eventId}/pairs", host, listEventPairs},
	{http.MethodPost, "/v1/events/{eventId}/supercut", host, startSupercut},
	{http.MethodGet, "/v1/events/{eventId}/supercut", host, getSupercut},

	{http.MethodGet, "/v1/me", guest, getMe},
	{http.MethodGet, "/v1/me/santee", guest, getSantee},
	{http.MethodGet, "/v1/me/wishlist", guest, getWishlist},
	{http.MethodPost, "/v1/me/wishlist", guest, addWish},
	{http.MethodPut, "/v1/me/wishlist/order", guest, reorderWishlist},
	{http.MethodPut, "/v1/me/wishlist/{itemId}", guest, updateWish},
	{http.MethodDelete, "/v1/me/wishlist/{itemId}", guest, deleteWish},
	{http.MethodGet, "/v1/me/messages", guest, listMessages},
	{http.MethodGet, "/v1/me/unread", guest, getUnread},
	{http.MethodPost, "/v1/me/messages", guest, sendMessage},
	{http.MethodPost, "/v1/me/video/upload", guest, startVideoUpload},
	{http.MethodDelete, "/v1/me/video/upload", guest, cancelVideoUpload},
	{http.MethodPut, "/v1/me/video/link", guest, setVideoLink},
	{http.MethodGet, "/v1/me/video", guest, getMyVideo},
	{http.MethodDelete, "/v1/me/video", guest, deleteMyVideo},
	{http.MethodGet, "/v1/me/video/received", guest, getReceivedVideo},
	{http.MethodGet, "/v1/me/pairs", guest, listMyEventPairs},
}

func match(pattern, path string) (map[string]string, bool) {
	want := strings.Split(strings.Trim(pattern, "/"), "/")
	got := strings.Split(strings.Trim(path, "/"), "/")
	if len(want) != len(got) {
		return nil, false
	}
	params := map[string]string{}
	for i, w := range want {
		if strings.HasPrefix(w, "{") && strings.HasSuffix(w, "}") {
			if got[i] == "" {
				return nil, false
			}
			params[w[1:len(w)-1]] = got[i]
		} else if w != got[i] {
			return nil, false
		}
	}
	return params, true
}

func (s *Server) Handle(ctx context.Context, req Request) (Response, error) {
	method := req.RequestContext.HTTP.Method
	for _, r := range routes {
		if r.method != method {
			continue
		}
		params, ok := match(r.path, req.RawPath)
		if !ok {
			continue
		}
		c := &call{req: req, params: params}
		if err := s.authorize(ctx, r.access, c); err != nil {
			return s.fail(ctx, err), nil
		}
		resp, err := r.h(s, ctx, c)
		if err != nil {
			return s.fail(ctx, err), nil
		}
		return resp, nil
	}
	return errorResponse(http.StatusNotFound, "NOT_FOUND", "no route for "+method+" "+req.RawPath), nil
}

var (
	errHostSignIn  = apiErr(http.StatusUnauthorized, "UNAUTHORIZED", "sign in with Google or an email link")
	errInviteToken = apiErr(http.StatusUnauthorized, "UNAUTHORIZED", "invite link is missing, expired or replaced")
)

func (s *Server) authorize(ctx context.Context, a access, c *call) error {
	token := auth.Bearer(c.req)
	switch a {
	case host:
		var h models.Host
		var err error
		switch {
		case auth.IsJWT(token):
			h, err = s.Google.Verify(ctx, token)
		case strings.HasPrefix(token, auth.SessionPrefix):
			h, err = s.Store.GetSession(ctx, token)
		default:
			return errHostSignIn
		}
		if err != nil && auth.IsJWT(token) {
			s.Log.WarnContext(ctx, "google token rejected", "error", err)
			return errHostSignIn
		}
		if errors.Is(err, models.ErrNotFound) {
			return errHostSignIn
		}
		if err != nil {
			return err
		}
		c.host, c.hostToken = h, token
	case guest:
		if !strings.HasPrefix(token, auth.InvitePrefix) {
			return errInviteToken
		}
		eventID, pid, inviteHash, err := s.Store.LookupInvite(ctx, token)
		if errors.Is(err, models.ErrNotFound) {
			return errInviteToken
		}
		if err != nil {
			return err
		}
		if c.me, err = s.Store.GetParticipant(ctx, eventID, pid); err != nil {
			if errors.Is(err, models.ErrNotFound) {
				return errInviteToken
			}
			return err
		}
		if inviteHash != c.me.TokenHash {
			return errInviteToken
		}
		if c.event, err = s.Store.GetEvent(ctx, eventID); err != nil {
			if errors.Is(err, models.ErrNotFound) {
				return errInviteToken
			}
			return err
		}
	}
	return nil
}

type apiError struct {
	status        int
	code, message string
}

func (e *apiError) Error() string { return e.code + ": " + e.message }

func apiErr(status int, code, message string) *apiError { return &apiError{status, code, message} }

func badRequest(message string) *apiError {
	return apiErr(http.StatusBadRequest, "VALIDATION_ERROR", message)
}

func (s *Server) fail(ctx context.Context, err error) Response {
	var ae *apiError
	switch {
	case errors.As(err, &ae):
		return errorResponse(ae.status, ae.code, ae.message)
	case errors.Is(err, models.ErrNotFound):
		return errorResponse(http.StatusNotFound, "NOT_FOUND", "not found")
	case errors.Is(err, models.ErrConflict):
		return errorResponse(http.StatusConflict, "CONFLICT", err.Error())
	}
	if s.Log != nil {
		s.Log.ErrorContext(ctx, "request failed", "error", err)
	}
	return errorResponse(http.StatusInternalServerError, "INTERNAL", "something went wrong")
}

func errorResponse(status int, code, message string) Response {
	return jsonResponse(status, models.ErrorBody{Error: models.APIError{Code: code, Message: message}})
}

func jsonResponse(status int, body any) Response {
	b, err := json.Marshal(body)
	if err != nil {
		status = http.StatusInternalServerError
		b = []byte(`{"error":{"code":"INTERNAL","message":"could not encode response"}}`)
	}
	return Response{
		StatusCode: status,
		Headers:    map[string]string{"Content-Type": "application/json"},
		Body:       string(b),
	}
}

func noContent() Response { return Response{StatusCode: http.StatusNoContent} }

const maxBodyBytes = 64 << 10

func decode(req Request, dst any) error {
	body := req.Body
	if req.IsBase64Encoded {
		b, err := base64.StdEncoding.DecodeString(body)
		if err != nil {
			return badRequest("body is not valid base64")
		}
		body = string(b)
	}
	if len(body) > maxBodyBytes {
		return badRequest("body is too large")
	}
	if strings.TrimSpace(body) == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(body), dst); err != nil {
		return badRequest("body is not valid JSON: " + err.Error())
	}
	return nil
}

func health(_ *Server, _ context.Context, _ *call) (Response, error) {
	return jsonResponse(http.StatusOK, map[string]string{"status": "ok"}), nil
}
