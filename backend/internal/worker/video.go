package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
)

// santaVideo is the video a santa is making for their current santee.
func (w *Worker) santaVideo(ctx context.Context, job jobs.Job) (models.Participant, models.Video, error) {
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

// checkUpload handles a VideoUploadCheck. While the file hasn't arrived it
// checks again later; once it's been too long, the upload is marked failed and
// the santa gets an email.
func (w *Worker) checkUpload(ctx context.Context, job jobs.Job) error {
	p, v, err := w.santaVideo(ctx, job)
	if err != nil {
		return err
	}
	switch {
	case v.Status == models.VideoFailed && v.Error == video.MsgUploadNotDone:
		// An earlier try marked it failed but couldn't queue the email: queue it now.
	case v.Status != models.VideoUploading:
		return nil // the file arrived; the transcoder takes it from here
	default:
		started, err := time.Parse(time.RFC3339, v.UpdatedAt)
		if err == nil && w.Now().Sub(started) < video.UploadGiveUpAfter {
			next := jobs.New(jobs.VideoUploadCheck)
			next.EventID, next.ParticipantID, next.UploadID = job.EventID, job.ParticipantID, job.UploadID
			next.Delay = video.UploadCheckEvery
			return w.Queue.Enqueue(ctx, next)
		}
		err = w.Store.UpdateVideo(ctx, job.EventID, p.ID, p.SanteeID, job.UploadID,
			// Only if it's still uploading: the file may have arrived since we read it.
			store.VideoUpdate{Status: models.VideoFailed, Error: video.MsgUploadNotDone, OnlyIfStatus: models.VideoUploading})
		if errors.Is(err, store.ErrStaleVideo) {
			return nil // replaced or arrived just now
		}
		if err != nil {
			return err
		}
		w.Log.InfoContext(ctx, "upload never arrived", "eventId", job.EventID, "uploadId", job.UploadID)
	}
	alert := jobs.New(jobs.VideoFailed)
	alert.EventID, alert.ParticipantID, alert.UploadID = job.EventID, job.ParticipantID, job.UploadID
	return w.Queue.Enqueue(ctx, alert)
}
