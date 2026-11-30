package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

// --- test helpers ---

type fakeQueue struct {
	mu   sync.Mutex
	jobs []jobs.Job
	fail error
}

func (q *fakeQueue) Enqueue(_ context.Context, js ...jobs.Job) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.fail != nil {
		return q.fail
	}
	q.jobs = append(q.jobs, js...)
	return nil
}

// take returns and clears the queued jobs.
func (q *fakeQueue) take() []jobs.Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	js := q.jobs
	q.jobs = nil
	return js
}

type fakeGoogle map[string]models.Host

func (f fakeGoogle) Verify(_ context.Context, tok string) (models.Host, error) {
	if h, ok := f[tok]; ok {
		return h, nil
	}
	return models.Host{}, errors.New("bad token")
}

func googleHost(email string) models.Host {
	return models.Host{ID: auth.HostID(email), Email: email, Provider: models.ProviderGoogle}
}

var google = fakeGoogle{
	"google.host.token":  googleHost("host@example.com"),
	"google.other.token": googleHost("other@example.com"),
	"google.named.token": {ID: auth.HostID("named@example.com"), Email: "named@example.com", Name: "Google Name", Provider: models.ProviderGoogle},
}

func newServer(st *store.Store) (*Server, *fakeQueue) {
	q := &fakeQueue{}
	return &Server{
		Store: st, Queue: q, Google: google, SiteURL: "https://flockmas.xyz",
		Now: time.Now, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, q
}

type result struct {
	status int
	body   map[string]any
	raw    string
}

func do(t *testing.T, s *Server, method, target, token string, body any) result {
	t.Helper()
	u, err := url.Parse(target)
	if err != nil {
		t.Fatal(err)
	}
	var req Request
	req.RequestContext.HTTP.Method = method
	req.RawPath = u.Path
	req.Headers = map[string]string{}
	if token != "" {
		req.Headers["authorization"] = "Bearer " + token
	}
	if q := u.Query(); len(q) > 0 {
		req.QueryStringParameters = map[string]string{}
		for k := range q {
			req.QueryStringParameters[k] = q.Get(k)
		}
	}
	if body != nil {
		b, _ := json.Marshal(body)
		req.Body = string(b)
	}
	resp, err := s.Handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	r := result{status: resp.StatusCode, raw: resp.Body}
	if resp.Body != "" {
		if err := json.Unmarshal([]byte(resp.Body), &r.body); err != nil {
			t.Fatalf("%s %s: body is not JSON: %s", method, target, resp.Body)
		}
	}
	return r
}

func expect(t *testing.T, r result, status int) result {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; body %s", r.status, status, r.raw)
	}
	return r
}

func errCode(r result) string {
	e, _ := r.body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}

func field(t *testing.T, r result, path ...string) string {
	t.Helper()
	var v any = r.body
	for _, p := range path {
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("no %v in %s", path, r.raw)
		}
		v = m[p]
	}
	s, ok := v.(string)
	if !ok {
		t.Fatalf("%v is not a string in %s", path, r.raw)
	}
	return s
}

func tokenFrom(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	return u.Query().Get("token")
}

// testStore makes a fresh table in DynamoDB Local. Set DYNAMODB_ENDPOINT
// (scripts/test-dynamodb.sh does) to run these tests; they skip otherwise.
func testStore(t *testing.T) *store.Store {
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
	if err := store.CreateTable(context.Background(), db, table); err != nil {
		t.Fatalf("create table in DynamoDB Local: %v", err)
	}
	t.Cleanup(func() { db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)}) })
	return store.New(db, table)
}

const hostToken = "google.host.token"

func newEvent(t *testing.T, s *Server) string {
	t.Helper()
	r := expect(t, do(t, s, "POST", "/v1/events", hostToken, map[string]any{"name": "Office Party", "date": "2099-12-18", "budget": "$25"}), 201)
	return field(t, r, "event", "eventId")
}

func addPeople(t *testing.T, s *Server, eventID string, names ...string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, n := range names {
		r := expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/participants", hostToken,
			map[string]string{"name": n, "email": strings.ToLower(n) + "@example.com"}), 201)
		ids[n] = field(t, r, "participant", "participantId")
	}
	return ids
}

// inviteAll sends invites and returns each participant's invite token.
func inviteAll(t *testing.T, s *Server, q *fakeQueue, eventID string) map[string]string {
	t.Helper()
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/invites", hostToken, nil), 200)
	tokens := map[string]string{}
	for _, j := range q.take() {
		if j.Type == jobs.Invite {
			tokens[j.ParticipantID] = tokenFrom(t, j.Link)
		}
	}
	return tokens
}

