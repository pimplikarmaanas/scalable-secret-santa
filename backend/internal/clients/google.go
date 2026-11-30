package clients

import (
	"context"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const (
	googleIssuer  = "https://accounts.google.com"
	googleKeysURL = "https://www.googleapis.com/oauth2/v3/certs"
)

type Google struct{ v *oidc.IDTokenVerifier }

func NewGoogle(clientID string) models.GoogleVerifier {
	return NewGoogleWithKeys(clientID, oidc.NewRemoteKeySet(context.Background(), googleKeysURL), nil)
}

func NewGoogleWithKeys(clientID string, keys oidc.KeySet, cfg *oidc.Config) models.GoogleVerifier {
	if cfg == nil {
		cfg = &oidc.Config{}
	}
	cfg.ClientID = clientID
	return Google{oidc.NewVerifier(googleIssuer, keys, cfg)}
}

func (g Google) Verify(ctx context.Context, idToken string) (models.Host, error) {
	tok, err := g.v.Verify(ctx, idToken)
	if err != nil {
		return models.Host{}, err
	}
	var claims struct {
		Email         string `json:"email"`
		EmailVerified bool   `json:"email_verified"`
		Name          string `json:"name"`
	}
	if err := tok.Claims(&claims); err != nil {
		return models.Host{}, err
	}
	if claims.Email == "" || !claims.EmailVerified {
		return models.Host{}, models.ErrUnverifiedEmail
	}
	email := auth.NormalizeEmail(claims.Email)
	return models.Host{ID: auth.HostID(email), Email: email, Name: claims.Name, Provider: models.ProviderGoogle}, nil
}
