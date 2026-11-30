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
	"time"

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
	MessageAlert Type = "email.message_alert" // EventID, ParticipantID (recipient), From
	// VideoFailed tells a santa their video upload didn't work.
	VideoFailed Type = "email.video_failed" // EventID, ParticipantID (santa), UploadID
	// VideoUploadCheck sends no email. It looks again, later, at an upload the
	// page started, and fails it if the file never arrived.
	VideoUploadCheck Type = "video.upload_check" // EventID, ParticipantID (santa), UploadID
	// VideosUnlocked tells everyone the host has unlocked the event's videos.
	VideosUnlocked Type = "email.videos_unlocked" // EventID, ParticipantID
	// EventUpdated tells a guest the host changed when, where or the budget.
	EventUpdated Type = "email.event_updated" // EventID, ParticipantID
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
	UploadID      string `json:"uploadId,omitempty"`
	// NotBefore (RFC 3339) holds a job back longer than SQS can: the worker
	// queues it again, with the same ID, until then. Used for the cooldown
	// between new-note emails.
	NotBefore string `json:"notBefore,omitempty"`

	// Delay holds the job back before the worker sees it (SQS allows up to 15 minutes).
	Delay time.Duration `json:"-"`
}

// MaxDelay is the longest SQS can hold back a message.
const MaxDelay = 15 * time.Minute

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
	case Draw, VideosUnlocked, EventUpdated:
		return need(j.EventID, j.ParticipantID)
	case MessageAlert:
		if j.From != FromSanta && j.From != FromSantee {
			return fmt.Errorf("%w: message alert from %q", ErrInvalid, j.From)
		}
		return need(j.EventID, j.ParticipantID)
	case VideoFailed, VideoUploadCheck:
		return need(j.EventID, j.ParticipantID, j.UploadID)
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
	// Check them all first, so a bad one can't fail the call after earlier batches went out.
	for _, j := range js {
		if j.Delay < 0 || j.Delay > MaxDelay {
			return fmt.Errorf("job %s: delay %s must be between 0 and %s", j.ID, j.Delay, MaxDelay)
		}
	}
	for start := 0; start < len(js); start += 10 {
		batch := js[start:min(start+10, len(js))]
		entries := make([]types.SendMessageBatchRequestEntry, len(batch))
		for i, j := range batch {
			body, err := json.Marshal(j)
			if err != nil {
				return err
			}
			entries[i] = types.SendMessageBatchRequestEntry{
				Id: aws.String(strconv.Itoa(i)), MessageBody: aws.String(string(body)),
				DelaySeconds: int32(j.Delay / time.Second),
			}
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
