package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type (
	Request  = events.APIGatewayV2HTTPRequest
	Response = events.APIGatewayV2HTTPResponse
)

type handlerFunc func(ctx context.Context, req Request) (Response, error)

// API Gateway passes the full path, so keys include /v1.
var routes = map[string]handlerFunc{
	"GET /v1/health": health,
}

func Handle(ctx context.Context, req Request) (Response, error) {
	if isHostPath(req.RawPath) {
		if _, ok := auth.HostFrom(req); !ok {
			return errorResponse(http.StatusUnauthorized, "UNAUTHORIZED", "sign in with Google"), nil
		}
	}
	key := req.RequestContext.HTTP.Method + " " + req.RawPath
	if h, ok := routes[key]; ok {
		return h(ctx, req)
	}
	return errorResponse(http.StatusNotFound, "NOT_FOUND", "no route for "+key), nil
}

func isHostPath(path string) bool {
	return path == "/v1/events" || strings.HasPrefix(path, "/v1/events/")
}

func health(_ context.Context, _ Request) (Response, error) {
	return jsonResponse(http.StatusOK, map[string]string{"status": "ok"}), nil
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
