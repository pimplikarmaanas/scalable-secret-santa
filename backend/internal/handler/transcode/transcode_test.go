package transcode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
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
	hang    bool // downloads run until the time is up, like a stalled transfer
}

func (b *fakeBucket) Download(ctx context.Context, key, path string) error {
	if b.hang {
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
		return fmt.Errorf("no such key %s", key)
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

func (b *fakeBucket) has(key string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.objects[key]
	return ok
}

type fakeMedia struct {
	duringConvert func()
}

func (fakeMedia) Probe(_ context.Context, path string) (models.Probe, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return models.Probe{}, err
	}
	switch s := string(b); {
	case strings.HasPrefix(s, "mp4:"):
		return models.Probe{HasVideo: true, DurationSec: MaxSeconds}, nil
	case strings.Contains(s, "video"):
		return models.Probe{HasVideo: true, HasAudio: true, DurationSec: 400}, nil
	}
	return models.Probe{}, errors.New("Invalid data found when processing input")
}

func (m fakeMedia) Convert(ctx context.Context, in, out string, _ models.Probe, _ int) error {
	if m.duringConvert != nil {
		m.duringConvert()
	}
	b, _ := os.ReadFile(in)
	if strings.Contains(string(b), "slow") {
		<-ctx.Done()
		return errors.New("ffmpeg: signal: killed")
	}
	if strings.Contains(string(b), "broken") {
		return errors.New("ffmpeg: exit status 1")
	}
	return os.WriteFile(out, append([]byte("mp4:"), b...), 0o600)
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

type rig struct {
	t      *testing.T
	st     *clients.DynamoDB
	bucket *fakeBucket
	tc     *Transcoder
	media  *fakeMedia
	queue  *fakeQueue
}

type fakeQueue struct{ jobs []models.Job }

func (q *fakeQueue) Enqueue(_ context.Context, js ...models.Job) error {
	q.jobs = append(q.jobs, js...)
	return nil
}

func newRig(t *testing.T) *rig {
	st := localStore(t)
	b := &fakeBucket{objects: map[string]string{}}
	m := &fakeMedia{}
	q := &fakeQueue{}
	tc := &Transcoder{
		Store: st, Objects: b, Media: m, Queue: q, TmpDir: t.TempDir(),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return &rig{t, st, b, tc, m, q}
}

const ev, santa, santee = "evt_1", "p_alice", "p_bob"

func (r *rig) upload(uploadID, contents string) string {
	r.t.Helper()
	key := models.SourceKey(ev, santa, santee, uploadID)
	err := r.st.StartVideoUpload(context.Background(), ev, models.Video{
		SantaID: santa, SanteeID: santee, UploadID: uploadID, Status: models.VideoUploading,
		ContentType: "video/quicktime", SourceKey: key, UpdatedAt: "2026-11-23T00:00:00Z",
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.bucket.objects[key] = contents
	return key
}

func notification(keys ...string) string {
	var n events.S3Event
	for _, k := range keys {
		var rec events.S3EventRecord
		rec.EventName = "ObjectCreated:Post"
		rec.S3.Object.Key = k
		n.Records = append(n.Records, rec)
	}
	b, _ := json.Marshal(n)
	return string(b)
}

func (r *rig) handle(body string) (retried bool) {
	r.t.Helper()
	return r.handleCtx(context.Background(), body)
}

func (r *rig) handleCtx(ctx context.Context, body string) (retried bool) {
	r.t.Helper()
	resp, err := r.tc.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: "m1", Body: body}}})
	if err != nil {
		r.t.Fatal(err)
	}
	return len(resp.BatchItemFailures) > 0
}

func (r *rig) video() models.Video {
	r.t.Helper()
	v, err := r.st.GetVideo(context.Background(), ev, santa, santee)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func TestConvertsAnUpload(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "a video")
	if r.handle(notification(key)) {
		t.Fatal("retried")
	}
	v := r.video()
	want := models.OutputKey(ev, "vid_1")
	if v.Status != models.VideoReady || v.OutputKey != want || v.DurationSec != MaxSeconds || v.PreviousKey != "" {
		t.Fatalf("video = %+v", v)
	}
	if !r.bucket.has(want) || r.bucket.has(key) {
		t.Errorf("bucket = %v", r.bucket.objects)
	}

	if r.handle(notification(key)) {
		t.Fatal("repeat delivery retried")
	}
	if v2 := r.video(); v2.OutputKey != want || v2.Status != models.VideoReady {
		t.Fatalf("after repeat = %+v", v2)
	}
}

func TestReuploadReplacesAndDeletesTheOldMP4(t *testing.T) {
	r := newRig(t)
	r.handle(notification(r.upload("vid_1", "first video")))
	old := models.OutputKey(ev, "vid_1")

	r.handle(notification(r.upload("vid_2", "second video")))
	v := r.video()
	if v.OutputKey != models.OutputKey(ev, "vid_2") || v.PreviousKey != "" {
		t.Fatalf("video = %+v", v)
	}
	if r.bucket.has(old) {
		t.Error("old MP4 was not deleted")
	}
}

func TestBadUploadsFailButKeepTheWorkingVideo(t *testing.T) {
	for _, tc := range []struct{ contents, msg string }{
		{"a spreadsheet", msgNotVideo},
		{"broken video", msgConvertFailed},
	} {
		t.Run(tc.contents, func(t *testing.T) {
			r := newRig(t)
			r.handle(notification(r.upload("vid_1", "good video")))
			good := models.OutputKey(ev, "vid_1")

			key := r.upload("vid_2", tc.contents)
			if r.handle(notification(key)) {
				t.Fatal("a file that can never convert was retried")
			}
			v := r.video()
			if v.Status != models.VideoFailed || v.Error != tc.msg || v.OutputKey != good {
				t.Fatalf("video = %+v", v)
			}
			if !r.bucket.has(good) || r.bucket.has(key) {
				t.Errorf("bucket = %v", r.bucket.objects)
			}
		})
	}
}

func TestAnUploadReplacedBeforeItStartsIsSkipped(t *testing.T) {
	r := newRig(t)
	oldKey := r.upload("vid_1", "first video")
	r.upload("vid_2", "second video")
	if r.handle(notification(oldKey)) {
		t.Fatal("retried")
	}
	if v := r.video(); v.UploadID != "vid_2" || v.Status != models.VideoUploading || v.OutputKey != "" {
		t.Fatalf("video = %+v", v)
	}
	if r.bucket.has(oldKey) || r.bucket.has(models.OutputKey(ev, "vid_1")) {
		t.Errorf("bucket = %v", r.bucket.objects)
	}
}

func TestAnUploadReplacedWhileConvertingIsThrownAway(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "first video")
	r.media.duringConvert = func() { r.upload("vid_2", "second video") }
	if r.handle(notification(key)) {
		t.Fatal("retried")
	}
	if v := r.video(); v.UploadID != "vid_2" || v.OutputKey != "" {
		t.Fatalf("video = %+v", v)
	}
	if r.bucket.has(key) || r.bucket.has(models.OutputKey(ev, "vid_1")) {
		t.Errorf("bucket = %v", r.bucket.objects)
	}
}

