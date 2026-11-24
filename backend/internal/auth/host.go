package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

// Token prefixes tell the kinds apart at a glance (and in logs, without the secret part).
const (
	InvitePrefix  = "inv_" // participant invite link
	SessionPrefix = "ses_" // host session after email sign-in
	LoginPrefix   = "lgn_" // one-time email sign-in link
)

// NewToken returns a prefix plus 256 random bits. Only its SHA-256 hash is stored.
func NewToken(prefix string) string {
	var b [32]byte
	rand.Read(b[:])
	return prefix + base64.RawURLEncoding.EncodeToString(b[:])
}

// NewID returns a short random ID such as "evt_3f9a...".
func NewID(prefix string) string {
	var b [10]byte
	rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// NormalizeEmail lowercases and trims, so the same address always matches.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// HostID is derived from the email, so a host who signs in with Google one
// day and with an email link the next sees the same events.
func HostID(email string) string {
	sum := sha256.Sum256([]byte(NormalizeEmail(email)))
	return hex.EncodeToString(sum[:16])
}

// Bearer returns the token from the Authorization header. API Gateway lowercases header names.
func Bearer(req events.APIGatewayV2HTTPRequest) string {
	h := req.Headers["authorization"]
	if h == "" {
		h = req.Headers["Authorization"]
	}
	scheme, token, ok := strings.Cut(h, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(token)
}

// IsJWT is true for a Google ID token (three dot-separated parts), as opposed to our own tokens.
func IsJWT(token string) bool { return strings.Count(token, ".") == 2 }

var ErrUnverifiedEmail = errors.New("google account email is not verified")

type GoogleVerifier interface {
	Verify(ctx context.Context, idToken string) (models.Host, error)
}

const (
	googleIssuer  = "https://accounts.google.com"
	googleKeysURL = "https://www.googleapis.com/oauth2/v3/certs"
)

type googleVerifier struct{ v *oidc.IDTokenVerifier }

// NewGoogleVerifier checks Google ID tokens: signature (keys fetched from
// Google and cached between requests), expiry, audience, and issuer. go-oidc
// accepts both issuer forms Google uses: "https://accounts.google.com" and "accounts.google.com".
func NewGoogleVerifier(clientID string) GoogleVerifier {
	return NewGoogleVerifierWithKeys(clientID, oidc.NewRemoteKeySet(context.Background(), googleKeysURL), nil)
}

func NewGoogleVerifierWithKeys(clientID string, keys oidc.KeySet, cfg *oidc.Config) GoogleVerifier {
	if cfg == nil {
		cfg = &oidc.Config{}
	}
	cfg.ClientID = clientID
	return googleVerifier{oidc.NewVerifier(googleIssuer, keys, cfg)}
}

func (g googleVerifier) Verify(ctx context.Context, idToken string) (models.Host, error) {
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
		return models.Host{}, ErrUnverifiedEmail
	}
	email := NormalizeEmail(claims.Email)
	return models.Host{ID: HostID(email), Email: email, Name: claims.Name, Provider: models.ProviderGoogle}, nil
}
