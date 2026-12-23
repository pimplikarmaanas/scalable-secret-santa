package supercut

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type fakeBucket struct {
	mu      sync.Mutex
	objects map[string]string
	failGet error
	hang    bool // downloads run until the task's time is up, like a stalled transfer
}

func (b *fakeBucket) Download(ctx context.Context, key, path string) error {
	b.mu.Lock()
	hang := b.hang
	b.mu.Unlock()
	if hang {
		<-ctx.Done()
		return ctx.Err()
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failGet != nil {
		return b.failGet
	}
	body, ok := b.objects[key]
	if !ok {
		return fmt.Errorf("%w: %s", models.ErrNotFound, key)
	}
	return os.WriteFile(path, []byte(body), 0o600)
}

func (b *fakeBucket) Upload(_ context.Context, path, key, _ string) error {
	body, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.objects[key] = string(body)
	return nil
}

func (b *fakeBucket) Delete(_ context.Context, key string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.objects, key)
	return nil
}

func (b *fakeBucket) DeleteObjects(_ context.Context, keys []string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, k := range keys {
		delete(b.objects, k)
	}
	return nil
}

func (b *fakeBucket) get(key string) (string, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.objects[key]
	return v, ok
}

func (b *fakeBucket) keysWithPrefix(prefix string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for k := range b.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out
}

// fakeMedia reads a file's text: "notvideo" has no video stream, "probefail" makes ffprobe error, "broken" fails
// conversion, "slow" runs until stopped, "panic" panics.
type fakeMedia struct{ failJoin bool }

func (fakeMedia) Probe(_ context.Context, path string) (models.Probe, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return models.Probe{}, err
	}
	switch s := string(b); {
	case strings.Contains(s, "notvideo"):
		return models.Probe{HasAudio: true, DurationSec: 60}, nil
	case strings.Contains(s, "probefail"):
		return models.Probe{}, errors.New("ffprobe: signal: killed")
	case strings.Contains(s, "panic"):
		panic("nil map in probe")
	}
	return models.Probe{HasVideo: true, HasAudio: true, Width: 1280, Height: 720, DurationSec: 60}, nil
}

func (fakeMedia) NormalizeClip(ctx context.Context, in, out string, _ models.Probe) error {
	b, _ := os.ReadFile(in)
	switch s := string(b); {
	case strings.Contains(s, "slow"):
		<-ctx.Done()
		return errors.New("ffmpeg: signal: killed")
	case strings.Contains(s, "broken"):
		return errors.New("ffmpeg: exit status 1")
	}
	return os.WriteFile(out, append([]byte("part:"), b...), 0o600)
}

func (m fakeMedia) Join(_ context.Context, parts []string, out string) error {
	if m.failJoin {
		return errors.New("ffmpeg: exit status 1")
	}
	var bodies []string
	for _, p := range parts {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		bodies = append(bodies, string(b))
	}
	return os.WriteFile(out, []byte(strings.Join(bodies, "|")), 0o600)
}

type fakeQueue struct {
	mu    sync.Mutex
	tasks []models.SupercutTask
}

func (q *fakeQueue) EnqueueSupercut(_ context.Context, ts ...models.SupercutTask) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.tasks = append(q.tasks, ts...)
	return nil
}

func (q *fakeQueue) take() []models.SupercutTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	ts := q.tasks
	q.tasks = nil
	return ts
}

type fakeJobs struct {
	mu   sync.Mutex
	jobs []models.Job
}

func (q *fakeJobs) Enqueue(_ context.Context, js ...models.Job) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, js...)
	return nil
}

func localStore(t *testing.T) *clients.DynamoDB {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_ENDPOINT not set; run scripts/test-dynamodb.sh")
	}
	db := dynamodb.New(dynamodb.Options{
		Region:       "us-east-2",
		BaseEndpoint: aws.String(endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	table := fmt.Sprintf("test-%d", time.Now().UnixNano())
	if err := clients.CreateTable(context.Background(), db, table); err != nil {
		t.Fatalf("create table in DynamoDB Local: %v", err)
	}
	t.Cleanup(func() { db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)}) })
	return clients.NewDynamoDB(db, table)
}

const eventID = "evt_1"

