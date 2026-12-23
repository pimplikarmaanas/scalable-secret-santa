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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const MaxSeconds = 305

const (
	msgNotVideo      = "We couldn't read that file as a video. Try recording again or uploading an MP4."
	msgConvertFailed = "We couldn't convert that video. Try recording again or uploading an MP4."
	msgTooSlow       = "That video took too long to convert. Try a shorter clip, record at 1080p instead of 4K, or use a YouTube link instead."
	msgGaveUp        = models.MsgConvertGaveUp
)

// Must match maxReceiveCount on the SQS queue.
const MaxReceives = 3

// Each message stops this long before the Lambda's deadline, so a slow download or upload ends as an error Handle can act
// on (on the last delivery, by failing the video) instead of the Lambda being killed with the video left converting.
const taskReserve = 30 * time.Second

// ffmpeg is stopped this long before that, to leave time to upload the result: 90 s before the Lambda's deadline.
const convertReserve = 60 * time.Second

type Transcoder struct {
	Store   models.TranscodeStore
	Objects models.TranscodeObjects
	Media   models.TranscodeMedia
	Queue   models.Enqueuer
	TmpDir  string
	Log     *slog.Logger
}

var errDrop = errors.New("dropped")

func (t *Transcoder) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse
	for _, rec := range ev.Records {
		err := t.guarded(ctx, rec.Body)
		switch {
		case err == nil:
		case errors.Is(err, errDrop):
			t.Log.WarnContext(ctx, "dropping message", "messageId", rec.MessageId, "reason", err)
		default:
			t.Log.ErrorContext(ctx, "transcode failed, will retry", "messageId", rec.MessageId, "error", err)
			if n, _ := strconv.Atoi(rec.Attributes["ApproximateReceiveCount"]); n >= MaxReceives {
				t.giveUp(ctx, rec.Body)
			}
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: rec.MessageId})
		}
	}
	return resp, nil
}

// guarded handles one message with taskReserve left before the Lambda's deadline, and turns a panic into an error.
func (t *Transcoder) guarded(ctx context.Context, body string) (err error) {
	taskCtx, cancel := deadlineBefore(ctx, taskReserve)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return t.message(taskCtx, body)
}

