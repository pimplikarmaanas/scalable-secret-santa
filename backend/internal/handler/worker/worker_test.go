package worker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type fakeStore struct {
	events       map[string]models.Event
	participants map[string]models.Participant
	done         map[string]bool
	videos       map[string]models.Video
	getErr       error
	beforeUpdate func()
	links        []emailLink
	hosts        map[string]models.Host
	supercut     *models.Supercut
}

func (f *fakeStore) GetHost(_ context.Context, id string) (models.Host, error) {
	h, ok := f.hosts[id]
	if !ok {
		return h, models.ErrNotFound
	}
	return h, nil
}

func (f *fakeStore) GetSupercut(_ context.Context, _ string) (models.Supercut, error) {
	if f.supercut == nil {
		return models.Supercut{}, models.ErrNotFound
	}
	return *f.supercut, nil
}

type emailLink struct {
	participantID, token string
	expires              time.Time
}

func (f *fakeStore) AddEmailLink(_ context.Context, p models.Participant, rawToken string, expires time.Time) error {
	f.links = append(f.links, emailLink{p.ID, rawToken, expires})
	return nil
}

func (f *fakeStore) GetVideo(_ context.Context, _, santaID, santeeID string) (models.Video, error) {
	v, ok := f.videos[santaID]
	if !ok || v.SanteeID != santeeID {
		return models.Video{}, models.ErrNotFound
	}
	return v, nil
}

func (f *fakeStore) UpdateVideo(_ context.Context, _, santaID, santeeID, uploadID string, u models.VideoUpdate) error {
	if f.beforeUpdate != nil {
		f.beforeUpdate()
	}
	v, ok := f.videos[santaID]
	if !ok || v.SanteeID != santeeID || v.UploadID != uploadID || (u.OnlyIfStatus != "" && v.Status != u.OnlyIfStatus) {
		return models.ErrStaleVideo
	}
	v.Status, v.Error = u.Status, u.Error
	f.videos[santaID] = v
	return nil
}

type fakeQueue struct {
	jobs []models.Job
	err  error
}

func (q *fakeQueue) Enqueue(_ context.Context, js ...models.Job) error {
	if q.err != nil {
		return q.err
	}
	q.jobs = append(q.jobs, js...)
	return nil
}

func (f *fakeStore) GetEvent(_ context.Context, id string) (models.Event, error) {
	if f.getErr != nil {
		return models.Event{}, f.getErr
	}
	ev, ok := f.events[id]
	if !ok {
		return ev, models.ErrNotFound
	}
	return ev, nil
}

func (f *fakeStore) GetParticipant(_ context.Context, _, id string) (models.Participant, error) {
	p, ok := f.participants[id]
	if !ok {
		return p, models.ErrNotFound
	}
	return p, nil
}

func (f *fakeStore) MarkNoteAlertSent(_ context.Context, _, id, from, jobID string, at time.Time) (bool, error) {
	p, ok := f.participants[id]
	if pending, _ := p.NoteAlert(from); !ok || pending != jobID {
		return false, nil
	}
	if from == models.NotesFromSanta {
		p.AlertedFromSantaAt = at.UTC().Format(time.RFC3339)
	} else {
		p.AlertedFromSanteeAt = at.UTC().Format(time.RFC3339)
	}
	f.participants[id] = p
	return true, nil
}

func (f *fakeStore) JobDone(_ context.Context, id string) (bool, error) { return f.done[id], nil }

func (f *fakeStore) MarkJobDone(_ context.Context, id string, _ time.Duration) error {
	f.done[id] = true
	return nil
}

type fakeSender struct {
	sent    []models.EmailMessage
	failFor map[string]bool
}

func (f *fakeSender) Send(_ context.Context, m models.EmailMessage) error {
	if f.failFor[m.To] {
		return errors.New("ses: throttled")
	}
	f.sent = append(f.sent, m)
	return nil
}