func requireOneCircle(t *testing.T, st *store.Store, eventID string, want int) map[string]models.Participant {
	t.Helper()
	ps, err := st.ListParticipants(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != want {
		t.Fatalf("%d participants, want %d", len(ps), want)
	}
	byID := map[string]models.Participant{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	at, seen := ps[0].ID, map[string]bool{}
	for range ps {
		p := byID[at]
		if seen[at] || p.SanteeID == "" || p.SanteeID == p.ID || byID[p.SanteeID].SantaID != p.ID {
			t.Fatalf("pairs are not one circle at %s: %+v", at, byID)
		}
		seen[at], at = true, p.SanteeID
	}
	if at != ps[0].ID {
		t.Fatal("circle does not close")
	}
	return byID
}

func jobsOf(js []jobs.Job, typ jobs.Type) []jobs.Job {
	var out []jobs.Job
	for _, j := range js {
		if j.Type == typ {
			out = append(out, j)
		}
	}
	return out
}

// --- routing and sign-in checks (no database needed) ---

func TestHealth(t *testing.T) {
	s, _ := newServer(nil)
	r := expect(t, do(t, s, "GET", "/v1/health", "", nil), 200)
	if r.body["status"] != "ok" {
		t.Errorf("body = %s", r.raw)
	}
}

func TestUnknownRouteIs404(t *testing.T) {
	s, _ := newServer(nil)
	for _, tc := range []struct{ method, path string }{
		{"GET", "/v1/nope"}, {"POST", "/v1/health"}, {"GET", "/v1/eventsX"}, {"GET", "/v1/events/e1/nope"},
	} {
		if r := expect(t, do(t, s, tc.method, tc.path, "", nil), 404); errCode(r) != "NOT_FOUND" {
			t.Errorf("%s %s: code %q", tc.method, tc.path, errCode(r))
		}
	}
}

func TestHostRoutesNeedSignIn(t *testing.T) {
	s, _ := newServer(nil)
	for _, token := range []string{"", "bad.google.token", "inv_participant-token", "nonsense"} {
		for _, path := range []string{"/v1/events", "/v1/events/evt_1", "/v1/auth/me"} {
			if r := do(t, s, "GET", path, token, nil); r.status != 401 {
				t.Errorf("GET %s with %q: status %d, want 401", path, token, r.status)
			}
		}
	}
}

func TestParticipantRoutesNeedAnInviteToken(t *testing.T) {
	s, _ := newServer(nil)
	for _, token := range []string{"", hostToken, "ses_host-session"} {
		if r := do(t, s, "GET", "/v1/me", token, nil); r.status != 401 {
			t.Errorf("GET /v1/me with %q: status %d, want 401", token, r.status)
		}
	}
}

func TestMatch(t *testing.T) {
	p, ok := match("/v1/events/{eventId}/participants/{participantId}", "/v1/events/e1/participants/p2")
	if !ok || p["eventId"] != "e1" || p["participantId"] != "p2" {
		t.Errorf("got %v, %v", p, ok)
	}
	for _, path := range []string{"/v1/events//participants/p2", "/v1/events/e1/participants", "/v1/events/e1/participants/p2/x"} {
		if _, ok := match("/v1/events/{eventId}/participants/{participantId}", path); ok {
			t.Errorf("%s matched", path)
		}
	}
}

// --- full flows against DynamoDB Local ---

func TestEmailSignIn(t *testing.T) {
	s, q := newServer(testStore(t))

	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "not an email"}), 400)
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": " New.Host@Example.com "}), 202)
	sent := q.take()
	if len(sent) != 1 || sent[0].Type != jobs.SignIn || sent[0].Email != "new.host@example.com" {
		t.Fatalf("jobs = %+v", sent)
	}
	link := sent[0].Link

	// A second request within a minute gets the same answer but no second email.
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "new.host@example.com"}), 202)
	if js := q.take(); len(js) != 0 {
		t.Errorf("second sign-in email was queued: %+v", js)
	}

	r := expect(t, do(t, s, "POST", "/v1/auth/email/verify", "", map[string]string{"token": tokenFrom(t, link)}), 200)
	session := field(t, r, "sessionToken")
	if !strings.HasPrefix(session, auth.SessionPrefix) {
		t.Fatalf("session token %q", session)
	}
	// Each link works once.
	expect(t, do(t, s, "POST", "/v1/auth/email/verify", "", map[string]string{"token": tokenFrom(t, link)}), 401)

	me := expect(t, do(t, s, "GET", "/v1/auth/me", session, nil), 200)
	if field(t, me, "host", "hostId") != auth.HostID("new.host@example.com") || field(t, me, "host", "provider") != "email" {
		t.Errorf("host = %s", me.raw)
	}

	expect(t, do(t, s, "POST", "/v1/auth/signout", session, nil), 204)
	expect(t, do(t, s, "GET", "/v1/auth/me", session, nil), 401)
}

