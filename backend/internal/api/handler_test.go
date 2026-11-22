package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func request(method, path string) Request {
	var r Request
	r.RequestContext.HTTP.Method = method
	r.RawPath = path
	return r
}

func TestHealth(t *testing.T) {
	resp, err := Handle(context.Background(), request(http.MethodGet, "/v1/health"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if got := resp.Headers["Content-Type"]; got != "application/json" {
		t.Errorf("Content-Type = %q", got)
	}
	var body map[string]string
	if err := json.Unmarshal([]byte(resp.Body), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "ok" {
		t.Errorf("body = %s", resp.Body)
	}
}

func TestHostPathsNeedGoogleIdentity(t *testing.T) {
	for _, path := range []string{"/v1/events", "/v1/events/evt_1"} {
		resp, err := Handle(context.Background(), request(http.MethodGet, path))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without identity: status = %d, want 401", path, resp.StatusCode)
		}

		signedIn := request(http.MethodGet, path)
		signedIn.RequestContext.Authorizer = &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{
			JWT: &events.APIGatewayV2HTTPRequestContextAuthorizerJWTDescription{Claims: map[string]string{"sub": "123"}},
		}
		resp, err = Handle(context.Background(), signedIn)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			t.Errorf("%s with identity: got 401", path)
		}
	}
}

func TestEventsLookalikePathIsNotHostOnly(t *testing.T) {
	resp, err := Handle(context.Background(), request(http.MethodGet, "/v1/eventsX"))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/v1/nope"},
		{http.MethodPost, "/v1/health"},
	} {
		resp, err := Handle(context.Background(), request(tc.method, tc.path))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404", tc.method, tc.path, resp.StatusCode)
		}
		var body models.ErrorBody
		if err := json.Unmarshal([]byte(resp.Body), &body); err != nil {
			t.Fatal(err)
		}
		if body.Error.Code != "NOT_FOUND" {
			t.Errorf("%s %s: code = %q", tc.method, tc.path, body.Error.Code)
		}
	}
}