func setup() (*Worker, *fakeStore, *fakeSender) {
	st := &fakeStore{
		events: map[string]models.Event{"evt_1": {ID: "evt_1", Name: "Office Party", Budget: "$25", HostID: "host_1"}},
		hosts:  map[string]models.Host{"host_1": {ID: "host_1", Email: "host@example.com", Name: "Hana"}},
		participants: map[string]models.Participant{
			"alice": {ID: "alice", Name: "Alice", Email: "alice@example.com", SanteeID: "bob"},
			"bob":   {ID: "bob", Name: "Bob", Email: "bob@example.com", SanteeID: "carol"},
			"carol": {ID: "carol", Name: "Carol", Email: "carol@example.com", SanteeID: "alice"},
		},
		done:   map[string]bool{},
		videos: map[string]models.Video{},
	}
	sender := &fakeSender{failFor: map[string]bool{}}
	w := &Worker{
		Store: st, Sender: sender, Queue: &fakeQueue{}, SiteURL: "https://flockmas.xyz",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: time.Now, Sleep: func(context.Context, time.Duration) error { return nil },
	}
	return w, st, sender
}

func record(t *testing.T, id string, j models.Job) events.SQSMessage {
	t.Helper()
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	return events.SQSMessage{MessageId: id, Body: string(b)}
}

func job(typ models.JobType, participant string) models.Job {
	j := models.NewJob(typ)
	j.EventID, j.ParticipantID = "evt_1", participant
	return j
}

func failedIDs(resp events.SQSEventResponse) []string {
	var ids []string
	for _, f := range resp.BatchItemFailures {
		ids = append(ids, f.ItemIdentifier)
	}
	return ids
}

func TestOnlyTheFailedJobIsRetried(t *testing.T) {
	w, _, sender := setup()
	sender.failFor["bob@example.com"] = true
	resp, err := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{
		record(t, "m1", job(models.JobDraw, "alice")),
		record(t, "m2", job(models.JobDraw, "bob")),
		record(t, "m3", job(models.JobDraw, "carol")),
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := failedIDs(resp); len(got) != 1 || got[0] != "m2" {
		t.Fatalf("failures = %v, want [m2]", got)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("sent %d emails, want 2", len(sender.sent))
	}
}

func TestDrawEmailKeepsTheSanteeASurprise(t *testing.T) {
	w, _, sender := setup()
	if _, err := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(models.JobDraw, "alice"))}}); err != nil {
		t.Fatal(err)
	}
	m := sender.sent[0]
	if m.To != "alice@example.com" || strings.Contains(m.Subject+m.Text+m.HTML, "Bob") || !strings.Contains(m.Subject, "Office Party") {
		t.Errorf("unexpected email: %+v", m)
	}
}

func TestFollowUpEmailsCarryTheirOwnSignInLink(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	ev := st.events["evt_1"]
	ev.VideosUnlockedAt = now.Format(time.RFC3339)
	st.events["evt_1"] = ev
	run(t, w, job(models.JobDraw, "alice"), job(models.JobEventUpdated, "alice"), job(models.JobVideosUnlocked, "bob"))
	if len(sender.sent) != 3 || len(st.links) != 3 {
		t.Fatalf("sent %d emails and saved %d links, want 3 of each", len(sender.sent), len(st.links))
	}
	for i, m := range sender.sent {
		l := st.links[i]
		want := "https://flockmas.xyz/join?token=" + l.token
		if !strings.HasPrefix(l.token, "inv_") || !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("email %d is missing its own link %s:\n%s", i, want, m.Text)
		}
		if strings.Contains(m.Text, "flockmas.xyz/me") {
			t.Errorf("email %d still links to /me", i)
		}
		if !l.expires.After(now.Add(models.VideoKeep - time.Hour)) {
			t.Errorf("link %d expires %s, too soon", i, l.expires)
		}
	}
	if st.links[0].token == st.links[1].token || st.links[2].participantID != "bob" {
		t.Errorf("links = %+v, want a new one per email for its recipient", st.links)
	}
}

func TestSkippedEmailsSaveNoLink(t *testing.T) {
	w, st, _ := setup()
	run(t, w, job(models.JobVideosUnlocked, "bob"), job(models.JobDraw, "removed-person"))
	if len(st.links) != 0 {
		t.Errorf("saved %d links for emails that were not sent", len(st.links))
	}
}