func TestGoogleAndEmailSignInShareEvents(t *testing.T) {
	s, q := newServer(testStore(t))
	eventID := newEvent(t, s)

	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "host@example.com"}), 202)
	link := q.take()[0].Link
	session := field(t, expect(t, do(t, s, "POST", "/v1/auth/email/verify", "", map[string]string{"token": tokenFrom(t, link)}), 200), "sessionToken")

	expect(t, do(t, s, "GET", "/v1/events/"+eventID, session, nil), 200)
}

func TestHostsOnlySeeTheirOwnEvents(t *testing.T) {
	s, _ := newServer(testStore(t))
	eventID := newEvent(t, s)
	other := "google.other.token"

	if r := expect(t, do(t, s, "GET", "/v1/events", other, nil), 200); len(r.body["events"].([]any)) != 0 {
		t.Errorf("other host sees events: %s", r.raw)
	}
	expect(t, do(t, s, "GET", "/v1/events/"+eventID, other, nil), 404)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/participants", other, map[string]string{"name": "X", "email": "x@example.com"}), 404)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", other, nil), 404)
}

func TestCreateEventValidates(t *testing.T) {
	s, _ := newServer(testStore(t))
	for _, body := range []map[string]any{
		{"name": ""},
		{"name": "Party", "date": "18/12/2026"},
		{"name": strings.Repeat("x", 101)},
	} {
		if r := do(t, s, "POST", "/v1/events", hostToken, body); r.status != 400 {
			t.Errorf("%v: status %d, want 400", body, r.status)
		}
	}
}

