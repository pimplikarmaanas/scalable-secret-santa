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

func TokenPK(rawToken string) string { return TokenPKForHash(HashToken(rawToken)) }

// TokenPKForHash finds a token item from the hash saved on the participant.
func TokenPKForHash(hash string) string { return "TOKEN#" + hash }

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

const (
	SKLogin   = "LOGIN"
	SKSession = "SESSION"
	SKRate    = "RATE"
	SKSent    = "SENT"
)

// Sign-in links and host sessions are stored by token hash, like invite tokens.
func LoginPK(rawToken string) string { return "LOGIN#" + HashToken(rawToken) }

func SessionPK(rawToken string) string { return "SESSION#" + HashToken(rawToken) }

func RatePK(key string) string { return "RATE#" + key }

// JobPK marks a worker job as done, so a repeated SQS delivery doesn't send twice.
func JobPK(jobID string) string { return "JOB#" + jobID }
