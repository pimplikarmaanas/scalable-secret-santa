// Package worker runs the background jobs the API puts on SQS.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/email"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

// A job ID is remembered a little longer than SQS can keep retrying it (14 days).
const rememberDone = 15 * 24 * time.Hour

type Store interface {
	GetEvent(ctx context.Context, eventID string) (models.Event, error)
	GetParticipant(ctx context.Context, eventID, participantID string) (models.Participant, error)
	JobDone(ctx context.Context, jobID string) (bool, error)
	MarkJobDone(ctx context.Context, jobID string, keep time.Duration) error
	GetVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error)
	UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u store.VideoUpdate) error
	MarkNoteAlertSent(ctx context.Context, eventID, participantID, from, jobID string, at time.Time) (bool, error)
}

type Worker struct {
	Store  Store
	Sender email.Sender
	// Queue is the worker's own queue, for jobs that queue a follow-up.
	Queue   jobs.Enqueuer
	SiteURL string
	Log     *slog.Logger
	// MinGap spaces out sends from this instance to stay under the SES rate limit.
	MinGap time.Duration

	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
	last  time.Time
}

// errSkip means the job no longer applies (say, the participant was removed). It's dropped, not retried.
var errSkip = errors.New("job no longer applies")

// Handle processes a batch. Only the jobs that fail are reported back, so SQS
// retries just those; after 3 receives SQS moves a job to the dead-letter queue.
func (w *Worker) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse
	for _, rec := range ev.Records {
		err := w.process(ctx, rec.Body)
		switch {
		case err == nil:
		case errors.Is(err, errSkip), errors.Is(err, jobs.ErrInvalid):
			w.Log.WarnContext(ctx, "dropping job", "messageId", rec.MessageId, "reason", err)
		default:
			w.Log.ErrorContext(ctx, "job failed, will retry", "messageId", rec.MessageId, "error", err)
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: rec.MessageId})
		}
	}
	return resp, nil
}

func (w *Worker) process(ctx context.Context, body string) error {
	job, err := jobs.Decode(body)
	if err != nil {
		return err
	}
	done, err := w.Store.JobDone(ctx, job.ID)
	if err != nil {
		return err
	}
	if done {
		return fmt.Errorf("%w: job %s already sent", errSkip, job.ID)
	}
	if job.Type == jobs.VideoUploadCheck {
		if err := w.checkUpload(ctx, job); err != nil {
			return err
		}
		w.markDone(ctx, job)
		return nil
	}
	if job.Type == jobs.MessageAlert {
		wait, err := w.checkNoteAlert(ctx, job)
		if err != nil || wait {
			return err
		}
	}
	msg, err := w.build(ctx, job)
	if err != nil {
		return err
	}
	if err := w.throttle(ctx); err != nil {
		return err
	}
	if err := w.Sender.Send(ctx, msg); err != nil {
		return fmt.Errorf("send %s job %s: %w", job.Type, job.ID, err)
	}
	// The email is out. If this write fails, retrying would send it again, so just log.
	w.markDone(ctx, job)
	w.Log.InfoContext(ctx, "sent", "jobId", job.ID, "type", job.Type)
	return nil
}

// checkNoteAlert runs before a new-note email. Until the job's NotBefore (the
// end of the cooldown since the last one) it queues the job again, with the
// same ID, and reports wait. Then it checks the job is still the recipient's
// pending alert, recording the send time if so; if they've opened the thread
// since it was queued, the job is skipped.
func (w *Worker) checkNoteAlert(ctx context.Context, job jobs.Job) (wait bool, err error) {
	if until, err := time.Parse(time.RFC3339, job.NotBefore); err == nil {
		if left := until.Sub(w.Now()); left > 0 {
			job.Delay = min(left, jobs.MaxDelay)
			return true, w.Queue.Enqueue(ctx, job)
		}
	}
	ok, err := w.Store.MarkNoteAlertSent(ctx, job.EventID, job.ParticipantID, job.From, job.ID, w.Now())
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("%w: they've read the notes since alert %s was queued", errSkip, job.ID)
	}
	return false, nil
}

func (w *Worker) markDone(ctx context.Context, job jobs.Job) {
	if err := w.Store.MarkJobDone(ctx, job.ID, rememberDone); err != nil {
		w.Log.ErrorContext(ctx, "job done but could not mark it", "jobId", job.ID, "error", err)
	}
}

func (w *Worker) throttle(ctx context.Context) error {
	if w.MinGap <= 0 || w.last.IsZero() {
		w.last = w.Now()
		return nil
	}
	if wait := w.last.Add(w.MinGap).Sub(w.Now()); wait > 0 {
		if err := w.Sleep(ctx, wait); err != nil {
			return err
		}
	}
	w.last = w.Now()
	return nil
}

// SleepContext waits for d or until ctx is done.
func SleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (w *Worker) build(ctx context.Context, job jobs.Job) (email.Message, error) {
	if job.Type == jobs.SignIn {
		return email.Render(email.SignIn, job.Email, email.Data{Link: job.Link, SiteURL: w.SiteURL})
	}

	ev, err := w.Store.GetEvent(ctx, job.EventID)
	if err != nil {
		return email.Message{}, gone(err, "event")
	}
	p, err := w.Store.GetParticipant(ctx, job.EventID, job.ParticipantID)
	if err != nil {
		return email.Message{}, gone(err, "participant")
	}
	d := email.Data{
		RecipientName: p.Name, EventName: ev.Name, EventDate: ev.Date, EventTime: ev.Time, TimeZone: ev.TimeZone,
		Location: ev.Location, Virtual: ev.Virtual, CallURL: ev.CallURL,
		Budget: ev.Budget, Link: job.Link, SiteURL: w.SiteURL,
	}

	var name string
	switch job.Type {
	case jobs.Invite:
		name = email.Invite
	case jobs.Draw:
		name = email.Draw
		if p.SanteeID == "" {
			return email.Message{}, fmt.Errorf("%w: %s has no santee", errSkip, p.ID)
		}
		santee, err := w.Store.GetParticipant(ctx, job.EventID, p.SanteeID)
		if err != nil {
			return email.Message{}, gone(err, "santee")
		}
		d.SanteeName = santee.Name
	case jobs.VideoFailed:
		name = email.VideoFailed
		_, v, err := w.santaVideo(ctx, job)
		if err != nil {
			return email.Message{}, err
		}
		if v.Status != models.VideoFailed {
			return email.Message{}, fmt.Errorf("%w: upload %s is %s now", errSkip, job.UploadID, v.Status)
		}
		santee, err := w.Store.GetParticipant(ctx, job.EventID, p.SanteeID)
		if err != nil {
			return email.Message{}, gone(err, "santee")
		}
		d.SanteeName, d.Reason, d.KeptPrevious = santee.Name, v.Error, v.Playable()
	case jobs.VideosUnlocked:
		name = email.VideosUnlocked
		if ev.VideosUnlockedAt == "" {
			return email.Message{}, fmt.Errorf("%w: videos for %s are not unlocked", errSkip, ev.ID)
		}
	case jobs.EventUpdated:
		name = email.EventUpdated
	case jobs.MessageAlert:
		name = email.MessageAlert
		d.FromLabel = "giftee"
		if job.From == jobs.FromSanta {
			d.FromLabel = "Secret Santa"
		}
	default:
		return email.Message{}, fmt.Errorf("%w: no email for %s", jobs.ErrInvalid, job.Type)
	}
	return email.Render(name, p.Email, d)
}

// gone turns a missing item into errSkip; other errors (like throttling) are retried.
func gone(err error, what string) error {
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: %s was deleted", errSkip, what)
	}
	return err
}
