package clients

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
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
	SKProfile  = "PROFILE"
	SKMeta     = "META"
	SKToken    = "TOKEN"
	SKSupercut = "SUPERCUT"

	PrefixParticipant = "PART#"
	PrefixEmail       = "EMAIL#"
	PrefixWish        = "WISH#"
	PrefixMessage     = "MSG#"
	PrefixVideo       = "VIDEO#"
)

func HostPK(hostID string) string { return "HOST#" + hostID }

func EventPK(eventID string) string { return "EVENT#" + eventID }

func EventGSI1SK(createdAt string) string { return "EVENT#" + createdAt }

func ParticipantSK(participantID string) string { return PrefixParticipant + participantID }

func EmailSK(email string) string {
	return PrefixEmail + strings.ToLower(strings.TrimSpace(email))
}

func TokenPK(rawToken string) string { return TokenPKForHash(HashToken(rawToken)) }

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

func LoginPK(rawToken string) string { return "LOGIN#" + HashToken(rawToken) }

func SessionPK(rawToken string) string { return "SESSION#" + HashToken(rawToken) }

func RatePK(key string) string { return "RATE#" + key }

func JobPK(jobID string) string { return "JOB#" + jobID }

func CreateTable(ctx context.Context, db *dynamodb.Client, name string) error {
	s := aws.String
	_, err := db.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:   s(name),
		BillingMode: types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: s(AttrPK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrSK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrGSI1PK), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: s(AttrGSI1SK), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: s(AttrPK), KeyType: types.KeyTypeHash},
			{AttributeName: s(AttrSK), KeyType: types.KeyTypeRange},
		},
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndex{{
			IndexName: s(IndexGSI1),
			KeySchema: []types.KeySchemaElement{
				{AttributeName: s(AttrGSI1PK), KeyType: types.KeyTypeHash},
				{AttributeName: s(AttrGSI1SK), KeyType: types.KeyTypeRange},
			},
			Projection: &types.Projection{ProjectionType: types.ProjectionTypeAll},
		}},
	})
	var inUse *types.ResourceInUseException
	if errors.As(err, &inUse) {
		return nil
	}
	return err
}