func TestRepeatedDeliveryIsSentOnce(t *testing.T) {
	w, _, sender := setup()
	rec := record(t, "m1", job(models.JobDraw, "alice"))
	for range 2 {
		resp, err := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{rec}})
		if err != nil || len(resp.BatchItemFailures) != 0 {
			t.Fatalf("resp %+v, err %v", resp, err)
		}
	}
	if len(sender.sent) != 1 {
		t.Errorf("sent %d emails, want 1", len(sender.sent))
	}
}

func TestJobsThatCanNeverWorkAreDroppedNotRetried(t *testing.T) {
	w, _, sender := setup()
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{
		{MessageId: "bad", Body: "not json"},
		record(t, "gone", job(models.JobDraw, "removed-person")),
	}})
	if len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Errorf("failures %v, sent %d; want none", failedIDs(resp), len(sender.sent))
	}
}

func TestDatabaseErrorsAreRetried(t *testing.T) {
	w, st, _ := setup()
	st.getErr = errors.New("dynamodb: throttled")
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(models.JobDraw, "alice"))}})
	if got := failedIDs(resp); len(got) != 1 {
		t.Errorf("failures = %v, want [m1]", got)
	}
}

func TestSignInAndAlertEmails(t *testing.T) {
	w, st, sender := setup()
	signin := models.NewJob(models.JobSignIn)
	signin.Email, signin.Link = "host@example.com", "https://flockmas.xyz/signin?token=lgn_x"
	alert := job(models.JobMessageAlert, "bob")
	alert.From = models.NotesFromSanta
	bob := st.participants["bob"]
	bob.AlertFromSanta = alert.ID
	st.participants["bob"] = bob
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "s", signin), record(t, "a", alert)}})
	if len(resp.BatchItemFailures) != 0 || len(sender.sent) != 2 {
		t.Fatalf("failures %v, sent %d", failedIDs(resp), len(sender.sent))
	}
	if !strings.Contains(sender.sent[0].Text, "lgn_x") {
		t.Error("sign-in email is missing its link")
	}
	if !strings.Contains(sender.sent[1].Subject, "Secret Santa") || strings.Contains(sender.sent[1].Text, "Alice") {
		t.Errorf("alert must say it's from the Secret Santa without naming them: %+v", sender.sent[1])
	}
}

func TestThrottleSpacesOutSends(t *testing.T) {
	w, _, _ := setup()
	clock := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	var slept []time.Duration
	w.MinGap = 2 * time.Second
	w.Now = func() time.Time { return clock }
	w.Sleep = func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		clock = clock.Add(d)
		return nil
	}
	w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{
		record(t, "1", job(models.JobDraw, "alice")), record(t, "2", job(models.JobDraw, "bob")), record(t, "3", job(models.JobDraw, "carol")),
	}})
	if len(slept) != 2 || slept[0] != 2*time.Second {
		t.Errorf("slept %v, want two 2s waits", slept)
	}
}

func TestEventUpdatedEmailShowsTheDetailsAsTheyAreNow(t *testing.T) {
	w, st, sender := setup()
	ev := st.events["evt_1"]
	ev.Date, ev.Time, ev.TimeZone, ev.CallURL = "2026-12-19", "19:00", "Europe/London", "https://meet.example.com/new"
	st.events["evt_1"] = ev
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(models.JobEventUpdated, "bob"))}})
	if len(resp.BatchItemFailures) != 0 || len(sender.sent) != 1 {
		t.Fatalf("failures %v, sent %d", failedIDs(resp), len(sender.sent))
	}
	m := sender.sent[0]
	for _, want := range []string{"Sat, Dec 19, 2026 at 7:00 PM (London time)", "https://meet.example.com/new", "$25"} {
		if !strings.Contains(m.Text, want) || !strings.Contains(m.HTML, want) {
			t.Errorf("email is missing %q: %s", want, m.Text)
		}
	}
	if m.To != "bob@example.com" || !strings.Contains(m.Subject, "Office Party") || strings.Contains(m.Text, "Carol") {
		t.Errorf("unexpected email: %+v", m)
	}
}

