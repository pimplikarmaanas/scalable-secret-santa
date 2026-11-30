// Package transcode converts uploaded videos to an MP4 that plays in every
// browser. S3 reports each new object under uploads/ to an SQS queue, and the
// transcode Lambda handles those messages here.
package transcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
)

// MaxSeconds is where a video is cut. The page asks for 2 minutes; the extra
// few seconds spare people whose clip runs just over.
const MaxSeconds = 125

// Messages the santa sees when their upload can't be used. A failed upload
// never replaces a video that already works.
const (
	msgNotVideo      = "We couldn't read that file as a video. Try recording again or uploading an MP4."
	msgConvertFailed = "We couldn't convert that video. Try recording again or uploading an MP4."
	msgTooSlow       = "That video took too long to convert. Try a shorter clip, or record at 1080p instead of 4K."
	msgGaveUp        = "Something went wrong on our side while preparing that video. Please try uploading it again."
)

// MaxReceives is how many times SQS delivers a message before moving it to the
// dead-letter queue (maxReceiveCount in infra/lib/resources/sqs.ts).
const MaxReceives = 3

// convertReserve is how long before the Lambda's own deadline ffmpeg is
// stopped. That leaves time to record the failure and queue the email; if the
// Lambda itself timed out, the video would sit at "processing" with nobody told.
const convertReserve = 90 * time.Second

type Store interface {
	GetVideo(ctx context.Context, eventID, santaID, santeeID string) (models.Video, error)
	UpdateVideo(ctx context.Context, eventID, santaID, santeeID, uploadID string, u store.VideoUpdate) error
}

// Objects is the video bucket.
type Objects interface {
	Download(ctx context.Context, key, path string) error
	Upload(ctx context.Context, path, key, contentType string) error
	Delete(ctx context.Context, key string) error
}

type Media interface {
	Probe(ctx context.Context, path string) (Probe, error)
	Convert(ctx context.Context, in, out string, p Probe, maxSec int) error
}

type Transcoder struct {
	Store   Store
	Objects Objects
	Media   Media
	// Queue gets an email job for the santa when their upload fails.
	Queue  jobs.Enqueuer
	TmpDir string // Lambda: /tmp
	Log    *slog.Logger
}

// errDrop means the message can never be processed (or no longer needs to be). It isn't retried.
var errDrop = errors.New("dropped")

// Handle processes a batch of S3 notifications. Failures that might pass on a
// retry (S3 or DynamoDB errors) go back to SQS; after 3 tries SQS moves the
// message to the dead-letter queue, which sets off the alarm.
func (t *Transcoder) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse
	for _, rec := range ev.Records {
		err := t.message(ctx, rec.Body)
		switch {
		case err == nil:
		case errors.Is(err, errDrop):
			t.Log.WarnContext(ctx, "dropping message", "messageId", rec.MessageId, "reason", err)
		default:
			t.Log.ErrorContext(ctx, "transcode failed, will retry", "messageId", rec.MessageId, "error", err)
			if n, _ := strconv.Atoi(rec.Attributes["ApproximateReceiveCount"]); n >= MaxReceives {
				// The last try: it goes to the dead-letter queue next (and the alarm
				// fires), so tell the santa now instead of leaving it at "processing".
				t.giveUp(ctx, rec.Body)
			}
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: rec.MessageId})
		}
	}
	return resp, nil
}