func TestDrawInvitesAndMessages(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob")

	r := do(t, s, "POST", "/v1/events/"+eventID+"/participants", hostToken, map[string]string{"name": "Alice Again", "email": "ALICE@example.com"})
	if r.status != 409 || errCode(r) != "DUPLICATE_EMAIL" {
		t.Fatalf("duplicate email: %d %s", r.status, r.raw)
	}
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 400) // only 2 people

	for k, v := range addPeople(t, s, eventID, "Carol", "Dave") {
		ids[k] = v
	}
	tokens := inviteAll(t, s, q, eventID)
	if len(tokens) != 4 {
		t.Fatalf("invited %d, want 4", len(tokens))
	}

	// Names aren't drawn yet.
	alice := tokens[ids["Alice"]]
	if r := do(t, s, "GET", "/v1/me/santee", alice, nil); r.status != 409 || errCode(r) != "NOT_ASSIGNED" {
		t.Fatalf("santee before draw: %d %s", r.status, r.raw)
	}

	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	if draws := jobsOf(q.take(), jobs.Draw); len(draws) != 4 {
		t.Fatalf("%d draw emails, want 4", len(draws))
	}
	pairs := requireOneCircle(t, st, eventID, 4)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 409)

	// The host never sees pairs.
	if r := expect(t, do(t, s, "GET", "/v1/events/"+eventID, hostToken, nil), 200); strings.Contains(r.raw, "santee") || strings.Contains(r.raw, "tokenHash") {
		t.Errorf("event details leak pairs or token hashes: %s", r.raw)
	}

	me := expect(t, do(t, s, "GET", "/v1/me", alice, nil), 200)
	if field(t, me, "me", "name") != "Alice" || me.body["me"].(map[string]any)["joined"] != true {
		t.Errorf("me = %s", me.raw)
	}
	santeeID := pairs[ids["Alice"]].SanteeID
	if got := field(t, expect(t, do(t, s, "GET", "/v1/me/santee", alice, nil), 200), "santee", "name"); got != pairs[santeeID].Name {
		t.Errorf("santee = %q, want %q", got, pairs[santeeID].Name)
	}

	// Alice writes to her santee; the santee is alerted and sees it as from "them".
	expect(t, do(t, s, "POST", "/v1/me/messages", alice, map[string]string{"with": "santee", "body": "Any allergies?"}), 201)
	alerts := jobsOf(q.take(), jobs.MessageAlert)
	if len(alerts) != 1 || alerts[0].ParticipantID != santeeID || alerts[0].From != jobs.FromSanta {
		t.Fatalf("alerts = %+v", alerts)
	}
	santee := tokens[santeeID]
	r = expect(t, do(t, s, "GET", "/v1/me/messages?with=santa", santee, nil), 200)
	msgs := r.body["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["from"] != "them" || strings.Contains(r.raw, ids["Alice"]) {
		t.Fatalf("santee's view: %s", r.raw)
	}
	expect(t, do(t, s, "POST", "/v1/me/messages", santee, map[string]string{"with": "santa", "body": "Nope!"}), 201)
	if alerts := jobsOf(q.take(), jobs.MessageAlert); len(alerts) != 1 || alerts[0].ParticipantID != ids["Alice"] || alerts[0].From != jobs.FromSantee {
		t.Fatalf("reply alerts = %+v", alerts)
	}
	r = expect(t, do(t, s, "GET", "/v1/me/messages?with=santee", alice, nil), 200)
	if msgs := r.body["messages"].([]any); len(msgs) != 2 || msgs[0].(map[string]any)["from"] != "me" || msgs[1].(map[string]any)["from"] != "them" {
		t.Errorf("alice's thread: %s", r.raw)
	}
	expect(t, do(t, s, "GET", "/v1/me/messages?with=host", alice, nil), 400)

	// One email per batch of unread notes: the santee read the thread above,
	// so the next note emails them, and the ones after don't until they look again.
	ctx := context.Background()
	sendToSantee := func(body string) []jobs.Job {
		expect(t, do(t, s, "POST", "/v1/me/messages", alice, map[string]string{"with": "santee", "body": body}), 201)
		return jobsOf(q.take(), jobs.MessageAlert)
	}
	first := sendToSantee("Size?")
	if len(first) != 1 || first[0].Delay != 0 || first[0].NotBefore != "" {
		t.Fatalf("first unread note: alerts %+v, want 1 sent straight away", first)
	}
	if n := len(sendToSantee("Colour?")); n != 0 {
		t.Errorf("second unread note: %d alerts, want 0", n)
	}
	// The santee sees the unread dot for notes from their santa only, and Alice
	// none: the santee's reply was read when she opened that thread above.
	unreadOf := func(r result) map[string]any { return r.body["unread"].(map[string]any) }
	if u := unreadOf(expect(t, do(t, s, "GET", "/v1/me/unread", santee, nil), 200)); u["santa"] != true || u["santee"] != false {
		t.Errorf("santee's unread = %v, want santa only", u)
	}
	if u := unreadOf(expect(t, do(t, s, "GET", "/v1/me/unread", alice, nil), 200)); u["santa"] != false || u["santee"] != false {
		t.Errorf("alice's unread = %v, want none", u)
	}
	// Reading the other thread doesn't count as reading this one.
	if u := unreadOf(expect(t, do(t, s, "GET", "/v1/me/messages?with=santee", santee, nil), 200)); u["santa"] != true {
		t.Errorf("after reading the other thread, unread = %v, want santa still", u)
	}
	if n := len(sendToSantee("Shoes?")); n != 0 {
		t.Errorf("after reading the other thread: %d alerts, want 0", n)
	}

	// The worker sends it (recording the time), the santee reads the thread,
	// and Alice writes again within the cooldown: the alert waits for it to end.
	sentAt := time.Now().Add(-10 * time.Minute)
	if ok, err := st.MarkNoteAlertSent(ctx, eventID, santeeID, jobs.FromSanta, first[0].ID, sentAt); err != nil || !ok {
		t.Fatalf("mark sent: %v %v", ok, err)
	}
	if u := unreadOf(expect(t, do(t, s, "GET", "/v1/me/messages?with=santa", santee, nil), 200)); u["santa"] != false {
		t.Errorf("opening the thread should clear its dot in the same response: %v", u)
	}
	held := sendToSantee("Thanks!")
	if len(held) != 1 || held[0].NotBefore != sentAt.Add(NoteAlertCooldown).UTC().Format(time.RFC3339) || held[0].Delay != jobs.MaxDelay {
		t.Fatalf("note within the cooldown: alerts %+v, want one held until the cooldown ends", held)
	}
	// The santee reads it before then: the held alert is no longer theirs to send.
	expect(t, do(t, s, "GET", "/v1/me/messages?with=santa", santee, nil), 200)
	if ok, _ := st.MarkNoteAlertSent(ctx, eventID, santeeID, jobs.FromSanta, held[0].ID, time.Now()); ok {
		t.Error("held alert still pending after the santee read the thread")
	}

	// Re-inviting replaces the link: the old one stops working.
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/invites", hostToken, map[string]any{"participantIds": []string{ids["Alice"]}}), 200)
	newAlice := tokenFrom(t, q.take()[0].Link)
	expect(t, do(t, s, "GET", "/v1/me", alice, nil), 401)
	expect(t, do(t, s, "GET", "/v1/me", newAlice, nil), 200)
}

