package api

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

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
	r := expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"budget": "$40"}), 500)
	if errCode(r) != "EMAILS_NOT_SENT" {
		t.Errorf("code = %s", errCode(r))
	}
	if ev, _ := st.GetEvent(context.Background(), eventID); ev.Budget != "$40" || ev.DetailEmailsPending == "" {
		t.Fatalf("after a failed queue: budget %q, pending %q", ev.Budget, ev.DetailEmailsPending)
	}

	q.fail = nil
	r = expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"budget": "$40"}), 200)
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

func TestInvitesThatWerentQueuedAreUndone(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	ctx := context.Background()
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob")
	invites := "/v1/events/" + eventID + "/invites"
	invite := func(name string, status int) {
		t.Helper()
		expect(t, do(t, s, "POST", invites, hostToken, map[string]any{"participantIds": []string{ids[name]}}), status)
	}
	invite("Alice", 200)
	old := tokenFrom(t, q.take()[0].Link)
	before, err := st.GetParticipant(ctx, eventID, ids["Alice"])
	if err != nil {
		t.Fatal(err)
	}

	q.fail = errors.New("queue down")
	expect(t, do(t, s, "POST", invites, hostToken, nil), 500)
	if p, _ := st.GetParticipant(ctx, eventID, ids["Bob"]); p.InvitedAt != "" {
		t.Error("Bob shows as invited, but his invite was never queued")
	}
	if p, _ := st.GetParticipant(ctx, eventID, ids["Alice"]); p.InvitedAt != before.InvitedAt || p.TokenHash != before.TokenHash {
		t.Errorf("Alice's invite wasn't put back: %+v, want %+v", p, before)
	}
	expect(t, do(t, s, "GET", "/v1/me", old, nil), 200)

	q.fail = nil
	expect(t, do(t, s, "POST", invites, hostToken, nil), 200)
	js := q.take()
	if len(js) != 2 {
		t.Fatalf("retry queued %d invites, want 2", len(js))
	}
	for _, j := range js {
		expect(t, do(t, s, "GET", "/v1/me", tokenFrom(t, j.Link), nil), 200)
	}
	expect(t, do(t, s, "GET", "/v1/me", old, nil), 401)
}

// A send that errors may still have reached SQS, so its new link has to work as well as the old one.
func TestBothLinksWorkAfterAnUndoneInvite(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	ctx := context.Background()
	eventID := newEvent(t, s)
	id := addPeople(t, s, eventID, "Alice")["Alice"]
	expires := time.Now().Add(time.Hour)
	var links []string
	for i := range 2 {
		p, err := st.GetParticipant(ctx, eventID, id)
		if err != nil {
			t.Fatal(err)
		}
		token := fmt.Sprintf("inv_link%d", i)
		if err := st.RotateInvite(ctx, p, token, expires); err != nil {
			t.Fatal(err)
		}
		if err := st.UndoInvite(ctx, p, token, expires); err != nil {
			t.Fatal(err)
		}
		links = append(links, token)
	}
	for _, l := range links {
		expect(t, do(t, s, "GET", "/v1/me", l, nil), 200)
	}
}

// failAfter accepts the first n Enqueue calls, then fails.
type failAfter struct {
	fakeQueue
	n int
}

func (q *failAfter) Enqueue(ctx context.Context, js ...models.Job) error {
	if q.n--; q.n < 0 {
		return errors.New("queue down")
	}
	return q.fakeQueue.Enqueue(ctx, js...)
}

func TestOnlyTheFailedBatchOfInvitesIsUndone(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	eventID := newEvent(t, s)
	names := make([]string, 12)
	for i := range names {
		names[i] = fmt.Sprintf("Guest%d", i)
	}
	addPeople(t, s, eventID, names...)
	q := &failAfter{n: 1}
	s.Queue = q
	r := expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/invites", hostToken, nil), 200)
	if r.body["invited"] != 10.0 || len(r.body["failed"].([]any)) != 2 {
		t.Errorf("invites = %s, want 10 invited and 2 failed", r.raw)
	}
	ps, err := st.ListParticipants(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range ps {
		if p.InvitedAt != "" {
			n++
		}
	}
	if n != 10 {
		t.Errorf("%d people show as invited, want 10", n)
	}
}

func signInFrom(t *testing.T, s *Server, ip, email string) Response {
	t.Helper()
	var req Request
	req.RequestContext.HTTP.Method, req.RequestContext.HTTP.SourceIP = "POST", ip
	req.RawPath, req.Body = "/v1/auth/email/start", fmt.Sprintf(`{"email":%q}`, email)
	resp, err := s.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestSignInEmailsAreLimited(t *testing.T) {
	setup := func(t *testing.T) (*Server, *fakeQueue, *time.Time) {
		st := testStore(t)
		s, q := newServer(st)
		clock := time.Now().Truncate(time.Hour)
		s.Now, st.Now = func() time.Time { return clock }, func() time.Time { return clock }
		return s, q, &clock
	}
	t.Run("per caller", func(t *testing.T) {
		s, q, clock := setup(t)
		for i := range signInsPerIP {
			// Different addresses in one IPv6 /64 are the same caller.
			if r := signInFrom(t, s, fmt.Sprintf("2001:db8::%d", i+1), fmt.Sprintf("a%d@example.com", i)); r.StatusCode != 202 {
				t.Fatalf("request %d: %d %s", i, r.StatusCode, r.Body)
			}
		}
		if r := signInFrom(t, s, "2001:db8::99", "more@example.com"); r.StatusCode != 429 {
			t.Errorf("over the limit: %d, want 429", r.StatusCode)
		}
		if r := signInFrom(t, s, "203.0.113.7", "friend@example.com"); r.StatusCode != 202 {
			t.Errorf("another caller: %d, want 202", r.StatusCode)
		}
		if n := len(q.take()); n != signInsPerIP+1 {
			t.Errorf("queued %d emails, want %d", n, signInsPerIP+1)
		}
		*clock = clock.Add(signInsPerIPWindow)
		if r := signInFrom(t, s, "2001:db8::99", "more@example.com"); r.StatusCode != 202 {
			t.Errorf("after the window: %d, want 202", r.StatusCode)
		}
	})
	t.Run("in total", func(t *testing.T) {
		s, q, clock := setup(t)
		for i := range signInsPerMinute {
			if r := signInFrom(t, s, fmt.Sprintf("203.0.113.%d", i), fmt.Sprintf("a%d@example.com", i)); r.StatusCode != 202 {
				t.Fatalf("request %d: %d %s", i, r.StatusCode, r.Body)
			}
		}
		if r := signInFrom(t, s, "198.51.100.1", "more@example.com"); r.StatusCode != 429 {
			t.Errorf("over the total: %d, want 429", r.StatusCode)
		}
		if n := len(q.take()); n != signInsPerMinute {
			t.Errorf("queued %d emails, want %d", n, signInsPerMinute)
		}
		*clock = clock.Add(time.Minute)
		if r := signInFrom(t, s, "198.51.100.1", "more@example.com"); r.StatusCode != 202 {
			t.Errorf("a minute later: %d, want 202", r.StatusCode)
		}
	})
}