func (t *Transcoder) message(ctx context.Context, body string) error {
	var n events.S3Event
	if err := json.Unmarshal([]byte(body), &n); err != nil {
		return fmt.Errorf("%w: not an S3 notification: %v", errDrop, err)
	}
	// S3 sends an s3:TestEvent with no records when the notification is set up.
	for _, r := range n.Records {
		key, err := url.QueryUnescape(r.S3.Object.Key)
		if err != nil {
			return fmt.Errorf("%w: bad key %q", errDrop, r.S3.Object.Key)
		}
		if err := t.process(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

func (t *Transcoder) process(ctx context.Context, key string) error {
	src, err := video.ParseSourceKey(key)
	if err != nil {
		return fmt.Errorf("%w: %v", errDrop, err)
	}
	log := t.Log.With("eventId", src.EventID, "uploadId", src.UploadID)

	v, err := t.Store.GetVideo(ctx, src.EventID, src.SantaID, src.SanteeID)
	switch {
	case errors.Is(err, store.ErrNotFound):
		return t.stale(ctx, key)
	case err != nil:
		return err
	case v.UploadID != src.UploadID:
		return t.stale(ctx, key)
	case v.Status == models.VideoReady || v.Status == models.VideoFailed:
		// A repeat delivery of a finished upload: just finish the clean-up.
		return t.cleanUp(ctx, src, key)
	}

	if err := t.update(ctx, src, store.VideoUpdate{Status: models.VideoProcessing}); err != nil {
		return t.staleOr(ctx, key, err)
	}

	dir, err := os.MkdirTemp(t.TmpDir, "transcode-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.mp4")

	// Each step is timed and logged, so a slow conversion shows where the time went.
	began := time.Now()
	if err := t.Objects.Download(ctx, key, in); err != nil {
		return err
	}
	log.InfoContext(ctx, "downloaded", "seconds", secondsSince(began), "mb", sizeMB(in))

	p, err := t.Media.Probe(ctx, in)
	if err != nil || !p.HasVideo {
		log.WarnContext(ctx, "upload is not a video", "error", err)
		return t.fail(ctx, src, key, msgNotVideo)
	}
	log.InfoContext(ctx, "probed", "codec", p.VideoCodec, "width", p.Width, "height", p.Height,
		"fps", p.FPS, "durationSec", p.DurationSec, "hdr", p.HDR)

	began = time.Now()
	convCtx, cancel := convertContext(ctx)
	defer cancel()
	if err := t.Media.Convert(convCtx, in, out, p, MaxSeconds); err != nil {
		switch {
		case ctx.Err() != nil:
			return err // the Lambda itself is out of time: let SQS retry
		case convCtx.Err() != nil:
			// Retrying would run out of time again.
			log.ErrorContext(ctx, "ffmpeg ran out of time", "seconds", secondsSince(began))
			return t.fail(ctx, src, key, msgTooSlow)
		}
		log.ErrorContext(ctx, "ffmpeg failed", "error", err, "seconds", secondsSince(began))
		return t.fail(ctx, src, key, msgConvertFailed)
	}
	log.InfoContext(ctx, "converted", "seconds", secondsSince(began), "mb", sizeMB(out))
	// Probe the result for its real length (the input may have been cut).
	if op, err := t.Media.Probe(ctx, out); err == nil && op.DurationSec > 0 {
		p.DurationSec = op.DurationSec
	}

	outKey := video.OutputKey(src.EventID, src.UploadID)
	began = time.Now()
	if err := t.Objects.Upload(ctx, out, outKey, "video/mp4"); err != nil {
		return err
	}
	log.InfoContext(ctx, "uploaded", "seconds", secondsSince(began))
	err = t.update(ctx, src, store.VideoUpdate{
		Status: models.VideoReady, OutputKey: outKey, DurationSec: math.Min(p.DurationSec, MaxSeconds),
	})
	if errors.Is(err, store.ErrStaleVideo) {
		// A newer upload started while this one converted; this MP4 is for nobody.
		if delErr := t.Objects.Delete(ctx, outKey); delErr != nil {
			return delErr
		}
		return t.stale(ctx, key)
	}
	if err != nil {
		return err
	}
	log.InfoContext(ctx, "video ready", "durationSec", p.DurationSec, "hdr", p.HDR)
	return t.cleanUp(ctx, src, key)
}

// convertContext stops ffmpeg convertReserve before the Lambda's deadline.
func convertContext(ctx context.Context) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, deadline.Add(-convertReserve))
}

func secondsSince(t time.Time) float64 {
	return math.Round(time.Since(t).Seconds()*10) / 10
}

// sizeMB is a file's size for the logs; 0 if it can't be read.
func sizeMB(path string) float64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return math.Round(float64(fi.Size())/(1<<20)*10) / 10
}

