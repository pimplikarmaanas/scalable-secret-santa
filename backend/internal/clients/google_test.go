package clients

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-jose/go-jose/v4"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const clientID = "test-client.apps.googleusercontent.com"

var now = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

func signer(t *testing.T) (jose.Signer, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	return s, key
}

func idToken(t *testing.T, s jose.Signer, claims map[string]any) string {
	t.Helper()
	base := map[string]any{
		"iss": "https://accounts.google.com", "aud": clientID, "sub": "1234",
		"email": "Host@Example.com", "email_verified": true, "name": "Host Person",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	}
	for k, v := range claims {
		if v == nil {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	payload, _ := json.Marshal(base)
	jws, err := s.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	out, err := jws.CompactSerialize()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func verifier(key *rsa.PrivateKey) models.GoogleVerifier {
	keys := &oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}
	return NewGoogleWithKeys(clientID, keys, &oidc.Config{Now: func() time.Time { return now }})
}

func TestGoogleVerifierAcceptsBothIssuerForms(t *testing.T) {
	s, key := signer(t)
	v := verifier(key)
	want := models.Host{ID: auth.HostID("host@example.com"), Email: "host@example.com", Name: "Host Person", Provider: models.ProviderGoogle}
	for _, iss := range []string{"https://accounts.google.com", "accounts.google.com"} {
		got, err := v.Verify(context.Background(), idToken(t, s, map[string]any{"iss": iss}))
		if err != nil {
			t.Fatalf("iss %q: %v", iss, err)
		}
		if got != want {
			t.Errorf("iss %q: got %+v, want %+v", iss, got, want)
		}
	}
}

func TestGoogleVerifierRejectsBadTokens(t *testing.T) {
	s, key := signer(t)
	other, _ := signer(t)
	v := verifier(key)
	for name, tok := range map[string]string{
		"wrong audience":   idToken(t, s, map[string]any{"aud": "someone-else"}),
		"wrong issuer":     idToken(t, s, map[string]any{"iss": "https://evil.example"}),
		"expired":          idToken(t, s, map[string]any{"exp": now.Add(-time.Minute).Unix()}),
		"unverified email": idToken(t, s, map[string]any{"email_verified": false}),
		"no email":         idToken(t, s, map[string]any{"email": nil}),
		"other key":        idToken(t, other, nil),
		"garbage":          "a.b.c",
	} {
		if _, err := v.Verify(context.Background(), tok); err == nil {
			t.Errorf("%s: Verify ok, want error", name)
		}
	}
}