type rig struct {
	t      *testing.T
	st     *clients.DynamoDB
	bucket *fakeBucket
	queue  *fakeQueue
	jobs   *fakeJobs
	w      *Worker
}

func newRig(t *testing.T) *rig {
	st := localStore(t)
	r := &rig{t: t, st: st, bucket: &fakeBucket{objects: map[string]string{}}, queue: &fakeQueue{}, jobs: &fakeJobs{}}
	r.w = &Worker{
		Store: st, Objects: r.bucket, Media: fakeMedia{}, Queue: r.queue, Jobs: r.jobs, TmpDir: t.TempDir(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return r
}

// start begins a run with one clip per body; an empty body means the source video is gone.
func (r *rig) start(runID string, bodies ...string) []models.SupercutTask {
	r.t.Helper()
	sc := models.Supercut{RunID: runID, Skipped: []models.SupercutSkip{}}
	tasks := make([]models.SupercutTask, len(bodies))
	for n, body := range bodies {
		key := fmt.Sprintf("videos/%s/vid_%d.mp4", eventID, n)
		if body != "" {
			r.bucket.objects[key] = body
		}
		sc.Clips = append(sc.Clips, models.SupercutClip{N: n, SantaID: fmt.Sprintf("santa%d", n), SanteeID: fmt.Sprintf("santee%d", n), Key: key})
		tasks[n] = models.SupercutTask{V: models.JobVersion, Type: models.SupercutClipTask, EventID: eventID, RunID: runID, N: n}
	}
	if _, err := r.st.StartSupercut(context.Background(), eventID, sc); err != nil {
		r.t.Fatal(err)
	}
	return tasks
}

func (r *rig) deliver(ctx context.Context, receives int, ts ...models.SupercutTask) events.SQSEventResponse {
	r.t.Helper()
	var ev events.SQSEvent
	for i, task := range ts {
		b, _ := json.Marshal(task)
		ev.Records = append(ev.Records, events.SQSMessage{
			MessageId: fmt.Sprintf("m%d", i), Body: string(b),
			Attributes: map[string]string{"ApproximateReceiveCount": fmt.Sprint(receives)},
		})
	}
	resp, err := r.w.Handle(ctx, ev)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp
}

func (r *rig) supercut() models.Supercut {
	r.t.Helper()
	sc, err := r.st.GetSupercut(context.Background(), eventID)
	if err != nil {
		r.t.Fatal(err)
	}
	return sc
}

func skipReasons(sc models.Supercut) map[string]string {
	out := map[string]string{}
	for _, sk := range sc.Skipped {
		out[sk.SantaID] = sk.Reason
	}
	return out
}

func TestSupercutIsMade(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tasks := r.start("cut_1", "ana", "notvideo", "", "broken", "ben")

	for _, task := range tasks {
		if resp := r.deliver(ctx, 1, task); len(resp.BatchItemFailures) != 0 {
			t.Fatalf("clip %d: %+v", task.N, resp)
		}
	}
	// SQS can deliver a message twice: the repeat counts nothing.
	r.deliver(ctx, 1, tasks[0])

	sc := r.supercut()
	if sc.ClipsDone != 5 || sc.Status != models.SupercutBuilding {
		t.Fatalf("after the clips: %d of %d done, %s", sc.ClipsDone, sc.ClipsTotal, sc.Status)
	}
	want := map[string]string{"santa1": models.SkipFailed, "santa2": models.SkipMissing, "santa3": models.SkipFailed}
	if got := skipReasons(sc); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("skipped = %v, want %v", got, want)
	}
	joins := r.queue.take()
	if len(joins) == 0 {
		t.Fatal("the last clip didn't queue the join")
	}
	for _, j := range joins {
		if j.Type != models.SupercutJoinTask || j.RunID != "cut_1" || j.EventID != eventID {
			t.Errorf("queued %+v", j)
		}
	}

	r.deliver(ctx, 1, joins[0])
	sc = r.supercut()
	out := models.SupercutKey(eventID, "cut_1")
	if sc.Status != models.SupercutReady || sc.OutputKey != out || sc.DurationSec != 60 || sc.ReadyAt == "" {
		t.Fatalf("after the join: %+v", sc)
	}
	if body, _ := r.bucket.get(out); body != "part:ana|part:ben" {
		t.Errorf("supercut = %q, want Ana's then Ben's part", body)
	}
	if parts := r.bucket.keysWithPrefix(models.SupercutPartPrefix); len(parts) != 0 {
		t.Errorf("parts left behind: %v", parts)
	}
	// Repeated joins (one per repeated last clip) find the run finished and do nothing.
	for _, j := range joins {
		if resp := r.deliver(ctx, 1, j); len(resp.BatchItemFailures) != 0 {
			t.Errorf("repeated join: %+v", resp)
		}
	}
	if r.supercut().ReadyAt != sc.ReadyAt {
		t.Error("a repeated join made the supercut again")
	}
}

func TestLastClipsFinishingAtOnceQueueTheJoin(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	bodies := make([]string, 8)
	for i := range bodies {
		bodies[i] = fmt.Sprintf("clip%d", i)
	}
	tasks := r.start("cut_1", bodies...)
	var wg sync.WaitGroup
	for _, task := range append(tasks, tasks...) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.deliver(ctx, 1, task)
		}()
	}
	wg.Wait()
	sc := r.supercut()
	if sc.ClipsDone != 8 || len(sc.DoneClips) != 8 {
		t.Fatalf("clipsDone = %d, doneClips = %v; want each of 8 counted once", sc.ClipsDone, sc.DoneClips)
	}
	if joins := r.queue.take(); len(joins) == 0 {
		t.Fatal("no join queued")
	}
}

