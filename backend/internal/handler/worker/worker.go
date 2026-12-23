package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/email"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const rememberDone = 15 * 24 * time.Hour

type Worker struct {
	Store   models.WorkerStore
	Sender  models.Sender
	Queue   models.Enqueuer
	SiteURL string
	Log     *slog.Logger
	MinGap  time.Duration

	Now   func() time.Time
	Sleep func(context.Context, time.Duration) error
	last  time.Time
}

var errSkip = errors.New("job no longer applies")

func (w *Worker) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse
	for _, rec := range ev.Records {
		err := w.process(ctx, rec.Body)
		switch {
		case err == nil:
		case errors.Is(err, errSkip), errors.Is(err, models.ErrInvalidJob):
			w.Log.WarnContext(ctx, "dropping job", "messageId", rec.MessageId, "reason", err)
		default:
			w.Log.ErrorContext(ctx, "job failed, will retry", "messageId", rec.MessageId, "error", err)
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: rec.MessageId})
		}
	}
	return resp, nil
}

func (w *Worker) process(ctx context.Context, body string) error {
	job, err := models.DecodeJob(body)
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
	if job.Type == models.JobVideoUploadCheck {
		if err := w.checkUpload(ctx, job); err != nil {
			return err
		}
		w.markDone(ctx, job)
		return nil
	}
	if job.Type == models.JobMessageAlert {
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
	w.markDone(ctx, job)
	w.Log.InfoContext(ctx, "sent", "jobId", job.ID, "type", job.Type)
	return nil
}

func (w *Worker) checkNoteAlert(ctx context.Context, job models.Job) (wait bool, err error) {
	if until, err := time.Parse(time.RFC3339, job.NotBefore); err == nil {
		if left := until.Sub(w.Now()); left > 0 {
			job.Delay = min(left, models.MaxJobDelay)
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

func (w *Worker) markDone(ctx context.Context, job models.Job) {
	// The email is out; retrying would send it again, so a failure here is only logged.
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

func (w *Worker) build(ctx context.Context, job models.Job) (models.EmailMessage, error) {
	if job.Type == models.JobSignIn {
		return email.Render(email.SignIn, job.Email, models.EmailData{Link: job.Link, SiteURL: w.SiteURL})
	}
	if job.Type == models.JobSupercutFailed {
		return w.supercutFailed(ctx, job)
	}

	ev, err := w.Store.GetEvent(ctx, job.EventID)
	if err != nil {
		return models.EmailMessage{}, gone(err, "event")
	}
	p, err := w.Store.GetParticipant(ctx, job.EventID, job.ParticipantID)
	if err != nil {
		return models.EmailMessage{}, gone(err, "participant")
	}
	d := models.EmailData{
		RecipientName: p.Name, EventName: ev.Name, EventWhen: email.When(ev.Date, ev.Time, ev.TimeZone),
		Location: ev.Location, Virtual: ev.Virtual, CallURL: ev.CallURL,
		Budget: ev.Budget, Link: job.Link, SiteURL: w.SiteURL,
	}

	var name string
	switch job.Type {
	case models.JobInvite:
		name = email.Invite
	case models.JobDraw:
		name = email.Draw
		if p.SanteeID == "" {
			return models.EmailMessage{}, fmt.Errorf("%w: %s has no santee", errSkip, p.ID)
		}
		// The santee's name stays out of the email: the guest unwraps it on the site.
	case models.JobVideoFailed:
		name = email.VideoFailed
		_, v, err := w.santaVideo(ctx, job)
		if err != nil {
			return models.EmailMessage{}, err
		}
		if v.Status != models.VideoFailed {
			return models.EmailMessage{}, fmt.Errorf("%w: upload %s is %s now", errSkip, job.UploadID, v.Status)
		}
		santee, err := w.Store.GetParticipant(ctx, job.EventID, p.SanteeID)
		if err != nil {
			return models.EmailMessage{}, gone(err, "santee")
		}
		d.SanteeName, d.Reason, d.KeptPrevious = santee.Name, v.Error, v.DropExpired(w.Now()).Playable()
		d.Unlocked = ev.VideosUnlockedAt != ""
	case models.JobVideosUnlocked:
		name = email.VideosUnlocked
		if ev.VideosUnlockedAt == "" {
			return models.EmailMessage{}, fmt.Errorf("%w: videos for %s are not unlocked", errSkip, ev.ID)
		}
	case models.JobEventUpdated:
		name = email.EventUpdated
	case models.JobMessageAlert:
		name = email.MessageAlert
		d.FromLabel = "giftee"
		if job.From == models.NotesFromSanta {
			d.FromLabel = "Secret Santa"
		}
	default:
		return models.EmailMessage{}, fmt.Errorf("%w: no email for %s", models.ErrInvalidJob, job.Type)
	}
	if job.Type != models.JobInvite {
		if d.Link, err = w.signInLink(ctx, ev, p); err != nil {
			return models.EmailMessage{}, err
		}
	}
	return email.Render(name, p.Email, d)
}

// supercutFailed emails the host that a supercut build failed, unless they already started another one.
func (w *Worker) supercutFailed(ctx context.Context, job models.Job) (models.EmailMessage, error) {
	ev, err := w.Store.GetEvent(ctx, job.EventID)
	if err != nil {
		return models.EmailMessage{}, gone(err, "event")
	}
	sc, err := w.Store.GetSupercut(ctx, job.EventID)
	if err != nil {
		return models.EmailMessage{}, gone(err, "supercut")
	}
	if sc.RunID != job.RunID || sc.Status != models.SupercutFailed {
		return models.EmailMessage{}, fmt.Errorf("%w: supercut run %s is no longer the failed one", errSkip, job.RunID)
	}
	host, err := w.Store.GetHost(ctx, ev.HostID)
	if err != nil {
		return models.EmailMessage{}, gone(err, "host")
	}
	name := host.Name
	if name == "" {
		name = "there"
	}
	return email.Render(email.SupercutFailed, host.Email, models.EmailData{
		RecipientName: name, EventName: ev.Name, Reason: sc.Error, SiteURL: w.SiteURL,
		TriesLeft: max(models.MaxSupercutFailures-sc.Failures, 0),
		Link:      strings.TrimRight(w.SiteURL, "/") + "/events/" + ev.ID + "/videos",
	})
}

func (w *Worker) signInLink(ctx context.Context, ev models.Event, p models.Participant) (string, error) {
	token := auth.NewToken(auth.InvitePrefix)
	if err := w.Store.AddEmailLink(ctx, p, token, auth.InviteExpiry(w.Now(), ev.Date)); err != nil {
		return "", err
	}
	return w.SiteURL + "/join?token=" + token, nil
}

func gone(err error, what string) error {
	if errors.Is(err, models.ErrNotFound) {
		return fmt.Errorf("%w: %s was deleted", errSkip, what)
	}
	return err
}

func (w *Worker) santaVideo(ctx context.Context, job models.Job) (models.Participant, models.Video, error) {
	p, err := w.Store.GetParticipant(ctx, job.EventID, job.ParticipantID)
	if err != nil {
		return p, models.Video{}, gone(err, "participant")
	}
	if p.SanteeID == "" {
		return p, models.Video{}, fmt.Errorf("%w: %s has no santee", errSkip, p.ID)
	}
	v, err := w.Store.GetVideo(ctx, job.EventID, p.ID, p.SanteeID)
	if err != nil {
		return p, v, gone(err, "video")
	}
	if v.UploadID != job.UploadID {
		return p, v, fmt.Errorf("%w: upload %s was replaced by a newer one", errSkip, job.UploadID)
	}
	return p, v, nil
}

// checkUpload fails a video whose file never arrived, or that has been converting since long after the transcoder's last
// try (it marks each try, and normally fails the video itself; this catches a Lambda that was killed).
func (w *Worker) checkUpload(ctx context.Context, job models.Job) error {
	p, v, err := w.santaVideo(ctx, job)
	if err != nil {
		return err
	}
	msg := models.MsgUploadNotDone
	if v.Status == models.VideoProcessing {
		msg = models.MsgConvertGaveUp
	}
	switch {
	case v.Status == models.VideoFailed && (v.Error == models.MsgUploadNotDone || v.Error == models.MsgConvertGaveUp):
		// An earlier try may have failed the video but not queued its email.
	case v.Status != models.VideoUploading && v.Status != models.VideoProcessing:
		return nil
	default:
		started, err := time.Parse(time.RFC3339, v.UpdatedAt)
		if err == nil && w.Now().Sub(started) < models.UploadGiveUpAfter {
			next := models.NewJob(models.JobVideoUploadCheck)
			next.EventID, next.ParticipantID, next.UploadID = job.EventID, job.ParticipantID, job.UploadID
			next.Delay = models.UploadCheckEvery
			return w.Queue.Enqueue(ctx, next)
		}
		err = w.Store.UpdateVideo(ctx, job.EventID, p.ID, p.SanteeID, job.UploadID,
			models.VideoUpdate{Status: models.VideoFailed, Error: msg, OnlyIfStatus: v.Status})
		if errors.Is(err, models.ErrStaleVideo) {
			return nil
		}
		if err != nil {
			return err
		}
		w.Log.InfoContext(ctx, "upload never arrived or never finished converting", "status", v.Status, "eventId", job.EventID, "uploadId", job.UploadID)
	}
	return w.Queue.Enqueue(ctx, models.VideoFailedJob(job.EventID, job.ParticipantID, job.UploadID))
}
