package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	AttrPK     = "PK"
	AttrSK     = "SK"
	AttrGSI1PK = "GSI1PK"
	AttrGSI1SK = "GSI1SK"
	AttrTTL    = "ttl"

	IndexGSI1 = "GSI1"
)

const (
	SKProfile = "PROFILE"
	SKMeta    = "META"
	SKToken   = "TOKEN"

	PrefixParticipant = "PART#"
	PrefixEmail       = "EMAIL#"
	PrefixWish        = "WISH#"
	PrefixMessage     = "MSG#"
	PrefixVideo       = "VIDEO#"
)

func HostPK(hostID string) string { return "HOST#" + hostID }

func EventPK(eventID string) string { return "EVENT#" + eventID }

// createdAt must be RFC 3339 UTC so it sorts as text.
func EventGSI1SK(createdAt string) string { return "EVENT#" + createdAt }

func ParticipantSK(participantID string) string { return PrefixParticipant + participantID }

func EmailSK(email string) string {
	return PrefixEmail + strings.ToLower(strings.TrimSpace(email))
}

func TokenPK(rawToken string) string { return "TOKEN#" + HashToken(rawToken) }

func HashToken(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

func WishPrefix(participantID string) string { return PrefixWish + participantID + "#" }

func WishSK(participantID, itemID string) string { return WishPrefix(participantID) + itemID }

func ThreadPrefix(santaID, santeeID string) string {
	return PrefixMessage + santaID + "#" + santeeID + "#"
}

// sentAt must be RFC 3339 UTC so it sorts as text.
func MessageSK(santaID, santeeID, sentAt, messageID string) string {
	return ThreadPrefix(santaID, santeeID) + sentAt + "#" + messageID
}

func VideoSK(santaID, santeeID string) string { return PrefixVideo + santaID + "#" + santeeID }