func TestThePeopleAreFixedOnceNamesAreDrawn(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol", "Dave")
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	before := requireOneCircle(t, st, eventID, 4)
	q.take()

	// Nobody can join or leave, and nothing is emailed.
	r := expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/participants", hostToken, map[string]string{"name": "Erin", "email": "erin@example.com"}), 409)
	if errCode(r) != "EVENT_LOCKED" {
		t.Errorf("add after the draw = %s", r.raw)
	}
	r = expect(t, do(t, s, "DELETE", "/v1/events/"+eventID+"/participants/"+ids["Bob"], hostToken, nil), 409)
	if errCode(r) != "EVENT_LOCKED" {
		t.Errorf("remove after the draw = %s", r.raw)
	}
	if js := q.take(); len(js) != 0 {
		t.Errorf("queued %+v", js)
	}
	// The pairs are exactly as drawn.
	after := requireOneCircle(t, st, eventID, 4)
	for id, p := range before {
		if after[id].SanteeID != p.SanteeID || after[id].SantaID != p.SantaID {
			t.Errorf("%s changed: %+v → %+v", id, p, after[id])
		}
	}
}

func TestRemoveBeforeTheDraw(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob")
	tokens := inviteAll(t, s, q, eventID)

	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID+"/participants/"+ids["Bob"], hostToken, nil), 200)
	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID+"/participants/"+ids["Bob"], hostToken, nil), 404)
	expect(t, do(t, s, "GET", "/v1/me", tokens[ids["Bob"]], nil), 401)
	// Bob's email is free again.
	addPeople(t, s, eventID, "Bob")
	if ev, _ := st.GetEvent(context.Background(), eventID); ev.ParticipantCount != 2 {
		t.Errorf("participantCount = %d, want 2", ev.ParticipantCount)
	}
	if js := q.take(); len(js) != 0 {
		t.Errorf("emails queued for draft changes: %+v", js)
	}
}

// --- regressions from code review ---

func TestDrawFailsIfSomeoneJoinedAfterItReadTheList(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	stale, err := st.GetEvent(context.Background(), eventID)
	if err != nil {
		t.Fatal(err)
	}
	addPeople(t, s, eventID, "Dave") // lands between the draw's read and its write
	err = st.CommitDraw(context.Background(), store.DrawCommit{Event: stale, AssignedAt: "now"})
	if !errors.Is(err, store.ErrConflict) {
		t.Fatalf("CommitDraw with a stale event: %v, want ErrConflict", err)
	}
}

func TestFailedSignInEmailCanBeRequestedAgainRightAway(t *testing.T) {
	s, q := newServer(testStore(t))
	q.fail = errors.New("sqs: throttled")
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "host@example.com"}), 500)
	q.fail = nil
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "host@example.com"}), 202)
	if js := q.take(); len(js) != 1 {
		t.Fatalf("retry queued %d emails, want 1", len(js))
	}
}

func TestEmailSignInKeepsTheGoogleName(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	ctx := context.Background()
	if err := st.PutHost(ctx, models.Host{ID: auth.HostID("host@example.com"), Email: "host@example.com", Name: "Host Person", Provider: models.ProviderGoogle}); err != nil {
		t.Fatal(err)
	}
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "host@example.com"}), 202)
	expect(t, do(t, s, "POST", "/v1/auth/email/verify", "", map[string]string{"token": tokenFrom(t, q.take()[0].Link)}), 200)
	h, err := st.GetHost(ctx, auth.HostID("host@example.com"))
	if err != nil || h.Name != "Host Person" || h.Provider != models.ProviderEmail {
		t.Errorf("host = %+v, %v", h, err)
	}
}

