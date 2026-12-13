package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
)

const (
	InvitePrefix  = "inv_"
	SessionPrefix = "ses_"
	LoginPrefix   = "lgn_"
)

const (
	inviteMinLifetime = 90 * 24 * time.Hour
	inviteAfterEvent  = 30 * 24 * time.Hour
)

func InviteExpiry(now time.Time, eventDate string) time.Time {
	expires := now.Add(inviteMinLifetime)
	if d, err := time.Parse(time.DateOnly, eventDate); err == nil {
		if after := d.Add(inviteAfterEvent); after.After(expires) {
			expires = after
		}
	}
	return expires
}

func NewToken(prefix string) string {
	var b [32]byte
	rand.Read(b[:])
	return prefix + base64.RawURLEncoding.EncodeToString(b[:])
}

func NewID(prefix string) string {
	var b [10]byte
	rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func HostID(email string) string {
	sum := sha256.Sum256([]byte(NormalizeEmail(email)))
	return hex.EncodeToString(sum[:16])
}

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

func IsJWT(token string) bool { return strings.Count(token, ".") == 2 }
