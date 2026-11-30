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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/email"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

type fakeStore struct {
	events       map[string]models.Event
	participants map[string]models.Participant
	done         map[string]bool
	videos       map[string]models.Video // by santa ID
	getErr       error
	beforeUpdate func() // runs inside UpdateVideo, before its check
}

func (f *fakeStore) GetVideo(_ context.Context, _, santaID, santeeID string) (models.Video, error) {
	v, ok := f.videos[santaID]
	if !ok || v.SanteeID != santeeID {
		return models.Video{}, store.ErrNotFound
	}
	return v, nil
}

// UpdateVideo only does what the worker needs: change status and error, if the upload still matches.
func (f *fakeStore) UpdateVideo(_ context.Context, _, santaID, santeeID, uploadID string, u store.VideoUpdate) error {
	if f.beforeUpdate != nil {
		f.beforeUpdate()
	}
	v, ok := f.videos[santaID]
	if !ok || v.SanteeID != santeeID || v.UploadID != uploadID || (u.OnlyIfStatus != "" && v.Status != u.OnlyIfStatus) {
		return store.ErrStaleVideo
	}
	v.Status, v.Error = u.Status, u.Error
	f.videos[santaID] = v
	return nil
}

type fakeQueue struct{ jobs []jobs.Job }

func (q *fakeQueue) Enqueue(_ context.Context, js ...jobs.Job) error {
	q.jobs = append(q.jobs, js...)
	return nil
}

func (f *fakeStore) GetEvent(_ context.Context, id string) (models.Event, error) {
	if f.getErr != nil {
		return models.Event{}, f.getErr
	}
	ev, ok := f.events[id]
	if !ok {
		return ev, store.ErrNotFound
	}
	return ev, nil
}

func (f *fakeStore) GetParticipant(_ context.Context, _, id string) (models.Participant, error) {
	p, ok := f.participants[id]
	if !ok {
		return p, store.ErrNotFound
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
	sent    []email.Message
	failFor map[string]bool
}

func (f *fakeSender) Send(_ context.Context, m email.Message) error {
	if f.failFor[m.To] {
		return errors.New("ses: throttled")
	}
	f.sent = append(f.sent, m)
	return nil
}

func setup() (*Worker, *fakeStore, *fakeSender) {
	st := &fakeStore{
		events: map[string]models.Event{"evt_1": {ID: "evt_1", Name: "Office Party", Budget: "$25"}},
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

func record(t *testing.T, id string, j jobs.Job) events.SQSMessage {
	t.Helper()
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	return events.SQSMessage{MessageId: id, Body: string(b)}
}

func job(typ jobs.Type, participant string) jobs.Job {
	j := jobs.New(typ)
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
		record(t, "m1", job(jobs.Draw, "alice")),
		record(t, "m2", job(jobs.Draw, "bob")),
		record(t, "m3", job(jobs.Draw, "carol")),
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

func TestDrawEmailNamesTheCurrentSantee(t *testing.T) {
	w, _, sender := setup()
	if _, err := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(jobs.Draw, "alice"))}}); err != nil {
		t.Fatal(err)
	}
	m := sender.sent[0]
	if m.To != "alice@example.com" || !strings.Contains(m.Text, "Bob") || !strings.Contains(m.Subject, "Office Party") {
		t.Errorf("unexpected email: %+v", m)
	}
}

func TestRepeatedDeliveryIsSentOnce(t *testing.T) {
	w, _, sender := setup()
	rec := record(t, "m1", job(jobs.Draw, "alice"))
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
		record(t, "gone", job(jobs.Draw, "removed-person")),
	}})
	if len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Errorf("failures %v, sent %d; want none", failedIDs(resp), len(sender.sent))
	}
}

func TestDatabaseErrorsAreRetried(t *testing.T) {
	w, st, _ := setup()
	st.getErr = errors.New("dynamodb: throttled")
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(jobs.Draw, "alice"))}})
	if got := failedIDs(resp); len(got) != 1 {
		t.Errorf("failures = %v, want [m1]", got)
	}
}