func TestClipOfAReplacedRunIsIgnored(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	old := r.start("cut_1", "ana")
	if err := r.st.FailSupercut(ctx, eventID, "cut_1", "ffmpeg broke", true); err != nil {
		t.Fatal(err)
	}
	r.start("cut_2", "ana")
	if resp := r.deliver(ctx, 1, old[0]); len(resp.BatchItemFailures) != 0 {
		t.Fatalf("old clip: %+v", resp)
	}
	if sc := r.supercut(); sc.ClipsDone != 0 {
		t.Errorf("the old run's clip was counted in the new run: %+v", sc)
	}
	if parts := r.bucket.keysWithPrefix(models.SupercutPartPrefix); len(parts) != 0 {
		t.Errorf("the old run's clip was converted: %v", parts)
	}
}

func TestSlowClipIsLeftOut(t *testing.T) {
	r := newRig(t)
	tasks := r.start("cut_1", "slow", "ana")
	ctx, cancel := context.WithTimeout(context.Background(), taskReserve+convertReserve+200*time.Millisecond)
	defer cancel()
	if resp := r.deliver(ctx, 1, tasks[0]); len(resp.BatchItemFailures) != 0 {
		t.Fatalf("slow clip: %+v", resp)
	}
	if got := skipReasons(r.supercut()); got["santa0"] != models.SkipFailed {
		t.Errorf("slow clip: skipped = %v", got)
	}
}

func TestNoUsableClipsFailsTheRun(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tasks := r.start("cut_1", "broken", "")
	r.deliver(ctx, 1, tasks...)
	r.deliver(ctx, 1, r.queue.take()[0])
	sc := r.supercut()
	if sc.Status != models.SupercutFailed || sc.Error != msgNoClips || sc.Failures != 1 {
		t.Errorf("no usable clips: %+v", sc)
	}
}

func TestFailedJoinFailsTheRunAndCleansUp(t *testing.T) {
	r := newRig(t)
	r.w.Media = fakeMedia{failJoin: true}
	ctx := context.Background()
	r.deliver(ctx, 1, r.start("cut_1", "ana", "ben")...)
	r.deliver(ctx, 1, r.queue.take()[0])
	sc := r.supercut()
	if sc.Status != models.SupercutFailed || sc.Error != msgJoinFailed || sc.Failures != 1 || sc.OutputKey != "" {
		t.Errorf("failed join: %+v", sc)
	}
	if parts := r.bucket.keysWithPrefix(models.SupercutPartPrefix); len(parts) != 0 {
		t.Errorf("parts left behind: %v", parts)
	}
}