func TestHostChoosesTheNameGuestsSee(t *testing.T) {
	s, q := newServer(testStore(t))

	// An email sign-in has no name, so the page asks for one.
	expect(t, do(t, s, "POST", "/v1/auth/email/start", "", map[string]string{"email": "priya@example.com"}), 202)
	r := expect(t, do(t, s, "POST", "/v1/auth/email/verify", "", map[string]string{"token": tokenFrom(t, q.take()[0].Link)}), 200)
	session := field(t, r, "sessionToken")
	if _, ok := r.body["host"].(map[string]any)["name"]; ok {
		t.Errorf("new email host has a name: %s", r.raw)
	}
	for _, body := range []map[string]any{{"name": "  "}, {"name": strings.Repeat("x", 101)}} {
		expect(t, do(t, s, "PATCH", "/v1/auth/me", session, body), 400)
	}
	r = expect(t, do(t, s, "PATCH", "/v1/auth/me", session, map[string]string{"name": " Priya Shah "}), 200)
	if field(t, r, "host", "name") != "Priya Shah" || field(t, r, "host", "provider") != "email" {
		t.Errorf("after setting the name = %s", r.raw)
	}
	// The session was made before the name; the name still shows.
	if r = expect(t, do(t, s, "GET", "/v1/auth/me", session, nil), 200); field(t, r, "host", "name") != "Priya Shah" {
		t.Errorf("auth/me = %s", r.raw)
	}

	// Google's name fills in at first, and a name the host picks then sticks.
	const named = "google.named.token"
	if r = expect(t, do(t, s, "GET", "/v1/auth/me", named, nil), 200); field(t, r, "host", "name") != "Google Name" {
		t.Errorf("google auth/me = %s", r.raw)
	}
	expect(t, do(t, s, "PATCH", "/v1/auth/me", named, map[string]string{"name": "Gee"}), 200)
	if r = expect(t, do(t, s, "GET", "/v1/auth/me", named, nil), 200); field(t, r, "host", "name") != "Gee" {
		t.Errorf("google name replaced the chosen one: %s", r.raw)
	}
}

func TestGoogleSignInStartsASession(t *testing.T) {
	s, _ := newServer(testStore(t))
	eventID := newEvent(t, s) // made with the Google token directly

	expect(t, do(t, s, "POST", "/v1/auth/google", "", map[string]string{"idToken": "not-a-jwt"}), 401)
	expect(t, do(t, s, "POST", "/v1/auth/google", "", map[string]string{"idToken": "a.b.c"}), 401) // Google rejects it

	r := expect(t, do(t, s, "POST", "/v1/auth/google", "", map[string]string{"idToken": "google.named.token"}), 200)
	session := field(t, r, "sessionToken")
	if !strings.HasPrefix(session, auth.SessionPrefix) || field(t, r, "host", "name") != "Google Name" || field(t, r, "host", "provider") != "google" {
		t.Fatalf("google sign-in = %s", r.raw)
	}
	// The session works like the Google token did, for the same host.
	if r = expect(t, do(t, s, "GET", "/v1/auth/me", session, nil), 200); field(t, r, "host", "email") != "named@example.com" {
		t.Errorf("auth/me = %s", r.raw)
	}
	r = expect(t, do(t, s, "POST", "/v1/auth/google", "", map[string]string{"idToken": hostToken}), 200)
	expect(t, do(t, s, "GET", "/v1/events/"+eventID, field(t, r, "sessionToken"), nil), 200)

	// A name chosen later still shows on the next Google sign-in.
	expect(t, do(t, s, "PATCH", "/v1/auth/me", session, map[string]string{"name": "Gee"}), 200)
	r = expect(t, do(t, s, "POST", "/v1/auth/google", "", map[string]string{"idToken": "google.named.token"}), 200)
	if field(t, r, "host", "name") != "Gee" {
		t.Errorf("second google sign-in = %s", r.raw)
	}
}

func TestRenamingTheHostRenamesTheirOwnEntries(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	expect(t, do(t, s, "PATCH", "/v1/auth/me", hostToken, map[string]string{"name": "Priya Shah"}), 200)
	first, second := newEvent(t, s), newEvent(t, s)
	add := func(eventID, name, email string) string {
		r := expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/participants", hostToken, map[string]string{"name": name, "email": email}), 201)
		return field(t, r, "participant", "participantId")
	}
	me1 := add(first, "Priya Shah", "host@example.com")
	bob := add(first, "Bob", "bob@example.com")
	me2 := add(second, "Mom", "host@example.com") // a name chosen for this event

	expect(t, do(t, s, "PATCH", "/v1/auth/me", hostToken, map[string]string{"name": "Priya Patel"}), 200)
	for _, c := range []struct{ event, id, want string }{
		{first, me1, "Priya Patel"}, {first, bob, "Bob"}, {second, me2, "Mom"},
	} {
		p, err := st.GetParticipant(context.Background(), c.event, c.id)
		if err != nil || p.Name != c.want {
			t.Errorf("%s = %q (%v), want %q", c.id, p.Name, err, c.want)
		}
	}
}

