package models

import (
	"context"
	"time"
)

type VideoStorage interface {
	PresignUpload(ctx context.Context, key, contentType string) (VideoUpload, error)
	DeleteObjects(ctx context.Context, keys []string) error
}

type VideoPlayback interface {
	PlaybackURL(ctx context.Context, key, downloadAs string, expires time.Time) (string, error)
}

type GoogleVerifier interface {
	Verify(ctx context.Context, idToken string) (Host, error)
}

type Sender interface {
	Send(ctx context.Context, m EmailMessage) error
}

type Enqueuer interface {
	Enqueue(ctx context.Context, js ...Job) error
}

type SupercutQueue interface {
	EnqueueSupercut(ctx context.Context, ts ...SupercutTask) error
}

type TranscodeStore interface {
	GetVideo(ctx context.Context, eventID, santaID, santeeID string) (Video, error)
	UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u VideoUpdate) error
}

type TranscodeObjects interface {
	Download(ctx context.Context, key, path string) error
	Upload(ctx context.Context, path, key, contentType string) error
	Delete(ctx context.Context, key string) error
}

type TranscodeMedia interface {
	Probe(ctx context.Context, path string) (Probe, error)
	Convert(ctx context.Context, in, out string, p Probe, maxSec int) error
}

type WorkerStore interface {
	GetEvent(ctx context.Context, eventID string) (Event, error)
	GetParticipant(ctx context.Context, eventID, participantID string) (Participant, error)
	JobDone(ctx context.Context, jobID string) (bool, error)
	MarkJobDone(ctx context.Context, jobID string, keep time.Duration) error
	GetVideo(ctx context.Context, eventID, santaID, santeeID string) (Video, error)
	UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u VideoUpdate) error
	MarkNoteAlertSent(ctx context.Context, eventID, participantID, from, jobID string, at time.Time) (bool, error)
	AddEmailLink(ctx context.Context, p Participant, rawToken string, expires time.Time) error
}
