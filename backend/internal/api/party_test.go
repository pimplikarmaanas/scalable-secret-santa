package api

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

func pairList(t *testing.T, r result) []map[string]any {
	t.Helper()
	raw, ok := r.body["pairs"].([]any)
	if !ok {
		t.Fatalf("no pairs in %s", r.raw)
	}
	out := make([]map[string]any, len(raw))
	for i, p := range raw {
		out[i] = p.(map[string]any)
	}
	return out
}

func TestPartyRevealAndUnlock(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Videos = fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol", "Host")
	tokens := inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID

	// Nothing to reveal or unlock before the draw.
	for _, path := range []string{"/reveal/next", "/unlock"} {
		if r := expect(t, do(t, s, "POST", base+path, hostToken, nil), 409); errCode(r) != "NOT_ASSIGNED" {
			t.Errorf("%s before the draw: %s", path, r.raw)
		}
	}

	expect(t, do(t, s, "POST", base+"/assign", hostToken, nil), 200)
	q.take()
	people := requireOneCircle(t, st, eventID, 4)
	name := map[string]string{}
	for n, id := range ids {
		name[id] = n
	}
	// Two videos: one for the host (who is also a guest), one for someone else.
	withVideo := map[string]bool{people[ids["Host"]].SantaID: true, ids["Host"]: true}
	for santa := range withVideo {
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
		markReady(t, st, eventID, santa, people[santa].SanteeID)
	}
	q.take() // the uploads' checks

	r := expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200)
	if r.body["revealed"] != 0.0 || r.body["total"] != 4.0 || len(pairList(t, r)) != 0 {
		t.Errorf("reveal before starting = %s", r.raw)
	}
	// Nobody sees all the pairs before the unlock, not even the host.
	expect(t, do(t, s, "GET", base+"/pairs", hostToken, nil), 404)
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 404)

	var order []string
	for i := 1; i <= 4; i++ {
		r := expect(t, do(t, s, "POST", base+"/reveal/next", hostToken, nil), 200)
		if r.body["revealed"] != float64(i) || r.body["total"] != 4.0 {
			t.Fatalf("step %d = %s", i, r.raw)
		}
		santaName, santeeName := field(t, r, "pair", "santaName"), field(t, r, "pair", "santeeName")
		santa := ids[santaName]
		if name[people[santa].SanteeID] != santeeName {
			t.Errorf("revealed %s → %s, but %s has %s", santaName, santeeName, santaName, name[people[santa].SanteeID])
		}
		pair := r.body["pair"].(map[string]any)
		if withVideo[santa] {
			if !strings.HasPrefix(field(t, r, "pair", "video", "url"), "https://cdn.test/videos/") || strings.Contains(r.raw, "downloadUrl") {
				t.Errorf("revealed video = %s", r.raw)
			}
		} else if pair["video"] != nil {
			t.Errorf("%s made no video but got %s", santaName, r.raw)
		}
		order = append(order, santaName)
	}
	if r := expect(t, do(t, s, "POST", base+"/reveal/next", hostToken, nil), 409); errCode(r) != "REVEAL_DONE" {
		t.Errorf("after the last pair: %s", r.raw)
	}
	// A second click that read the event before the first one saved loses.
	if err := st.AdvanceReveal(context.Background(), eventID, nil, 3); !errors.Is(err, store.ErrConflict) {
		t.Errorf("stale reveal: %v", err)
	}

	// A refresh gets the same pairs in the same order.
	r = expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200)
	got := pairList(t, r)
	if len(got) != 4 {
		t.Fatalf("reveal after refresh = %s", r.raw)
	}
	for i, p := range got {
		if p["santaName"] != order[i] {
			t.Errorf("pair %d is %v, want santa %s", i, p, order[i])
		}
	}
	expect(t, do(t, s, "GET", base+"/reveal", "google.other.token", nil), 404)
	expect(t, do(t, s, "POST", base+"/unlock", "google.other.token", nil), 404)

	if strings.Contains(expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200).raw, "videosUnlockedAt") {
		t.Error("reveal shows videosUnlockedAt before the unlock")
	}

	// If the emails can't be queued, the unlock still happens but says so,
	// and pressing again queues them.
	q.fail = errors.New("sqs down")
	expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 500)
	q.fail = nil
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 200)

	// Unlock: everyone is emailed once.
	r = expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200)
	at := field(t, r, "videosUnlockedAt")
	if r.body["emailsQueued"] != 4.0 {
		t.Errorf("unlock = %s", r.raw)
	}
	emailed := map[string]bool{}
	for _, j := range q.take() {
		// A fixed ID per person: queued twice, the worker still sends it once.
		if j.Type != jobs.VideosUnlocked || j.EventID != eventID || j.ID != "unlock-"+eventID+"-"+j.ParticipantID {
			t.Errorf("queued %+v", j)
		}
		emailed[j.ParticipantID] = true
	}
	if len(emailed) != 4 {
		t.Errorf("emailed %v, want everyone", emailed)
	}
	r = expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200)
	if r.body["emailsQueued"] != 0.0 || field(t, r, "videosUnlockedAt") != at || len(q.take()) != 0 {
		t.Errorf("second unlock = %s", r.raw)
	}

	// Every guest, and the host, now sees every pair, with download links.
	for _, who := range []string{"Alice", "Host"} {
		me := ids[who]
		r = expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[me], nil), 200)
		checkAllPairs(t, r, people, name, withVideo)
		// Exactly one pair is theirs as santa and one as santee, marked by ID.
		mine, forMe := 0, 0
		for _, p := range pairList(t, r) {
			if p["mine"] == true {
				mine++
				if p["santaName"] != who {
					t.Errorf("%s: mine on %v", who, p)
				}
			}
			if p["forMe"] == true {
				forMe++
				if p["santeeName"] != who {
					t.Errorf("%s: forMe on %v", who, p)
				}
			}
		}
		if mine != 1 || forMe != 1 {
			t.Errorf("%s: mine %d, forMe %d in %s", who, mine, forMe, r.raw)
		}
	}
	// The host's list has no flags: the host may not be in the draw.
	r = expect(t, do(t, s, "GET", base+"/pairs", hostToken, nil), 200)
	checkAllPairs(t, r, people, name, withVideo)
	if strings.Contains(r.raw, `"mine"`) || strings.Contains(r.raw, `"forMe"`) {
		t.Errorf("host pairs have guest flags: %s", r.raw)
	}
}

func checkAllPairs(t *testing.T, r result, people map[string]models.Participant, name map[string]string, withVideo map[string]bool) {
	t.Helper()
	ps := pairList(t, r)
	if len(ps) != 4 {
		t.Fatalf("pairs = %s", r.raw)
	}
	for _, p := range ps {
		santa := ""
		for id, n := range name {
			if n == p["santaName"] {
				santa = id
			}
		}
		if p["santeeName"] != name[people[santa].SanteeID] {
			t.Errorf("pair %v is wrong", p)
		}
		v, _ := p["video"].(map[string]any)
		if withVideo[santa] != (v != nil) {
			t.Errorf("pair %v: video %v, want %v", p, v != nil, withVideo[santa])
		}
		if v != nil {
			dl, _ := v["downloadUrl"].(string)
			want := "download=" + strings.ReplaceAll("Secret Santa video from "+name[santa]+" to "+p["santeeName"].(string)+".mp4", " ", "+")
			if !strings.Contains(dl, want) || v["url"] == nil {
				t.Errorf("video links = %v, want download %s", v, want)
			}
		}
	}
}
