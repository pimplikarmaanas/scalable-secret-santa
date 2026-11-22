package auth

import (
	"testing"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func withClaims(claims map[string]string) events.APIGatewayV2HTTPRequest {
	var r events.APIGatewayV2HTTPRequest
	r.RequestContext.Authorizer = &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{
		JWT: &events.APIGatewayV2HTTPRequestContextAuthorizerJWTDescription{Claims: claims},
	}
	return r
}

func TestHostFromClaims(t *testing.T) {
	got, ok := HostFrom(withClaims(map[string]string{
		"sub": "1234567890", "email": "host@example.com", "name": "Host Person",
	}))
	want := models.Host{ID: "1234567890", Email: "host@example.com", Name: "Host Person"}
	if !ok || got != want {
		t.Fatalf("HostFrom = %+v, %v; want %+v, true", got, ok, want)
	}
}

func TestHostFromRejectsMissingIdentity(t *testing.T) {
	for name, req := range map[string]events.APIGatewayV2HTTPRequest{
		"no authorizer": {},
		"no jwt":        {RequestContext: events.APIGatewayV2HTTPRequestContext{Authorizer: &events.APIGatewayV2HTTPRequestContextAuthorizerDescription{}}},
		"no sub":        withClaims(map[string]string{"email": "host@example.com"}),
	} {
		if _, ok := HostFrom(req); ok {
			t.Errorf("%s: HostFrom ok = true, want false", name)
		}
	}
}