func TestErrorsOnOurSideFailTheBuild(t *testing.T) {
	for _, step := range []string{"clip", "join"} {
		t.Run(step, func(t *testing.T) {
			r := newRig(t)
			ctx := context.Background()
			tasks := r.start("cut_1", "ana", "ben")
			task := tasks[0]
			if step == "join" {
				r.deliver(ctx, 1, tasks...)
				task = r.queue.take()[0]
			}

			// S3 keeps failing: retried, and on the last delivery the whole build fails, so the host can try again.
			r.bucket.failGet = errors.New("s3: internal error")
			if resp := r.deliver(ctx, 1, task); len(resp.BatchItemFailures) != 1 {
				t.Fatalf("first failure should be retried: %+v", resp)
			}
			if sc := r.supercut(); sc.Status != models.SupercutBuilding {
				t.Fatalf("failed before the last delivery: %+v", sc)
			}
			r.deliver(ctx, MaxReceives, task)
			sc := r.supercut()
			if sc.Status != models.SupercutFailed || sc.Error != msgGaveUp || sc.Failures != 1 {
				t.Errorf("after the last delivery: %+v", sc)
			}
			if len(skipReasons(sc)) != 0 {
				t.Errorf("a clip was left out for an error on our side: %v", skipReasons(sc))
			}
			if parts := r.bucket.keysWithPrefix(models.SupercutPartPrefix); len(parts) != 0 {
				t.Errorf("parts left behind: %v", parts)
			}

			// The other clip, still in the queue, finds the build failed and does nothing.
			r.bucket.failGet = nil
			if resp := r.deliver(ctx, 1, tasks[1]); len(resp.BatchItemFailures) != 0 {
				t.Errorf("clip after the build failed: %+v", resp)
			}
		})
	}
}

func TestUsableClipsKeepTheirOrder(t *testing.T) {
	sc := models.Supercut{
		Clips: []models.SupercutClip{{N: 0, SantaID: "a", SanteeID: "b"}, {N: 1, SantaID: "c", SanteeID: "d"}, {N: 2, SantaID: "e", SanteeID: "f"}},
		Skipped: []models.SupercutSkip{
			{SantaID: "x", SanteeID: "y", Reason: models.SkipYouTube},
			{SantaID: "c", SanteeID: "d", Reason: models.SkipMissing},
		},
	}
	var got []int
	for _, c := range sc.UsableClips() {
		got = append(got, c.N)
	}
	if !slices.Equal(got, []int{0, 2}) {
		t.Errorf("usable = %v", got)
	}
}

// failedEmails returns the runs the host was emailed about.
func (r *rig) failedEmails() []string {
	r.jobs.mu.Lock()
	defer r.jobs.mu.Unlock()
	var runs []string
	for _, j := range r.jobs.jobs {
		if j.Type != models.JobSupercutFailed || j.EventID != eventID || j.ID != "supercut-failed-"+j.RunID {
			r.t.Errorf("queued %+v", j)
		}
		runs = append(runs, j.RunID)
	}
	return runs
}

func TestFailedBuildEmailsTheHost(t *testing.T) {
	r := newRig(t)
	r.w.Media = fakeMedia{failJoin: true}
	ctx := context.Background()
	r.deliver(ctx, 1, r.start("cut_1", "ana", "ben")...)
	if got := r.failedEmails(); len(got) != 0 {
		t.Fatalf("emailed before anything failed: %v", got)
	}
	r.deliver(ctx, 1, r.queue.take()[0])
	if got := r.failedEmails(); !slices.Equal(got, []string{"cut_1"}) {
		t.Errorf("emails = %v, want one for cut_1", got)
	}
}

func TestTryAgainAfterAFailureFinishes(t *testing.T) {
	// The failed run had counted clip 0; the new run must count it again, not think it's done.
	r := newRig(t)
	ctx := context.Background()
	first := r.start("cut_1", "ana", "ben")
	r.deliver(ctx, 1, first[0])
	if err := r.st.FailSupercut(ctx, eventID, "cut_1", "ffmpeg broke", true); err != nil {
		t.Fatal(err)
	}
	r.queue.take()
	r.deliver(ctx, 1, r.start("cut_2", "ana", "ben")...)
	sc := r.supercut()
	if sc.ClipsDone != 2 || len(sc.DoneClips) != 2 {
		t.Fatalf("second try: clipsDone = %d, doneClips = %v; want both clips counted", sc.ClipsDone, sc.DoneClips)
	}
	joins := r.queue.take()
	if len(joins) == 0 {
		t.Fatal("the second try never queued its join")
	}
	r.deliver(ctx, 1, joins[0])
	if sc := r.supercut(); sc.Status != models.SupercutReady {
		t.Errorf("second try: %+v", sc)
	}
}

