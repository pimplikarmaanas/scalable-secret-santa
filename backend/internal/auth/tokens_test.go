package auth

import (
	"strings"
	"testing"

	"github.com/aws/aws-lambda-go/events"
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