func TestNoteAlertWaitsForCooldownAndSkipsOnceRead(t *testing.T) {
	w, st, sender := setup()
	q := w.Queue.(*fakeQueue)
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	w.Now = func() time.Time { return now }

	alert := job(models.JobMessageAlert, "bob")
	alert.From = models.NotesFromSanta
	alert.NotBefore = now.Add(25 * time.Minute).Format(time.RFC3339)
	bob := st.participants["bob"]
	bob.AlertFromSanta = alert.ID
	st.participants["bob"] = bob
	handle := func(j models.Job) events.SQSEventResponse {
		resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m", j)}})
		return resp
	}

	if resp := handle(alert); len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Fatalf("early: failures %v, sent %d", failedIDs(resp), len(sender.sent))
	}
	if len(q.jobs) != 1 || q.jobs[0].ID != alert.ID || q.jobs[0].Delay != models.MaxJobDelay {
		t.Fatalf("requeued %+v, want the same job after %s", q.jobs, models.MaxJobDelay)
	}
	now = now.Add(models.MaxJobDelay)
	handle(q.jobs[0])
	if len(q.jobs) != 2 || q.jobs[1].Delay != 10*time.Minute || len(sender.sent) != 0 {
		t.Fatalf("second wait: %+v, sent %d", q.jobs, len(sender.sent))
	}
	now = now.Add(10 * time.Minute)
	handle(q.jobs[1])
	if len(sender.sent) != 1 || st.participants["bob"].AlertedFromSantaAt != now.Format(time.RFC3339) {
		t.Fatalf("sent %d, alertedAt %q", len(sender.sent), st.participants["bob"].AlertedFromSantaAt)
	}

	later := job(models.JobMessageAlert, "bob")
	later.From = models.NotesFromSanta
	bob = st.participants["bob"]
	bob.AlertFromSanta = ""
	st.participants["bob"] = bob
	handle(later)
	if len(sender.sent) != 1 {
		t.Errorf("alert sent after bob read the thread")
	}
}

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func videoJob(typ models.JobType, uploadID string) models.Job {
	j := job(typ, "alice")
	j.UploadID = uploadID
	return j
}