func TestProbeErrorIsRetriedNotLeftOut(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	tasks := r.start("cut_1", "probefail", "ana")
	if resp := r.deliver(ctx, 1, tasks[0]); len(resp.BatchItemFailures) != 1 {
		t.Fatalf("probe error should be retried: %+v", resp)
	}
	if sc := r.supercut(); sc.ClipsDone != 0 || len(sc.Skipped) != 0 {
		t.Errorf("probe error left the clip out: %+v", sc)
	}
	r.deliver(ctx, MaxReceives, tasks[0])
	if sc := r.supercut(); sc.Status != models.SupercutFailed || sc.Error != msgGaveUp {
		t.Errorf("probe error on the last delivery: %+v", sc)
	}
}

func TestCrashOrStallOnTheLastDeliveryFailsTheBuild(t *testing.T) {
	t.Run("panic", func(t *testing.T) {
		r := newRig(t)
		tasks := r.start("cut_1", "panic")
		if resp := r.deliver(context.Background(), MaxReceives, tasks[0]); len(resp.BatchItemFailures) != 1 {
			t.Fatalf("panic: %+v", resp)
		}
		if sc := r.supercut(); sc.Status != models.SupercutFailed || sc.Error != msgGaveUp {
			t.Errorf("after a panic: %+v", sc)
		}
	})
	t.Run("stalled download", func(t *testing.T) {
		r := newRig(t)
		tasks := r.start("cut_1", "ana")
		r.bucket.hang = true
		// The Lambda has taskReserve + a moment left: the download is stopped in time to mark the build failed.
		ctx, cancel := context.WithTimeout(context.Background(), taskReserve+200*time.Millisecond)
		defer cancel()
		if resp := r.deliver(ctx, MaxReceives, tasks[0]); len(resp.BatchItemFailures) != 1 {
			t.Fatalf("stalled: %+v", resp)
		}
		if sc := r.supercut(); sc.Status != models.SupercutFailed || sc.Error != msgGaveUp {
			t.Errorf("after a stall: %+v", sc)
		}
		if got := r.failedEmails(); len(got) != 1 {
			t.Errorf("emails = %v", got)
		}
	})
}

// raceMedia runs another delivery of the same join while this one is joining.
type raceMedia struct {
	fakeMedia
	during func()
}

func (m *raceMedia) Join(ctx context.Context, parts []string, out string) error {
	if f := m.during; f != nil {
		m.during = nil
		f()
	}
	return m.fakeMedia.Join(ctx, parts, out)
}

func TestOverlappingJoinsKeepTheFinishedFile(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.deliver(ctx, 1, r.start("cut_1", "ana", "ben")...)
	join := r.queue.take()[0]
	r.w.Media = &raceMedia{during: func() { r.deliver(ctx, 1, join) }}
	if resp := r.deliver(ctx, 1, join); len(resp.BatchItemFailures) != 0 {
		t.Errorf("second join: %+v", resp)
	}
	if sc := r.supercut(); sc.Status != models.SupercutReady {
		t.Fatalf("after both joins: %+v", sc)
	}
	if _, ok := r.bucket.get(models.SupercutKey(eventID, "cut_1")); !ok {
		t.Error("the second join deleted the finished supercut")
	}
}

func TestJoinOfAFailedRunDeletesItsFile(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.deliver(ctx, 1, r.start("cut_1", "ana")...)
	r.w.Media = &raceMedia{during: func() {
		if err := r.st.FailSupercut(ctx, eventID, "cut_1", "gave up", true); err != nil {
			t.Error(err)
		}
	}}
	r.deliver(ctx, 1, r.queue.take()[0])
	if _, ok := r.bucket.get(models.SupercutKey(eventID, "cut_1")); ok {
		t.Error("a failed run left its file behind")
	}
}
