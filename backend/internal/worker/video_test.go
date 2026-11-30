package worker

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func videoJob(typ jobs.Type, uploadID string) jobs.Job {
	j := job(typ, "alice")
	j.UploadID = uploadID
	return j
}

func run(t *testing.T, w *Worker, js ...jobs.Job) events.SQSEventResponse {
	t.Helper()
	var recs []events.SQSMessage
	for i, j := range js {
		recs = append(recs, record(t, "m"+string(rune('1'+i)), j))
	}
	resp, err := w.Handle(context.Background(), events.SQSEvent{Records: recs})
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestVideoFailedEmailGoesToTheSantaOnly(t *testing.T) {
	w, st, sender := setup()
	st.videos["alice"] = models.Video{SantaID: "alice", SanteeID: "bob", UploadID: "vid_2",
		Status: models.VideoFailed, Error: "That video took too long to convert.", OutputKey: "videos/evt_1/vid_1.mp4"}

	run(t, w, videoJob(jobs.VideoFailed, "vid_2"))
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	if m.To != "alice@example.com" {
		t.Errorf("sent to %s, want the santa", m.To)
	}
	for _, want := range []string{"Bob", "took too long", "earlier video is still saved", "Office Party"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("email text is missing %q:\n%s", want, m.Text)
		}
	}
}

func TestVideoFailedEmailIsSkippedOnceSuperseded(t *testing.T) {
	for name, v := range map[string]models.Video{
		"newer upload":       {SantaID: "alice", SanteeID: "bob", UploadID: "vid_3", Status: models.VideoUploading},
		"redrawn":            {SantaID: "alice", SanteeID: "carol", UploadID: "vid_2", Status: models.VideoFailed},
		"retried and worked": {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoReady},
	} {
		t.Run(name, func(t *testing.T) {
			w, st, sender := setup()
			st.videos["alice"] = v
			if resp := run(t, w, videoJob(jobs.VideoFailed, "vid_2")); len(resp.BatchItemFailures) != 0 {
				t.Errorf("job was retried: %v", resp.BatchItemFailures)
			}
			if len(sender.sent) != 0 {
				t.Errorf("sent %d emails, want none", len(sender.sent))
			}
		})
	}
}

func uploading(started time.Time) models.Video {
	return models.Video{SantaID: "alice", SanteeID: "bob", UploadID: "vid_2",
		Status: models.VideoUploading, UpdatedAt: started.Format(time.RFC3339)}
}

func TestUploadCheckWaitsWhileTheUploadMayStillBeGoing(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	st.videos["alice"] = uploading(now.Add(-30 * time.Minute))
	first := videoJob(jobs.VideoUploadCheck, "vid_2")

	run(t, w, first)
	q := w.Queue.(*fakeQueue).jobs
	if len(q) != 1 || q[0].Type != jobs.VideoUploadCheck || q[0].Delay != video.UploadCheckEvery || q[0].UploadID != "vid_2" {
		t.Fatalf("queued %+v, want one more check in %s", q, video.UploadCheckEvery)
	}
	if q[0].ID == first.ID {
		t.Error("the next check needs its own ID, or it would be skipped as already done")
	}
	if st.videos["alice"].Status != models.VideoUploading || len(sender.sent) != 0 {
		t.Error("an upload that may still be going was failed")
	}

	// SQS can deliver a message twice; the second must not start a second chain of checks.
	run(t, w, first)
	if n := len(w.Queue.(*fakeQueue).jobs); n != 1 {
		t.Errorf("a repeated check queued another; %d jobs queued", n)
	}
}

func TestUploadCheckGivesUpAndEmails(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	st.videos["alice"] = uploading(now.Add(-video.UploadGiveUpAfter - time.Minute))

	run(t, w, videoJob(jobs.VideoUploadCheck, "vid_2"))
	if v := st.videos["alice"]; v.Status != models.VideoFailed || v.Error != video.MsgUploadNotDone {
		t.Fatalf("video = %+v, want failed with the not-finished message", v)
	}
	q := w.Queue.(*fakeQueue).jobs
	if len(q) != 1 || q[0].Type != jobs.VideoFailed || q[0].ParticipantID != "alice" || q[0].Delay != 0 {
		t.Fatalf("queued %+v, want one failure email for alice", q)
	}

	// The worker then sends that email.
	run(t, w, q[0])
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "didn't finish") {
		t.Fatalf("sent %+v", sender.sent)
	}
}

func TestUploadCheckStopsOnceTheFileArrived(t *testing.T) {
	for name, v := range map[string]models.Video{
		"converting": {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoProcessing},
		"ready":      {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoReady},
		"replaced":   uploading(now.Add(-3 * time.Hour)), // a newer upload, below
		"bad file":   {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoFailed, Error: "We couldn't read that file as a video."},
	} {
		t.Run(name, func(t *testing.T) {
			w, st, sender := setup()
			w.Now = func() time.Time { return now }
			if name == "replaced" {
				v.UploadID = "vid_3"
			}
			st.videos["alice"] = v
			if resp := run(t, w, videoJob(jobs.VideoUploadCheck, "vid_2")); len(resp.BatchItemFailures) != 0 {
				t.Errorf("job was retried: %v", resp.BatchItemFailures)
			}
			if q := w.Queue.(*fakeQueue).jobs; len(q) != 0 {
				t.Errorf("queued %+v, want nothing", q)
			}
			if st.videos["alice"].Status != v.Status || len(sender.sent) != 0 {
				t.Error("the video was changed or an email sent")
			}
		})
	}
}

func TestGiveUpDoesNotFailAnUploadThatJustArrived(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	v := uploading(now.Add(-3 * time.Hour))
	st.videos["alice"] = v
	// The file arrives between the check's read and its write.
	st.beforeUpdate = func() {
		v := st.videos["alice"]
		v.Status = models.VideoProcessing
		st.videos["alice"] = v
	}
	run(t, w, videoJob(jobs.VideoUploadCheck, "vid_2"))
	if got := st.videos["alice"]; got.Status != models.VideoProcessing {
		t.Errorf("status = %s, want processing", got.Status)
	}
	if q := w.Queue.(*fakeQueue); len(q.jobs) != 0 || len(sender.sent) != 0 {
		t.Errorf("queued %v, sent %d", q.jobs, len(sender.sent))
	}
}

func TestVideosUnlockedEmail(t *testing.T) {
	w, st, sender := setup()
	// Queued but the event isn't unlocked (shouldn't happen): nothing is sent.
	if resp := run(t, w, job(jobs.VideosUnlocked, "bob")); len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Fatalf("sent %d before the unlock, retried %v", len(sender.sent), resp.BatchItemFailures)
	}

	ev := st.events["evt_1"]
	ev.VideosUnlockedAt = now.Format(time.RFC3339)
	st.events["evt_1"] = ev
	run(t, w, job(jobs.VideosUnlocked, "bob"))
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	if m.To != "bob@example.com" || !strings.Contains(m.Subject, "Office Party") || !strings.Contains(m.Text, "unlocked the videos") {
		t.Errorf("email = %+v", m)
	}
	// It doesn't say who had whom.
	if strings.Contains(m.Text, "Carol") || strings.Contains(m.Text, "Alice") {
		t.Errorf("email names a pair:\n%s", m.Text)
	}
}
