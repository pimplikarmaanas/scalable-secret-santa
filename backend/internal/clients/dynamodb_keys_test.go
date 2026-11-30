package clients

import (
	"strings"
	"testing"
)

func TestKeys(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{HostPK("h1"), "HOST#h1"},
		{EventPK("evt_1"), "EVENT#evt_1"},
		{EventGSI1SK("2026-11-21T10:00:00Z"), "EVENT#2026-11-21T10:00:00Z"},
		{ParticipantSK("p_a1"), "PART#p_a1"},
		{EmailSK("  Alice@Example.com "), "EMAIL#alice@example.com"},
		{WishSK("p_a1", "w_9"), "WISH#p_a1#w_9"},
		{MessageSK("p_a1", "p_b2", "2026-11-21T10:00:00Z", "m_1"), "MSG#p_a1#p_b2#2026-11-21T10:00:00Z#m_1"},
		{VideoSK("p_a1", "p_b2"), "VIDEO#p_a1#p_b2"},
		{LoginPK("lgn_x"), "LOGIN#" + HashToken("lgn_x")},
		{SessionPK("ses_x"), "SESSION#" + HashToken("ses_x")},
		{RatePK("signin#a@b.c"), "RATE#signin#a@b.c"},
		{JobPK("j1"), "JOB#j1"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestPrefixesMatchTheirKeys(t *testing.T) {
	if !strings.HasPrefix(WishSK("p_a1", "w_9"), WishPrefix("p_a1")) {
		t.Error("WishSK does not start with WishPrefix")
	}
	if !strings.HasPrefix(MessageSK("p_a1", "p_b2", "t", "m"), ThreadPrefix("p_a1", "p_b2")) {
		t.Error("MessageSK does not start with ThreadPrefix")
	}
	if strings.HasPrefix(WishSK("p_a10", "w_1"), WishPrefix("p_a1")) {
		t.Error("WishPrefix(p_a1) matches p_a10's items")
	}
}

func TestTokenIsHashed(t *testing.T) {
	const raw = "secret-token"
	pk := TokenPK(raw)
	if strings.Contains(pk, raw) {
		t.Fatal("TokenPK contains the raw token")
	}
	if want := "TOKEN#" + HashToken(raw); pk != want {
		t.Errorf("TokenPK = %q, want %q", pk, want)
	}
	if len(HashToken(raw)) != 64 {
		t.Errorf("hash length = %d, want 64 hex chars", len(HashToken(raw)))
	}
}
