// Package supercut makes an event's supercut in two steps, each one SQS message and one Lambda run:
// a clip step per video (convert it to the shared part format) and, once every clip is counted, one join step.
package supercut

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

// Must match maxReceiveCount on the SQS queue.
const MaxReceives = 3

// ffmpeg is stopped this long before the Lambda's deadline, to leave time to record the result.
const convertReserve = 90 * time.Second

// Each task stops this long before the Lambda's deadline, so a slow download or upload ends as an error the task can
// handle (on the last delivery, by failing the build) instead of the Lambda being killed with the build left running.
const taskReserve = 30 * time.Second

const (
	msgNoClips     = "None of the videos could be used in the supercut."
	msgJoinFailed  = "We couldn't join the videos into a supercut."
	msgJoinTooSlow = "Joining the videos took too long."
	msgGaveUp      = "Something went wrong on our side while making the supercut."
)

type Worker struct {
	Store   models.SupercutStore
	Objects models.SupercutObjects
	Media   models.SupercutMedia
	Queue   models.SupercutQueue
	Jobs    models.Enqueuer // emails the host when a build fails
	TmpDir  string
	Log     *slog.Logger
}

var errDrop = errors.New("dropped")

func (w *Worker) Handle(ctx context.Context, ev events.SQSEvent) (events.SQSEventResponse, error) {
	var resp events.SQSEventResponse
	for _, rec := range ev.Records {
		err := w.guarded(ctx, rec.Body)
		switch {
		case err == nil:
		case errors.Is(err, errDrop):
			w.Log.WarnContext(ctx, "dropping supercut task", "messageId", rec.MessageId, "reason", err)
		default:
			w.Log.ErrorContext(ctx, "supercut task failed, will retry", "messageId", rec.MessageId, "error", err)
			if n, _ := strconv.Atoi(rec.Attributes["ApproximateReceiveCount"]); n >= MaxReceives {
				w.giveUp(ctx, rec.Body)
			}
			resp.BatchItemFailures = append(resp.BatchItemFailures, events.SQSBatchItemFailure{ItemIdentifier: rec.MessageId})
		}
	}
	return resp, nil
}

// guarded runs one task with taskReserve left before the Lambda's deadline, and turns a panic into an error, so the
// caller can still fail the build on the last delivery.
func (w *Worker) guarded(ctx context.Context, body string) (err error) {
	taskCtx, cancel := deadlineBefore(ctx, taskReserve)
	defer cancel()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return w.message(taskCtx, body)
}

func (w *Worker) message(ctx context.Context, body string) error {
	t, err := models.DecodeSupercutTask(body)
	if err != nil {
		return fmt.Errorf("%w: %v", errDrop, err)
	}
	sc, err := w.Store.GetSupercut(ctx, t.EventID)
	if errors.Is(err, models.ErrNotFound) {
		return fmt.Errorf("%w: event %s has no supercut", errDrop, t.EventID)
	}
	if err != nil {
		return err
	}
	if sc.RunID != t.RunID || sc.Status != models.SupercutBuilding {
		return fmt.Errorf("%w: run %s is %s or was replaced", errDrop, t.RunID, sc.Status)
	}
	if t.Type == models.SupercutJoinTask {
		return w.join(ctx, t, sc)
	}
	return w.clip(ctx, t, sc)
}