func TestS3ErrorsAreRetried(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "a video")
	r.bucket.failGet = errors.New("SlowDown")
	if !r.handle(notification(key)) {
		t.Fatal("not retried")
	}
	if v := r.video(); v.Status != models.VideoProcessing {
		t.Fatalf("video = %+v", v)
	}
	r.bucket.failGet = nil
	if r.handle(notification(key)) {
		t.Fatal("retry failed")
	}
	if v := r.video(); v.Status != models.VideoReady {
		t.Fatalf("after retry = %+v", v)
	}
}

func TestTheLastTryTellsTheSanta(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "a video")
	r.bucket.failGet = errors.New("SlowDown")
	try := func(n int) bool {
		resp, err := r.tc.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{{
			MessageId: "m1", Body: notification(key), Attributes: map[string]string{"ApproximateReceiveCount": strconv.Itoa(n)},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		return len(resp.BatchItemFailures) > 0
	}
	for n := 1; n < MaxReceives; n++ {
		try(n)
		if v := r.video(); v.Status != models.VideoProcessing || len(r.queue.jobs) != 0 {
			t.Fatalf("try %d: video %+v, queued %v", n, v, r.queue.jobs)
		}
	}
	if !try(MaxReceives) {
		t.Error("last try not reported as failed")
	}
	if v := r.video(); v.Status != models.VideoFailed || v.Error != msgGaveUp {
		t.Errorf("after the last try: %+v", v)
	}
	if len(r.queue.jobs) != 1 || r.queue.jobs[0].Type != models.JobVideoFailed || r.queue.jobs[0].ParticipantID != santa {
		t.Errorf("queued %+v, want one failure email to the santa", r.queue.jobs)
	}
}

func TestTheLastTryLeavesAReadyVideoAlone(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "a video")
	if r.handle(notification(key)) {
		t.Fatal("retried")
	}
	r.tc.giveUp(context.Background(), notification(key))
	if v := r.video(); v.Status != models.VideoReady || len(r.queue.jobs) != 0 {
		t.Errorf("video %+v, queued %v", v, r.queue.jobs)
	}
}