func (t *Transcoder) update(ctx context.Context, src video.Source, u store.VideoUpdate) error {
	return t.Store.UpdateVideo(ctx, src.EventID, src.SantaID, src.SanteeID, src.UploadID, u)
}

// fail records an upload that can never work and emails the santa. The video
// that played before, if any, still does.
func (t *Transcoder) fail(ctx context.Context, src video.Source, key, msg string) error {
	if err := t.update(ctx, src, store.VideoUpdate{Status: models.VideoFailed, Error: msg}); err != nil {
		return t.staleOr(ctx, key, err)
	}
	alert := jobs.New(jobs.VideoFailed)
	alert.EventID, alert.ParticipantID, alert.UploadID = src.EventID, src.SantaID, src.UploadID
	if err := t.Queue.Enqueue(ctx, alert); err != nil {
		// The failure is recorded and shows on the page; only the email is lost.
		t.Log.ErrorContext(ctx, "could not queue the failure email", "uploadId", src.UploadID, "error", err)
	}
	return t.cleanUp(ctx, src, key)
}

// giveUp marks a conversion that kept failing as failed and emails the santa.
// Only a video still at "processing" for this upload is changed: one that got
// as far as "ready" (and only failed its clean-up) is left alone. Errors are
// just logged; the message is on its way to the dead-letter queue anyway.
func (t *Transcoder) giveUp(ctx context.Context, body string) {
	var n events.S3Event
	if err := json.Unmarshal([]byte(body), &n); err != nil {
		return
	}
	for _, r := range n.Records {
		key, err := url.QueryUnescape(r.S3.Object.Key)
		if err != nil {
			continue
		}
		src, err := video.ParseSourceKey(key)
		if err != nil {
			continue
		}
		err = t.update(ctx, src, store.VideoUpdate{Status: models.VideoFailed, Error: msgGaveUp, OnlyIfStatus: models.VideoProcessing})
		if err != nil {
			if !errors.Is(err, store.ErrStaleVideo) {
				t.Log.ErrorContext(ctx, "could not mark the video failed", "uploadId", src.UploadID, "error", err)
			}
			continue
		}
		alert := jobs.New(jobs.VideoFailed)
		alert.EventID, alert.ParticipantID, alert.UploadID = src.EventID, src.SantaID, src.UploadID
		if err := t.Queue.Enqueue(ctx, alert); err != nil {
			t.Log.ErrorContext(ctx, "could not queue the failure email", "uploadId", src.UploadID, "error", err)
		}
	}
}

// cleanUp deletes the original upload and the MP4 this upload replaced.
func (t *Transcoder) cleanUp(ctx context.Context, src video.Source, key string) error {
	v, err := t.Store.GetVideo(ctx, src.EventID, src.SantaID, src.SanteeID)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if v.UploadID == src.UploadID && v.PreviousKey != "" {
		if v.PreviousKey != v.OutputKey {
			if err := t.Objects.Delete(ctx, v.PreviousKey); err != nil {
				return err
			}
		}
		err := t.update(ctx, src, store.VideoUpdate{Status: v.Status, ClearPrevious: true})
		if err != nil && !errors.Is(err, store.ErrStaleVideo) {
			return err
		}
	}
	return t.Objects.Delete(ctx, key)
}

// stale handles an upload that a newer one has replaced: its original is deleted and nothing else changes.
func (t *Transcoder) stale(ctx context.Context, key string) error {
	if err := t.Objects.Delete(ctx, key); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s was replaced by a newer upload", errDrop, key)
}

func (t *Transcoder) staleOr(ctx context.Context, key string, err error) error {
	if errors.Is(err, store.ErrStaleVideo) {
		return t.stale(ctx, key)
	}
	return err
}