func TestGuestsSeeTheHostsName(t *testing.T) {
	s, q := newServer(testStore(t))
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)

	// No name set yet: the guest page shows none.
	r := expect(t, do(t, s, "GET", "/v1/me", tokens[ids["Alice"]], nil), 200)
	if h, ok := r.body["host"].(map[string]any); !ok || len(h) != 0 {
		t.Errorf("host before a name = %s", r.raw)
	}
	expect(t, do(t, s, "PATCH", "/v1/auth/me", hostToken, map[string]string{"name": "Priya Shah"}), 200)
	r = expect(t, do(t, s, "GET", "/v1/me", tokens[ids["Alice"]], nil), 200)
	if field(t, r, "host", "name") != "Priya Shah" || strings.Contains(r.raw, "host@example.com") {
		t.Errorf("guest sees host = %s", r.raw)
	}
}

func TestInvitingTheSamePersonTwiceInOneRequest(t *testing.T) {
	s, q := newServer(testStore(t))
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice")
	r := expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/invites", hostToken, map[string]any{"participantIds": []string{ids["Alice"], ids["Alice"]}}), 200)
	if r.body["invited"] != float64(1) || len(q.take()) != 1 {
		t.Errorf("got %s", r.raw)
	}
}

func TestInvitingSomeoneJustRemovedIsNotFound(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice")
	p, err := st.GetParticipant(context.Background(), eventID, ids["Alice"])
	if err != nil {
		t.Fatal(err)
	}
	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID+"/participants/"+p.ID, hostToken, nil), 200)
	if err := st.RotateInvite(context.Background(), p, auth.NewToken(auth.InvitePrefix), time.Now().Add(time.Hour)); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("RotateInvite on a removed participant: %v, want ErrNotFound", err)
	}
}

func TestEventDateNotInPast(t *testing.T) {
	s, _ := newServer(testStore(t))
	now := time.Date(2026, 11, 25, 11, 0, 0, 0, time.UTC) // 23:00 on the 24th in UTC-12
	s.Now = func() time.Time { return now }

	expect(t, do(t, s, "POST", "/v1/events", hostToken, map[string]any{"name": "Past", "date": "2026-11-23"}), 400)
	// Today, and yesterday's date while it's still yesterday somewhere (UTC-12), are fine.
	expect(t, do(t, s, "POST", "/v1/events", hostToken, map[string]any{"name": "Today", "date": "2026-11-25"}), 201)
	r := expect(t, do(t, s, "POST", "/v1/events", hostToken, map[string]any{"name": "Party", "date": "2026-11-24"}), 201)
	path := "/v1/events/" + field(t, r, "event", "eventId")

	// Weeks later the party's date has passed: it can stay while other
	// details change, but can't move to another past date.
	now = now.AddDate(0, 1, 0)
	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"date": "2026-11-24", "notes": "Thanks, all!"}), 200)
	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"date": "2026-12-01"}), 400)
	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"date": "2026-12-26"}), 200)
}

func TestUpdateEvent(t *testing.T) {
	s, _ := newServer(testStore(t))
	eventID := newEvent(t, s)
	path := "/v1/events/" + eventID

	r := expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{
		"time": "18:30", "timeZone": "America/New_York", "virtual": true,
		"callUrl": "https://meet.example.com/abc", "budget": "",
	}), 200)
	ev := r.body["event"].(map[string]any)
	if ev["name"] != "Office Party" || ev["date"] != "2099-12-18" {
		t.Errorf("fields left out changed: %s", r.raw)
	}
	if ev["time"] != "18:30" || ev["timeZone"] != "America/New_York" || ev["virtual"] != true || ev["callUrl"] != "https://meet.example.com/abc" {
		t.Errorf("new fields not saved: %s", r.raw)
	}
	if _, ok := ev["budget"]; ok {
		t.Errorf(`budget "" should clear it: %s`, r.raw)
	}

	// It's saved, not just echoed.
	r = expect(t, do(t, s, "GET", path, hostToken, nil), 200)
	if field(t, r, "event", "callUrl") != "https://meet.example.com/abc" || field(t, r, "event", "status") != models.StatusDraft {
		t.Errorf("GET after PATCH: %s", r.raw)
	}

	// Clearing the date alone would strand the time.
	if r := do(t, s, "PATCH", path, hostToken, map[string]any{"date": ""}); r.status != 400 {
		t.Errorf("clearing date under a time: status %d, want 400", r.status)
	}
	expect(t, do(t, s, "PATCH", path, hostToken, map[string]any{"date": "", "time": "", "timeZone": ""}), 200)

	expect(t, do(t, s, "PATCH", path, "google.other.token", map[string]any{"name": "Mine now"}), 404)
	expect(t, do(t, s, "PATCH", "/v1/events/evt_nope", hostToken, map[string]any{"name": "X"}), 404)
}