func TestUnusableMessagesAreDropped(t *testing.T) {
	r := newRig(t)
	for _, body := range []string{
		`{"Service":"Amazon S3","Event":"s3:TestEvent","Bucket":"b"}`,
		`not json`,
		notification("videos/evt_1/vid_1.mp4"),
		notification("uploads/evt_1/p_alice/p_bob/vid_404"),
	} {
		if r.handle(body) {
			t.Errorf("retried %s", body)
		}
	}
}

func TestFailuresEmailTheSanta(t *testing.T) {
	r := newRig(t)
	r.handle(notification(r.upload("vid_1", "a video")))
	if len(r.queue.jobs) != 0 {
		t.Fatalf("a working upload queued %+v", r.queue.jobs)
	}
	r.handle(notification(r.upload("vid_2", "broken video")))
	q := r.queue.jobs
	if len(q) != 1 || q[0].Type != models.JobVideoFailed || q[0].EventID != ev || q[0].ParticipantID != santa || q[0].UploadID != "vid_2" {
		t.Fatalf("queued %+v, want one failure email for the santa", q)
	}
}

func TestAConversionThatRunsOutOfTimeFailsWithoutRetrying(t *testing.T) {
	r := newRig(t)
	key := r.upload("vid_1", "slow video")
	ctx, cancel := context.WithTimeout(context.Background(), taskReserve+convertReserve+300*time.Millisecond)
	defer cancel()

	if r.handleCtx(ctx, notification(key)) {
		t.Fatal("retried; it would only run out of time again")
	}
	if ctx.Err() != nil {
		t.Fatal("ffmpeg wasn't stopped before the Lambda's deadline")
	}
	if v := r.video(); v.Status != models.VideoFailed || v.Error != msgTooSlow {
		t.Errorf("video = %+v, want failed with the too-slow message", v)
	}
	if len(r.queue.jobs) != 1 || r.queue.jobs[0].Type != models.JobVideoFailed {
		t.Errorf("queued %+v, want the failure email", r.queue.jobs)
	}
	if _, ok := r.bucket.objects[key]; ok {
		t.Error("the original was kept")
	}
}

func TestACrashOrStallOnTheLastTryFailsTheVideo(t *testing.T) {
	last := func(r *rig, ctx context.Context, key string) {
		r.t.Helper()
		resp, err := r.tc.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{
			MessageId: "m1", Body: notification(key), Attributes: map[string]string{"ApproximateReceiveCount": strconv.Itoa(MaxReceives)},
		}}})
		if err != nil {
			r.t.Fatal(err)
		}
		if len(resp.BatchItemFailures) != 1 {
			r.t.Errorf("response = %+v, want the message reported as failed", resp)
		}
		if ctx.Err() != nil {
			r.t.Error("the Lambda's deadline passed")
		}
		if v := r.video(); v.Status != models.VideoFailed || v.Error != msgGaveUp {
			r.t.Errorf("video = %+v", v)
		}
		if len(r.queue.jobs) != 1 || r.queue.jobs[0].Type != models.JobVideoFailed {
			r.t.Errorf("queued %+v, want the failure email", r.queue.jobs)
		}
	}
	t.Run("panic", func(t *testing.T) {
		r := newRig(t)
		r.media.duringConvert = func() { panic("boom") }
		last(r, context.Background(), r.upload("vid_1", "a video"))
	})
	t.Run("stalled download", func(t *testing.T) {
		r := newRig(t)
		r.bucket.hang = true
		ctx, cancel := context.WithTimeout(context.Background(), taskReserve+300*time.Millisecond)
		defer cancel()
		last(r, ctx, r.upload("vid_1", "a video"))
	})
}