func (w *Worker) clip(ctx context.Context, t models.SupercutTask, sc models.Supercut) error {
	log := w.Log.With("eventId", t.EventID, "runId", t.RunID, "n", t.N)
	c, ok := sc.Clip(t.N)
	if !ok {
		return fmt.Errorf("%w: run %s has no clip %d", errDrop, t.RunID, t.N)
	}
	if sc.ClipCounted(t.N) {
		return w.maybeJoin(ctx, t, sc.ClipsDone, sc.ClipsTotal)
	}
	skip := func(reason string) error {
		return w.count(ctx, t, &models.SupercutSkip{SantaID: c.SantaID, SanteeID: c.SanteeID, Reason: reason})
	}

	dir, err := os.MkdirTemp(w.TmpDir, "clip-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "in.mp4"), filepath.Join(dir, "part.mp4")

	began := time.Now()
	err = w.Objects.Download(ctx, c.Key, in)
	if errors.Is(err, models.ErrNotFound) {
		log.WarnContext(ctx, "clip's video is gone (expired?), leaving it out", "key", c.Key)
		return skip(models.SkipMissing)
	}
	if err != nil {
		return err
	}
	// The input is a video our transcoder made, so a probe error is trouble on our side (disk, process, time):
	// retry it, and fail the build if it keeps happening, rather than leave the video out of a final supercut.
	p, err := w.Media.Probe(ctx, in)
	if err != nil {
		return fmt.Errorf("probe clip %d: %w", t.N, err)
	}
	if !p.HasVideo {
		log.WarnContext(ctx, "clip has no video stream, leaving it out")
		return skip(models.SkipFailed)
	}

	convCtx, cancel := deadlineBefore(ctx, convertReserve)
	defer cancel()
	if err := w.Media.NormalizeClip(convCtx, in, out, p); err != nil {
		if ctx.Err() != nil {
			return err
		}
		log.ErrorContext(ctx, "clip conversion failed, leaving it out", "error", err, "timedOut", convCtx.Err() != nil)
		return skip(models.SkipFailed)
	}
	log.InfoContext(ctx, "clip converted", "seconds", secondsSince(began), "durationSec", p.DurationSec,
		"width", p.Width, "height", p.Height, "audio", p.HasAudio)

	if err := w.Objects.Upload(ctx, out, models.SupercutPartKey(t.EventID, t.RunID, t.N), "video/mp4"); err != nil {
		return err
	}
	return w.count(ctx, t, nil)
}

func (w *Worker) count(ctx context.Context, t models.SupercutTask, skip *models.SupercutSkip) error {
	done, total, _, err := w.Store.ClipDone(ctx, t.EventID, t.RunID, t.N, skip)
	if errors.Is(err, models.ErrStaleSupercut) {
		return fmt.Errorf("%w: run %s ended while clip %d was converted", errDrop, t.RunID, t.N)
	}
	if err != nil {
		return err
	}
	return w.maybeJoin(ctx, t, done, total)
}

// maybeJoin queues the join once every clip is counted. A repeated delivery of the last clip queues it again,
// which is harmless: the join does nothing once the run has finished.
func (w *Worker) maybeJoin(ctx context.Context, t models.SupercutTask, done, total int) error {
	if done < total {
		return nil
	}
	return w.Queue.EnqueueSupercut(ctx, models.SupercutTask{
		V: models.JobVersion, Type: models.SupercutJoinTask, EventID: t.EventID, RunID: t.RunID,
	})
}

func (w *Worker) join(ctx context.Context, t models.SupercutTask, sc models.Supercut) error {
	log := w.Log.With("eventId", t.EventID, "runId", t.RunID)
	if sc.ClipsDone < sc.ClipsTotal {
		return fmt.Errorf("%w: run %s has %d of %d clips", errDrop, t.RunID, sc.ClipsDone, sc.ClipsTotal)
	}
	clips := sc.UsableClips()
	if len(clips) == 0 {
		return w.fail(ctx, t, msgNoClips)
	}

	dir, err := os.MkdirTemp(w.TmpDir, "join-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	began := time.Now()
	parts := make([]string, len(clips))
	keys := make([]string, len(clips))
	for i, c := range clips {
		keys[i] = models.SupercutPartKey(t.EventID, t.RunID, c.N)
		parts[i] = filepath.Join(dir, fmt.Sprintf("part-%d.mp4", c.N))
		if err := w.Objects.Download(ctx, keys[i], parts[i]); err != nil {
			return err
		}
	}
	log.InfoContext(ctx, "parts downloaded", "parts", len(parts), "seconds", secondsSince(began))

	out := filepath.Join(dir, "supercut.mp4")
	began = time.Now()
	joinCtx, cancel := deadlineBefore(ctx, convertReserve)
	defer cancel()
	if err := w.Media.Join(joinCtx, parts, out); err != nil {
		if ctx.Err() != nil {
			return err
		}
		log.ErrorContext(ctx, "join failed", "error", err, "timedOut", joinCtx.Err() != nil)
		if joinCtx.Err() != nil {
			return w.fail(ctx, t, msgJoinTooSlow)
		}
		return w.fail(ctx, t, msgJoinFailed)
	}
	var duration float64
	if p, err := w.Media.Probe(ctx, out); err == nil {
		duration = p.DurationSec
	}
	log.InfoContext(ctx, "joined", "seconds", secondsSince(began), "mb", sizeMB(out), "durationSec", duration)

	outKey := models.SupercutKey(t.EventID, t.RunID)
	if err := w.Objects.Upload(ctx, out, outKey, "video/mp4"); err != nil {
		return err
	}
	err = w.Store.FinishSupercut(ctx, t.EventID, t.RunID, outKey, duration)
	if errors.Is(err, models.ErrStaleSupercut) {
		// Every join of a run writes the same key, so if this run is already ready (a second join running at the same
		// time, or a retried write that had worked), the file is the finished supercut: keep it.
		cur, err := w.Store.GetSupercut(ctx, t.EventID)
		if err != nil && !errors.Is(err, models.ErrNotFound) {
			return err
		}
		if err == nil && cur.Status == models.SupercutReady && cur.OutputKey == outKey {
			log.InfoContext(ctx, "supercut was already ready", "key", outKey)
			w.deleteParts(ctx, keys)
			return nil
		}
		if err := w.Objects.Delete(ctx, outKey); err != nil {
			return err
		}
		return fmt.Errorf("%w: run %s ended before its join finished", errDrop, t.RunID)
	}
	if err != nil {
		return err
	}
	log.InfoContext(ctx, "supercut ready", "key", outKey, "clips", len(clips), "skipped", len(sc.Clips)-len(clips))
	w.deleteParts(ctx, keys)
	return nil
}

// fail ends the run. It counts as one of the host's tries, since the clips were already converted.
func (w *Worker) fail(ctx context.Context, t models.SupercutTask, msg string) error {
	err := w.Store.FailSupercut(ctx, t.EventID, t.RunID, msg, true)
	if errors.Is(err, models.ErrStaleSupercut) {
		return fmt.Errorf("%w: run %s already ended", errDrop, t.RunID)
	}
	if err != nil {
		return err
	}
	w.Log.WarnContext(ctx, "supercut failed", "eventId", t.EventID, "runId", t.RunID, "reason", msg)
	w.deleteParts(ctx, w.partsOf(ctx, t))
	w.emailHost(ctx, t)
	return nil
}

// emailHost tells the host the build failed. The build is already marked failed, so an error here is only logged:
// the host still sees it on the videos page.
func (w *Worker) emailHost(ctx context.Context, t models.SupercutTask) {
	if w.Jobs == nil {
		return
	}
	j := models.NewJob(models.JobSupercutFailed)
	j.ID = "supercut-failed-" + t.RunID
	j.EventID, j.RunID = t.EventID, t.RunID
	if err := w.Jobs.Enqueue(ctx, j); err != nil {
		w.Log.ErrorContext(ctx, "could not queue the supercut failed email", "eventId", t.EventID, "runId", t.RunID, "error", err)
	}
}

func (w *Worker) partsOf(ctx context.Context, t models.SupercutTask) []string {
	sc, err := w.Store.GetSupercut(ctx, t.EventID)
	if err != nil {
		return nil
	}
	keys := make([]string, len(sc.Clips))
	for i, c := range sc.Clips {
		keys[i] = models.SupercutPartKey(t.EventID, t.RunID, c.N)
	}
	return keys
}

// deleteParts removes the converted parts. If it fails, the bucket's lifecycle rule removes them within 2 days.
func (w *Worker) deleteParts(ctx context.Context, keys []string) {
	if len(keys) == 0 {
		return
	}
	if err := w.Objects.DeleteObjects(ctx, keys); err != nil {
		w.Log.WarnContext(ctx, "could not delete supercut parts", "error", err)
	}
}

// giveUp runs on a task's last delivery, after repeated S3, DynamoDB or Lambda errors: trouble on our side, not
// with the video. It fails the build rather than leaving the clip out, because a finished supercut is final and
// the host can try a failed one again.
func (w *Worker) giveUp(ctx context.Context, body string) {
	t, err := models.DecodeSupercutTask(body)
	if err != nil {
		return
	}
	if err := w.fail(ctx, t, msgGaveUp); err != nil && !errors.Is(err, errDrop) {
		w.Log.ErrorContext(ctx, "could not mark the supercut failed", "runId", t.RunID, "error", err)
	}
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
