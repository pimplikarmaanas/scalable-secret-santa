package api

import (
	"context"
	"errors"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func countType(js []models.Job, t models.JobType) int {
	n := 0
	for _, j := range js {
		if j.Type == t {
			n++
		}
	}
	return n
}

func TestDrawEmailsAreQueuedAgainIfTheyFailed(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	inviteAll(t, s, q, eventID)

	q.fail = errors.New("queue down")
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 500)
	requireOneCircle(t, st, eventID, 3)
	r := expect(t, do(t, s, "GET", "/v1/events/"+eventID, hostToken, nil), 200)
	if field(t, r, "event", "status") != models.StatusAssigned || r.body["event"].(map[string]any)["drawEmailsPending"] != true {
		t.Fatalf("after a failed queue = %s", r.raw)
	}
	pairsBefore := requireOneCircle(t, st, eventID, 3)

	q.fail = nil
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	if js := q.take(); countType(js, models.JobDraw) != 3 {
		t.Errorf("retry queued %d draw emails, want 3", countType(js, models.JobDraw))
	}
	for id, p := range requireOneCircle(t, st, eventID, 3) {
		if p.SanteeID != pairsBefore[id].SanteeID {
			t.Errorf("the retry changed %s's santee", id)
		}
	}

	r = expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 409)
	if errCode(r) != "EVENT_LOCKED" {
		t.Errorf("third draw = %s", r.raw)
	}
	if len(q.take()) != 0 {
		t.Error("a refused draw queued emails")
	}
}

func TestDetailEmailsAreQueuedAgainIfTheyFailed(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	inviteAll(t, s, q, eventID)
	path := "/v1/events/" + eventID

	q.fail = errors.New("queue down")
	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"budget": "$40"}), 500)
	if ev, _ := st.GetEvent(context.Background(), eventID); ev.Budget != "$40" || ev.DetailEmailsPending == "" {
		t.Fatalf("after a failed queue: budget %q, pending %q", ev.Budget, ev.DetailEmailsPending)
	}

	q.fail = nil
	r := expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"budget": "$40"}), 200)
	if n := countType(q.take(), models.JobEventUpdated); n != 3 || r.body["emailsQueued"] != float64(3) {
		t.Errorf("retry queued %d detail emails (%s), want 3", n, r.raw)
	}

	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"budget": "$40"}), 200)
	if n := countType(q.take(), models.JobEventUpdated); n != 0 {
		t.Errorf("an unchanged save queued %d emails", n)
	}
	if ev, _ := st.GetEvent(context.Background(), eventID); ev.DetailEmailsPending != "" {
		t.Errorf("still pending after queuing: %q", ev.DetailEmailsPending)
	}
}

func TestANoteIsSavedEvenIfItsAlertFails(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	var santa string
	for id := range people {
		santa = id
		break
	}
	santee := people[santa].SanteeID

	q.fail = errors.New("queue down")
	expect(t, do(t, s, "POST", "/v1/me/messages", tokens[santa], map[string]any{"with": "santee", "body": "hi"}), 201)
	r := expect(t, do(t, s, "GET", "/v1/me/messages?with=santa", tokens[santee], nil), 200)
	if msgs := r.body["messages"].([]any); len(msgs) != 1 {
		t.Fatalf("santee sees %d notes, want 1", len(msgs))
	}

	q.fail = nil
	expect(t, do(t, s, "POST", "/v1/me/messages", tokens[santa], map[string]any{"with": "santee", "body": "again"}), 201)
	if n := countType(q.take(), models.JobMessageAlert); n != 1 {
		t.Errorf("next note queued %d alerts, want 1", n)
	}
}

func TestOneFailedInviteDoesntStopTheRest(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	ev, err := st.GetEvent(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := st.ListParticipants(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	gone := models.Participant{EventID: eventID, ID: "p_gone", Name: "Gone"}
	list := []models.Participant{ps[0], gone, ps[1], ps[2]}

	invited, failed, err := s.invite(context.Background(), ev, list)
	if err != nil {
		t.Fatal(err)
	}
	if invited != 3 || len(failed) != 1 || failed[0] != "p_gone" {
		t.Errorf("invited %d, failed %v; want 3 and [p_gone]", invited, failed)
	}
	if n := countType(q.take(), models.JobInvite); n != 3 {
		t.Errorf("queued %d invites, want 3", n)
	}

	if _, _, err := s.invite(context.Background(), ev, []models.Participant{gone}); err == nil {
		t.Error("inviting only a missing participant succeeded")
	}
}