func run(t *testing.T, w *Worker, js ...models.Job) events.SQSEventResponse {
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

	run(t, w, videoJob(models.JobVideoFailed, "vid_2"))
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

func TestVideoFailedEmailAfterTheUnlockDoesNotAskForANewVideo(t *testing.T) {
	w, st, sender := setup()
	ev := st.events["evt_1"]
	ev.VideosUnlockedAt = "2026-12-20T20:00:00Z"
	st.events["evt_1"] = ev
	st.videos["alice"] = models.Video{SantaID: "alice", SanteeID: "bob", UploadID: "vid_2",
		Status: models.VideoFailed, Error: models.MsgUploadNotDone}

	run(t, w, videoJob(models.JobVideoFailed, "vid_2"))
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	for _, body := range []string{m.Text, m.HTML} {
		if strings.Contains(strings.ToLower(body), "try again") || strings.Contains(body, "told anything") || !strings.Contains(body, "unlocked the videos") {
			t.Errorf("email after the unlock:\n%s", body)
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
			if resp := run(t, w, videoJob(models.JobVideoFailed, "vid_2")); len(resp.BatchItemFailures) != 0 {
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
	first := videoJob(models.JobVideoUploadCheck, "vid_2")

	run(t, w, first)
	q := w.Queue.(*fakeQueue).jobs
	if len(q) != 1 || q[0].Type != models.JobVideoUploadCheck || q[0].Delay != models.UploadCheckEvery || q[0].UploadID != "vid_2" {
		t.Fatalf("queued %+v, want one more check in %s", q, models.UploadCheckEvery)
	}
	if q[0].ID == first.ID {
		t.Error("the next check needs its own ID, or it would be skipped as already done")
	}
	if st.videos["alice"].Status != models.VideoUploading || len(sender.sent) != 0 {
		t.Error("an upload that may still be going was failed")
	}

	run(t, w, first)
	if n := len(w.Queue.(*fakeQueue).jobs); n != 1 {
		t.Errorf("a repeated check queued another; %d jobs queued", n)
	}
}

func TestUploadCheckGivesUpAndEmails(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	st.videos["alice"] = uploading(now.Add(-models.UploadGiveUpAfter - time.Minute))

	run(t, w, videoJob(models.JobVideoUploadCheck, "vid_2"))
	if v := st.videos["alice"]; v.Status != models.VideoFailed || v.Error != models.MsgUploadNotDone {
		t.Fatalf("video = %+v, want failed with the not-finished message", v)
	}
	q := w.Queue.(*fakeQueue).jobs
	if len(q) != 1 || q[0].Type != models.JobVideoFailed || q[0].ParticipantID != "alice" || q[0].Delay != 0 {
		t.Fatalf("queued %+v, want one failure email for alice", q)
	}

	run(t, w, q[0])
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "didn't finish") {
		t.Fatalf("sent %+v", sender.sent)
	}
}

func TestUploadCheckStopsOnceTheFileArrived(t *testing.T) {
	for name, v := range map[string]models.Video{
		"ready":    {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoReady},
		"replaced": uploading(now.Add(-3 * time.Hour)),
		"bad file": {SantaID: "alice", SanteeID: "bob", UploadID: "vid_2", Status: models.VideoFailed, Error: "We couldn't read that file as a video."},
	} {
		t.Run(name, func(t *testing.T) {
			w, st, sender := setup()
			w.Now = func() time.Time { return now }
			if name == "replaced" {
				v.UploadID = "vid_3"
			}
			st.videos["alice"] = v
			if resp := run(t, w, videoJob(models.JobVideoUploadCheck, "vid_2")); len(resp.BatchItemFailures) != 0 {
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

func TestUploadCheckCatchesAStuckConversion(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	v := uploading(now.Add(-20 * time.Minute))
	v.Status = models.VideoProcessing
	st.videos["alice"] = v
	run(t, w, videoJob(models.JobVideoUploadCheck, "vid_2"))
	q := w.Queue.(*fakeQueue)
	if len(q.jobs) != 1 || q.jobs[0].Type != models.JobVideoUploadCheck || st.videos["alice"].Status != models.VideoProcessing {
		t.Fatalf("still converting: queued %+v, video %+v; want one more check", q.jobs, st.videos["alice"])
	}

	v.UpdatedAt = now.Add(-models.UploadGiveUpAfter - time.Minute).Format(time.RFC3339)
	st.videos["alice"] = v
	run(t, w, q.jobs[0])
	if v := st.videos["alice"]; v.Status != models.VideoFailed || v.Error != models.MsgConvertGaveUp {
		t.Fatalf("stuck video = %+v, want failed", v)
	}
	if len(q.jobs) != 2 || q.jobs[1].Type != models.JobVideoFailed {
		t.Fatalf("queued %+v, want the failure email", q.jobs)
	}
	run(t, w, q.jobs[1])
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "on our side") {
		t.Errorf("sent %+v", sender.sent)
	}
}

func TestUploadCheckQueuesTheEmailOnARetryAndSendsItOnce(t *testing.T) {
	for _, status := range []string{models.VideoUploading, models.VideoProcessing} {
		t.Run(status, func(t *testing.T) {
			w, st, sender := setup()
			w.Now = func() time.Time { return now }
			v := uploading(now.Add(-models.UploadGiveUpAfter - time.Minute))
			v.Status = status
			st.videos["alice"] = v
			q := w.Queue.(*fakeQueue)
			check := videoJob(models.JobVideoUploadCheck, "vid_2")

			q.err = errors.New("queue down")
			if resp := run(t, w, check); len(resp.BatchItemFailures) != 1 || st.videos["alice"].Status != models.VideoFailed {
				t.Fatalf("with the queue down: %+v, video %+v; want a retry", resp, st.videos["alice"])
			}
			q.err = nil
			run(t, w, check)
			if len(q.jobs) != 1 || q.jobs[0].Type != models.JobVideoFailed {
				t.Fatalf("the retry queued %+v, want the failure email", q.jobs)
			}
			run(t, w, q.jobs[0])
			run(t, w, models.VideoFailedJob("evt_1", "alice", "vid_2"))
			if len(sender.sent) != 1 {
				t.Errorf("sent %d emails, want 1", len(sender.sent))
			}
		})
	}
}

func TestGiveUpDoesNotFailAnUploadThatJustArrived(t *testing.T) {
	w, st, sender := setup()
	w.Now = func() time.Time { return now }
	v := uploading(now.Add(-3 * time.Hour))
	st.videos["alice"] = v
	st.beforeUpdate = func() {
		v := st.videos["alice"]
		v.Status = models.VideoProcessing
		st.videos["alice"] = v
	}
	run(t, w, videoJob(models.JobVideoUploadCheck, "vid_2"))
	if got := st.videos["alice"]; got.Status != models.VideoProcessing {
		t.Errorf("status = %s, want processing", got.Status)
	}
	if q := w.Queue.(*fakeQueue); len(q.jobs) != 0 || len(sender.sent) != 0 {
		t.Errorf("queued %v, sent %d", q.jobs, len(sender.sent))
	}
}

func TestVideosUnlockedEmail(t *testing.T) {
	w, st, sender := setup()
	if resp := run(t, w, job(models.JobVideosUnlocked, "bob")); len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Fatalf("sent %d before the unlock, retried %v", len(sender.sent), resp.BatchItemFailures)
	}

	ev := st.events["evt_1"]
	ev.VideosUnlockedAt = now.Format(time.RFC3339)
	st.events["evt_1"] = ev
	run(t, w, job(models.JobVideosUnlocked, "bob"))
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	if m.To != "bob@example.com" || !strings.Contains(m.Subject, "Office Party") || !strings.Contains(m.Text, "unlocked the videos") {
		t.Errorf("email = %+v", m)
	}
	if strings.Contains(m.Text, "Carol") || strings.Contains(m.Text, "Alice") {
		t.Errorf("email names a pair:\n%s", m.Text)
	}
}

func supercutFailedJob(runID string) models.Job {
	j := models.NewJob(models.JobSupercutFailed)
	j.ID, j.EventID, j.RunID = "supercut-failed-"+runID, "evt_1", runID
	return j
}

func TestSupercutFailedEmailGoesToTheHost(t *testing.T) {
	w, st, sender := setup()
	st.supercut = &models.Supercut{RunID: "cut_1", Status: models.SupercutFailed, Error: "We couldn't join the videos into a supercut.", Failures: 1}
	run(t, w, supercutFailedJob("cut_1"))
	if len(sender.sent) != 1 {
		t.Fatalf("sent %d emails, want 1", len(sender.sent))
	}
	m := sender.sent[0]
	if m.To != "host@example.com" || !strings.Contains(m.Subject, "Office Party") {
		t.Errorf("email = %+v", m)
	}
	for _, want := range []string{"Hi Hana", "couldn't join the videos", "2 more times", "https://flockmas.xyz/events/evt_1/videos"} {
		if !strings.Contains(m.Text, want) {
			t.Errorf("text is missing %q:\n%s", want, m.Text)
		}
	}
	if !strings.Contains(m.HTML, "https://flockmas.xyz/events/evt_1/videos") {
		t.Errorf("html has no link to the videos page:\n%s", m.HTML)
	}
	if len(st.links) != 0 {
		t.Errorf("the host's email saved a guest sign-in link: %v", st.links)
	}

}

func TestSupercutFailedEmailNoTriesLeft(t *testing.T) {
	w, st, sender := setup()
	st.supercut = &models.Supercut{RunID: "cut_3", Status: models.SupercutFailed, Error: "x", Failures: models.MaxSupercutFailures}
	run(t, w, supercutFailedJob("cut_3"))
	if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Text, "can't be tried again") {
		t.Errorf("sent = %+v", sender.sent)
	}
}

func TestSupercutFailedEmailIsSkippedOnceTheHostTriedAgain(t *testing.T) {
	w, st, sender := setup()
	st.supercut = &models.Supercut{RunID: "cut_2", Status: models.SupercutBuilding, Failures: 1}
	if resp := run(t, w, supercutFailedJob("cut_1")); len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Errorf("sent %d, retried %v; want it dropped", len(sender.sent), resp.BatchItemFailures)
	}
}