func (t *Transcoder) message(ctx context.Context, body string) error {
	var n events.S3Event
	if err := json.Unmarshal([]byte(body), &n); err != nil {
		return fmt.Errorf("%w: not an S3 notification: %v", errDrop, err)
	}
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
	src, err := models.ParseSourceKey(key)
	if err != nil {
		return fmt.Errorf("%w: %v", errDrop, err)
	}
	log := t.Log.With("eventId", src.EventID, "uploadId", src.UploadID)

	v, err := t.Store.GetVideo(ctx, src.EventID, src.SantaID, src.SanteeID)
	switch {
	case errors.Is(err, models.ErrNotFound):
		return t.stale(ctx, key)
	case err != nil:
		return err
	case v.UploadID != src.UploadID:
		return t.stale(ctx, key)
	case v.Status == models.VideoReady || v.Status == models.VideoFailed:
		return t.cleanUp(ctx, src, key)
	}

	if err := t.update(ctx, src, models.VideoUpdate{Status: models.VideoProcessing}); err != nil {
		return t.staleOr(ctx, key, err)
	}

	dir, err := os.MkdirTemp(t.TmpDir, "transcode-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out.mp4")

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
	convCtx, cancel := deadlineBefore(ctx, convertReserve)
	defer cancel()
	if err := t.Media.Convert(convCtx, in, out, p, MaxSeconds); err != nil {
		switch {
		case ctx.Err() != nil:
			return err
		case convCtx.Err() != nil:
			log.ErrorContext(ctx, "ffmpeg ran out of time", "seconds", secondsSince(began))
			return t.fail(ctx, src, key, msgTooSlow)
		}
		log.ErrorContext(ctx, "ffmpeg failed", "error", err, "seconds", secondsSince(began))
		return t.fail(ctx, src, key, msgConvertFailed)
	}
	log.InfoContext(ctx, "converted", "seconds", secondsSince(began), "mb", sizeMB(out))
	if op, err := t.Media.Probe(ctx, out); err == nil && op.DurationSec > 0 {
		p.DurationSec = op.DurationSec
	}

	outKey := models.OutputKey(src.EventID, src.UploadID)
	began = time.Now()
	if err := t.Objects.Upload(ctx, out, outKey, "video/mp4"); err != nil {
		return err
	}
	log.InfoContext(ctx, "uploaded", "seconds", secondsSince(began))
	err = t.update(ctx, src, models.VideoUpdate{
		Status: models.VideoReady, OutputKey: outKey, DurationSec: math.Min(p.DurationSec, MaxSeconds),
	})
	if errors.Is(err, models.ErrStaleVideo) {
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

func deadlineBefore(ctx context.Context, reserve time.Duration) (context.Context, context.CancelFunc) {
	deadline, ok := ctx.Deadline()
	if !ok {
		return context.WithCancel(ctx)
	}
	return context.WithDeadline(ctx, deadline.Add(-reserve))
}

func secondsSince(t time.Time) float64 {
	return math.Round(time.Since(t).Seconds()*10) / 10
}

func sizeMB(path string) float64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return math.Round(float64(fi.Size())/(1<<20)*10) / 10
}

func (t *Transcoder) update(ctx context.Context, src models.VideoSource, u models.VideoUpdate) error {
	return t.Store.UpdateVideo(ctx, src.EventID, src.SantaID, src.SanteeID, src.UploadID, u)
}

func (t *Transcoder) fail(ctx context.Context, src models.VideoSource, key, msg string) error {
	if err := t.update(ctx, src, models.VideoUpdate{Status: models.VideoFailed, Error: msg}); err != nil {
		return t.staleOr(ctx, key, err)
	}
	alert := models.NewJob(models.JobVideoFailed)
	alert.EventID, alert.ParticipantID, alert.UploadID = src.EventID, src.SantaID, src.UploadID
	if err := t.Queue.Enqueue(ctx, alert); err != nil {
		t.Log.ErrorContext(ctx, "could not queue the failure email", "uploadId", src.UploadID, "error", err)
	}
	return t.cleanUp(ctx, src, key)
}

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
		src, err := models.ParseSourceKey(key)
		if err != nil {
			continue
		}
		err = t.update(ctx, src, models.VideoUpdate{Status: models.VideoFailed, Error: msgGaveUp, OnlyIfStatus: models.VideoProcessing})
		if err != nil {
			if !errors.Is(err, models.ErrStaleVideo) {
				t.Log.ErrorContext(ctx, "could not mark the video failed", "uploadId", src.UploadID, "error", err)
			}
			continue
		}
		alert := models.NewJob(models.JobVideoFailed)
		alert.EventID, alert.ParticipantID, alert.UploadID = src.EventID, src.SantaID, src.UploadID
		if err := t.Queue.Enqueue(ctx, alert); err != nil {
			t.Log.ErrorContext(ctx, "could not queue the failure email", "uploadId", src.UploadID, "error", err)
		}
	}
}

func (t *Transcoder) cleanUp(ctx context.Context, src models.VideoSource, key string) error {
	v, err := t.Store.GetVideo(ctx, src.EventID, src.SantaID, src.SanteeID)
	if err != nil && !errors.Is(err, models.ErrNotFound) {
		return err
	}
	if v.UploadID == src.UploadID && v.PreviousKey != "" {
		if v.PreviousKey != v.OutputKey {
			if err := t.Objects.Delete(ctx, v.PreviousKey); err != nil {
				return err
			}
		}
		err := t.update(ctx, src, models.VideoUpdate{Status: v.Status, ClearPrevious: true})
		if err != nil && !errors.Is(err, models.ErrStaleVideo) {
			return err
		}
	}
	return t.Objects.Delete(ctx, key)
}

func (t *Transcoder) stale(ctx context.Context, key string) error {
	if err := t.Objects.Delete(ctx, key); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s was replaced by a newer upload", errDrop, key)
}

func (t *Transcoder) staleOr(ctx context.Context, key string, err error) error {
	if errors.Is(err, models.ErrStaleVideo) {
		return t.stale(ctx, key)
	}
	return err
}
