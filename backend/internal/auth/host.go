package auth

import (
	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

// API Gateway's JWT authorizer has already checked the Google ID token's signature, issuer and audience.
func HostFrom(req events.APIGatewayV2HTTPRequest) (models.Host, bool) {
	a := req.RequestContext.Authorizer
	if a == nil || a.JWT == nil {
		return models.Host{}, false
	}
	c := a.JWT.Claims
	if c["sub"] == "" {
		return models.Host{}, false
	}
	return models.Host{ID: c["sub"], Email: c["email"], Name: c["name"]}, true
}