func TestUpdateEventAfterTheDrawKeepsPairs(t *testing.T) {
	st := testStore(t)
	s, _ := newServer(st)
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Ann", "Ben", "Cat")
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	before := requireOneCircle(t, st, eventID, 3)
	evBefore, _ := st.GetEvent(context.Background(), eventID)

	r := expect(t, do(t, s, "PATCH", "/v1/events/"+eventID, hostToken, map[string]any{"location": "Room 4"}), 200)
	if field(t, r, "event", "status") != models.StatusAssigned {
		t.Errorf("status changed: %s", r.raw)
	}
	after := requireOneCircle(t, st, eventID, 3)
	for id, p := range before {
		if after[id].SanteeID != p.SanteeID {
			t.Fatal("editing the event changed the pairs")
		}
	}
	ev, _ := st.GetEvent(context.Background(), eventID)
	if ev.Version != evBefore.Version || ev.ParticipantCount != 3 {
		t.Errorf("edit touched version or count: %+v", ev)
	}
}

func TestEventDetailsValidate(t *testing.T) {
	s, _ := newServer(testStore(t))
	for _, body := range []map[string]any{
		{"name": "Party", "date": "2099-12-18", "time": "6:30pm", "timeZone": "UTC"},
		{"name": "Party", "date": "2099-12-18", "time": "18:30"},
		{"name": "Party", "time": "18:30", "timeZone": "UTC"},
		{"name": "Party", "date": "2099-12-18", "timeZone": "UTC"},
		{"name": "Party", "date": "2099-12-18", "time": "18:30", "timeZone": "Mars/Base"},
		{"name": "Party", "date": "2099-12-18", "time": "18:30", "timeZone": "Local"},
		{"name": "Party", "callUrl": "javascript:alert(1)"},
		{"name": "Party", "callUrl": "meet.example.com/abc"},
	} {
		if r := do(t, s, "POST", "/v1/events", hostToken, body); r.status != 400 {
			t.Errorf("%v: status %d, want 400", body, r.status)
		}
	}
	eventID := newEvent(t, s)
	if r := do(t, s, "PATCH", "/v1/events/"+eventID, hostToken, map[string]any{"name": "  "}); r.status != 400 {
		t.Errorf("blank name: status %d, want 400", r.status)
	}
}

func TestChangingDetailsEmailsInvitedGuests(t *testing.T) {
	s, q := newServer(testStore(t))
	eventID := newEvent(t, s)
	path := "/v1/events/" + eventID
	ids := addPeople(t, s, eventID, "Ann", "Ben")
	expect(t, do(t, s, "POST", path+"/invites", hostToken, map[string]any{"participantIds": []string{ids["Ann"], ids["Ben"]}}), 200)
	addPeople(t, s, eventID, "Cat") // not invited yet: their invite will have the new details
	q.take()

	emailed := func(body map[string]any) []string {
		t.Helper()
		r := expect(t, do(t, s, "PATCH", path, hostToken, body), 200)
		var got []string
		for _, j := range q.take() {
			if j.Type != jobs.EventUpdated || j.EventID != eventID {
				t.Fatalf("unexpected job %+v", j)
			}
			got = append(got, j.ParticipantID)
		}
		if n := int(r.body["emailsQueued"].(float64)); n != len(got) {
			t.Errorf("emailsQueued = %d, queued %d", n, len(got))
		}
		return got
	}

	for _, body := range []map[string]any{
		{"date": "2099-12-19"},
		{"time": "18:30", "timeZone": "America/New_York"},
		{"location": "Room 4"},
		{"virtual": true},
		{"callUrl": "https://meet.example.com/abc"},
		{"budget": "$30"},
		{"budget": ""},
	} {
		got := emailed(body)
		if len(got) != 2 || !slices.Contains(got, ids["Ann"]) || !slices.Contains(got, ids["Ben"]) {
			t.Errorf("%v: emailed %v, want Ann and Ben only", body, got)
		}
	}
	for _, body := range []map[string]any{
		{"location": "Room 4"}, // same as now
		{"name": "Holiday Party"},
		{"notes": "Bring snacks"},
		{"videoRequired": true},
		{},
	} {
		if got := emailed(body); len(got) != 0 {
			t.Errorf("%v: emailed %v, want nobody", body, got)
		}
	}
}
