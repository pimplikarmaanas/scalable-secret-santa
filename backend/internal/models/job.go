package models

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const JobVersion = 1

type JobType string

const (
	JobSignIn           JobType = "email.signin"
	JobInvite           JobType = "email.invite"
	JobDraw             JobType = "email.draw"
	JobMessageAlert     JobType = "email.message_alert"
	JobVideoFailed      JobType = "email.video_failed"
	JobVideoUploadCheck JobType = "video.upload_check"
	JobVideosUnlocked   JobType = "email.videos_unlocked"
	JobEventUpdated     JobType = "email.event_updated"
	JobSupercutFailed   JobType = "email.supercut_failed"
)

type Job struct {
	V             int     `json:"v"`
	ID            string  `json:"id"`
	Type          JobType `json:"type"`
	Email         string  `json:"email,omitempty"`
	EventID       string  `json:"eventId,omitempty"`
	ParticipantID string  `json:"participantId,omitempty"`
	Link          string  `json:"link,omitempty"`
	From          string  `json:"from,omitempty"`
	UploadID      string  `json:"uploadId,omitempty"`
	NotBefore     string  `json:"notBefore,omitempty"`
	RunID         string  `json:"runId,omitempty"`

	Delay time.Duration `json:"-"`
}

const MaxJobDelay = 15 * time.Minute

var ErrInvalidJob = errors.New("invalid job")

func NewJob(t JobType) Job {
	var b [16]byte
	rand.Read(b[:])
	return Job{V: JobVersion, ID: hex.EncodeToString(b[:]), Type: t}
}

// VideoFailedJob emails a guest that their upload failed. The ID is fixed per upload, so queuing it again can't email
// them twice.
func VideoFailedJob(eventID, santaID, uploadID string) Job {
	j := NewJob(JobVideoFailed)
	j.ID = "video-failed-" + uploadID
	j.EventID, j.ParticipantID, j.UploadID = eventID, santaID, uploadID
	return j
}

func DecodeJob(body string) (Job, error) {
	var j Job
	if err := json.Unmarshal([]byte(body), &j); err != nil {
		return j, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	if j.V != JobVersion || j.ID == "" {
		return j, fmt.Errorf("%w: version %d, id %q", ErrInvalidJob, j.V, j.ID)
	}
	return j, j.validate()
}

func (j Job) validate() error {
	need := func(fields ...string) error {
		for _, f := range fields {
			if f == "" {
				return fmt.Errorf("%w: %s job %s is missing a field", ErrInvalidJob, j.Type, j.ID)
			}
		}
		return nil
	}
	switch j.Type {
	case JobSignIn:
		return need(j.Email, j.Link)
	case JobInvite:
		return need(j.EventID, j.ParticipantID, j.Link)
	case JobDraw, JobVideosUnlocked, JobEventUpdated:
		return need(j.EventID, j.ParticipantID)
	case JobMessageAlert:
		if j.From != NotesFromSanta && j.From != NotesFromSantee {
			return fmt.Errorf("%w: message alert from %q", ErrInvalidJob, j.From)
		}
		return need(j.EventID, j.ParticipantID)
	case JobSupercutFailed:
		return need(j.EventID, j.RunID)
	case JobVideoFailed, JobVideoUploadCheck:
		return need(j.EventID, j.ParticipantID, j.UploadID)
	default:
		return fmt.Errorf("%w: unknown type %q", ErrInvalidJob, j.Type)
	}
}