func TestSignInAndAlertEmails(t *testing.T) {
	w, st, sender := setup()
	signin := jobs.New(jobs.SignIn)
	signin.Email, signin.Link = "host@example.com", "https://flockmas.xyz/signin?token=lgn_x"
	alert := job(jobs.MessageAlert, "bob")
	alert.From = jobs.FromSanta
	bob := st.participants["bob"]
	bob.AlertFromSanta = alert.ID // the API claimed it when the note was sent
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
		record(t, "1", job(jobs.Draw, "alice")), record(t, "2", job(jobs.Draw, "bob")), record(t, "3", job(jobs.Draw, "carol")),
	}})
	if len(slept) != 2 || slept[0] != 2*time.Second {
		t.Errorf("slept %v, want two 2s waits", slept)
	}
}

func TestEventUpdatedEmailShowsTheDetailsAsTheyAreNow(t *testing.T) {
	w, st, sender := setup()
	ev := st.events["evt_1"]
	ev.Date, ev.Time, ev.TimeZone, ev.CallURL = "2026-12-19", "19:00", "Europe/London", "https://meet.example.com/new"
	st.events["evt_1"] = ev // changed again after the job was queued
	resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m1", job(jobs.EventUpdated, "bob"))}})
	if len(resp.BatchItemFailures) != 0 || len(sender.sent) != 1 {
		t.Fatalf("failures %v, sent %d", failedIDs(resp), len(sender.sent))
	}
	m := sender.sent[0]
	for _, want := range []string{"2026-12-19 at 19:00 (Europe/London)", "https://meet.example.com/new", "$25"} {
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

	alert := job(jobs.MessageAlert, "bob")
	alert.From = jobs.FromSanta
	alert.NotBefore = now.Add(25 * time.Minute).Format(time.RFC3339)
	bob := st.participants["bob"]
	bob.AlertFromSanta = alert.ID
	st.participants["bob"] = bob
	handle := func(j jobs.Job) events.SQSEventResponse {
		resp, _ := w.Handle(context.Background(), events.SQSEvent{Records: []events.SQSMessage{record(t, "m", j)}})
		return resp
	}

	// Too early: queued again with the same ID, for as long as SQS allows.
	if resp := handle(alert); len(resp.BatchItemFailures) != 0 || len(sender.sent) != 0 {
		t.Fatalf("early: failures %v, sent %d", failedIDs(resp), len(sender.sent))
	}
	if len(q.jobs) != 1 || q.jobs[0].ID != alert.ID || q.jobs[0].Delay != jobs.MaxDelay {
		t.Fatalf("requeued %+v, want the same job after %s", q.jobs, jobs.MaxDelay)
	}
	// Still early: the rest of the wait.
	now = now.Add(jobs.MaxDelay)
	handle(q.jobs[0])
	if len(q.jobs) != 2 || q.jobs[1].Delay != 10*time.Minute || len(sender.sent) != 0 {
		t.Fatalf("second wait: %+v, sent %d", q.jobs, len(sender.sent))
	}
	// Cooldown over and still unread: sent, and the time is recorded.
	now = now.Add(10 * time.Minute)
	handle(q.jobs[1])
	if len(sender.sent) != 1 || st.participants["bob"].AlertedFromSantaAt != now.Format(time.RFC3339) {
		t.Fatalf("sent %d, alertedAt %q", len(sender.sent), st.participants["bob"].AlertedFromSantaAt)
	}

	// Bob opened the thread (the alert was cleared) before a later one was due: nothing is sent.
	later := job(jobs.MessageAlert, "bob")
	later.From = jobs.FromSanta
	bob = st.participants["bob"]
	bob.AlertFromSanta = ""
	st.participants["bob"] = bob
	handle(later)
	if len(sender.sent) != 1 {
		t.Errorf("alert sent after bob read the thread")
	}
}
