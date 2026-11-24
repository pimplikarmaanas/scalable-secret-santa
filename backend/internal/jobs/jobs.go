// Package jobs defines the background jobs the API puts on SQS for the worker Lambda.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

const Version = 1

type Type string

const (
	SignIn       Type = "email.signin"        // Email, Link
	Invite       Type = "email.invite"        // EventID, ParticipantID, Link
	Draw         Type = "email.draw"          // EventID, ParticipantID
	Redraw       Type = "email.redraw"        // EventID, ParticipantID
	MessageAlert Type = "email.message_alert" // EventID, ParticipantID (recipient), From
)

// From values for MessageAlert: who wrote to the recipient.
const (
	FromSanta  = "santa"
	FromSantee = "santee"
)

// Job is one SQS message. Jobs carry IDs, not names or addresses, so a retry
// uses current data. Sign-in and invite links are the exception: only their
// hash is stored, so the job has to carry the link itself.
type Job struct {
	V             int    `json:"v"`
	ID            string `json:"id"`
	Type          Type   `json:"type"`
	Email         string `json:"email,omitempty"`
	EventID       string `json:"eventId,omitempty"`
	ParticipantID string `json:"participantId,omitempty"`
	Link          string `json:"link,omitempty"`
	From          string `json:"from,omitempty"`
}

// ErrInvalid marks a message the worker can never process. Retrying won't help.
var ErrInvalid = errors.New("invalid job")

func New(t Type) Job {
	var b [16]byte
	rand.Read(b[:])
	return Job{V: Version, ID: hex.EncodeToString(b[:]), Type: t}
}

func Decode(body string) (Job, error) {
	var j Job
	if err := json.Unmarshal([]byte(body), &j); err != nil {
		return j, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if j.V != Version || j.ID == "" {
		return j, fmt.Errorf("%w: version %d, id %q", ErrInvalid, j.V, j.ID)
	}
	return j, j.validate()
}

func (j Job) validate() error {
	need := func(fields ...string) error {
		for _, f := range fields {
			if f == "" {
				return fmt.Errorf("%w: %s job %s is missing a field", ErrInvalid, j.Type, j.ID)
			}
		}
		return nil
	}
	switch j.Type {
	case SignIn:
		return need(j.Email, j.Link)
	case Invite:
		return need(j.EventID, j.ParticipantID, j.Link)
	case Draw, Redraw:
		return need(j.EventID, j.ParticipantID)
	case MessageAlert:
		if j.From != FromSanta && j.From != FromSantee {
			return fmt.Errorf("%w: message alert from %q", ErrInvalid, j.From)
		}
		return need(j.EventID, j.ParticipantID)
	default:
		return fmt.Errorf("%w: unknown type %q", ErrInvalid, j.Type)
	}
}

type Enqueuer interface {
	Enqueue(ctx context.Context, js ...Job) error
}

type SQSClient interface {
	SendMessageBatch(context.Context, *sqs.SendMessageBatchInput, ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error)
}

type Queue struct {
	Client SQSClient
	URL    string
}

// Enqueue sends jobs in batches of 10 (the SQS limit).
func (q Queue) Enqueue(ctx context.Context, js ...Job) error {
	for start := 0; start < len(js); start += 10 {
		batch := js[start:min(start+10, len(js))]
		entries := make([]types.SendMessageBatchRequestEntry, len(batch))
		for i, j := range batch {
			body, err := json.Marshal(j)
			if err != nil {
				return err
			}
			entries[i] = types.SendMessageBatchRequestEntry{Id: aws.String(strconv.Itoa(i)), MessageBody: aws.String(string(body))}
		}
		out, err := q.Client.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{QueueUrl: aws.String(q.URL), Entries: entries})
		if err != nil {
			return err
		}
		if len(out.Failed) > 0 {
			f := out.Failed[0]
			return fmt.Errorf("sqs rejected %d of %d jobs: %s %s", len(out.Failed), len(batch), aws.ToString(f.Code), aws.ToString(f.Message))
		}
	}
	return nil
}
