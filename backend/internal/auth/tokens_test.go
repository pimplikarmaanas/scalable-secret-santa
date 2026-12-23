package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func TestHostIDIgnoresCaseAndSpaces(t *testing.T) {
	if HostID(" Host@Example.COM ") != HostID("host@example.com") {
		t.Error("HostID differs for the same address")
	}
	if HostID("a@example.com") == HostID("b@example.com") {
		t.Error("HostID collides")
	}
}

func TestBearer(t *testing.T) {
	for header, want := range map[string]string{
		"Bearer abc":  "abc",
		"bearer  abc": "abc",
		"Basic abc":   "",
		"abc":         "",
		"":            "",
	} {
		req := events.APIGatewayV2HTTPRequest{Headers: map[string]string{"authorization": header}}
		if got := Bearer(req); got != want {
			t.Errorf("Bearer(%q) = %q, want %q", header, got, want)
		}
	}
}

func TestNewTokenIsPrefixedAndUnique(t *testing.T) {
	a, b := NewToken(InvitePrefix), NewToken(InvitePrefix)
	if !strings.HasPrefix(a, InvitePrefix) || a == b || len(a) < 40 {
		t.Errorf("tokens %q, %q", a, b)
	}
	if IsJWT(a) {
		t.Error("our tokens must not look like JWTs")
	}
}

func TestLinksLastAsLongAsTheVideos(t *testing.T) {
	now := time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		date string
		want time.Time
	}{
		"no date":        {"", now.Add(models.VideoKeep)},
		"past event":     {"2026-12-18", now.Add(models.VideoKeep)},
		"event to come":  {"2027-03-01", time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC).Add(models.VideoKeep)},
		"unreadable day": {"soon", now.Add(models.VideoKeep)},
	} {
		if got := InviteExpiry(now, tc.date); !got.Equal(tc.want) {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}
