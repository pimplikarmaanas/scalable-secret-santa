package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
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

// revealAllAndUnlock reveals every Secret Santa, which the unlock requires, then unlocks the videos.
func revealAllAndUnlock(t *testing.T, s *Server, eventID string) result {
	t.Helper()
	base := "/v1/events/" + eventID
	var rv struct {
		Santees []struct {
			SanteeID string `json:"santeeId"`
		} `json:"santees"`
	}
	if err := json.Unmarshal([]byte(expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200).raw), &rv); err != nil || len(rv.Santees) == 0 {
		t.Fatalf("reveal list: %v", err)
	}
	for _, sn := range rv.Santees {
		expect(t, do(t, s, "POST", base+"/reveal/"+sn.SanteeID, hostToken, nil), 200)
	}
	return expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200)
}

func TestPartyRevealAndUnlock(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol", "Host")
	tokens := inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID

	for _, path := range []string{"/reveal/" + ids["Alice"], "/unlock"} {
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
	withVideo := map[string]bool{people[ids["Host"]].SantaID: true, ids["Host"]: true}
	for santa := range withVideo {
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
		markReady(t, st, eventID, santa, people[santa].SanteeID)
	}
	q.take()

	expect(t, do(t, s, "GET", base+"/pairs", hostToken, nil), 404)
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 404)

	santees := santeeList(t, expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200))
	for i, want := range []string{"Alice", "Bob", "Carol", "Host"} {
		sn := santees[i]
		santa := people[ids[want]].SantaID
		if sn["santeeName"] != want || sn["santeeId"] != ids[want] || sn["santaName"] != nil {
			t.Errorf("santee %d = %v, want %s with no santa", i, sn, want)
		}
		v, _ := sn["video"].(map[string]any)
		if withVideo[santa] != (v != nil) {
			t.Errorf("%s: video %v, want %v", want, v, withVideo[santa])
		}
		if v != nil && (!strings.HasPrefix(v["url"].(string), "https://cdn.test/videos/") || v["downloadUrl"] != nil) {
			t.Errorf("%s: video links = %v", want, v)
		}
	}

	for range 2 {
		r := expect(t, do(t, s, "POST", base+"/reveal/"+ids["Carol"], hostToken, nil), 200)
		if field(t, r, "santaName") != name[people[ids["Carol"]].SantaID] || field(t, r, "santeeId") != ids["Carol"] {
			t.Errorf("reveal Carol = %s", r.raw)
		}
	}
	expect(t, do(t, s, "POST", base+"/reveal/nobody", hostToken, nil), 404)
	ev := expect(t, do(t, s, "GET", base, hostToken, nil), 200).body["event"].(map[string]any)
	if ev["revealed"] != 1.0 {
		t.Errorf("revealed after Carol twice = %v", ev["revealed"])
	}
	for _, sn := range santeeList(t, expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200)) {
		want := ""
		if sn["santeeName"] == "Carol" {
			want = name[people[ids["Carol"]].SantaID]
		}
		if got, _ := sn["santaName"].(string); got != want {
			t.Errorf("after revealing Carol, %v shows santa %q", sn["santeeName"], got)
		}
		wantID := ""
		if sn["santeeName"] == "Carol" {
			wantID = people[ids["Carol"]].SantaID
		}
		if got, _ := sn["santaId"].(string); got != wantID {
			t.Errorf("after revealing Carol, %v shows santa ID %q, want %q", sn["santeeName"], got, wantID)
		}
	}
	expect(t, do(t, s, "POST", base+"/reveal/"+ids["Carol"], "google.other.token", nil), 404)
	expect(t, do(t, s, "GET", base+"/reveal", "google.other.token", nil), 404)
	expect(t, do(t, s, "POST", base+"/unlock", "google.other.token", nil), 404)

	if strings.Contains(expect(t, do(t, s, "GET", base+"/reveal", hostToken, nil), 200).raw, "videosUnlockedAt") {
		t.Error("reveal shows videosUnlockedAt before the unlock")
	}

	if r := expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 409); errCode(r) != "REVEAL_NOT_DONE" {
		t.Errorf("unlock with 3 santas hidden: %s", r.raw)
	}
	for _, n := range []string{"Alice", "Bob"} {
		expect(t, do(t, s, "POST", base+"/reveal/"+ids[n], hostToken, nil), 200)
	}
	if r := expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 409); errCode(r) != "REVEAL_NOT_DONE" {
		t.Errorf("unlock with Host's santa hidden: %s", r.raw)
	}
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 404)
	expect(t, do(t, s, "POST", base+"/reveal/"+ids["Host"], hostToken, nil), 200)

	q.fail = errors.New("sqs down")
	expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 500)
	q.fail = nil
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 200)
	if r := expect(t, do(t, s, "GET", base, hostToken, nil), 200); r.body["event"].(map[string]any)["unlockEmailsPending"] != true {
		t.Errorf("after a failed queue the emails aren't pending: %s", r.raw)
	}

	r := expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200)
	at := field(t, r, "videosUnlockedAt")
	if r.body["emailsQueued"] != 4.0 {
		t.Errorf("unlock = %s", r.raw)
	}
	emailed := map[string]bool{}
	for _, j := range q.take() {
		if j.Type != models.JobVideosUnlocked || j.EventID != eventID || j.ID != "unlock-"+eventID+"-"+j.ParticipantID {
			t.Errorf("queued %+v", j)
		}
		emailed[j.ParticipantID] = true
	}
	if len(emailed) != 4 {
		t.Errorf("emailed %v, want everyone", emailed)
	}
	if r := expect(t, do(t, s, "GET", base, hostToken, nil), 200); r.body["event"].(map[string]any)["unlockEmailsPending"] != nil {
		t.Errorf("still pending after the emails were queued: %s", r.raw)
	}
	r = expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200)
	if r.body["emailsQueued"] != 0.0 || field(t, r, "videosUnlockedAt") != at || len(q.take()) != 0 {
		t.Errorf("second unlock = %s", r.raw)
	}

	for _, who := range []string{"Alice", "Host"} {
		me := ids[who]
		r = expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[me], nil), 200)
		checkAllPairs(t, r, people, name, withVideo)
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
	r = expect(t, do(t, s, "GET", base+"/pairs", hostToken, nil), 200)
	checkAllPairs(t, r, people, name, withVideo)
	if strings.Contains(r.raw, `"mine"`) || strings.Contains(r.raw, `"forMe"`) {
		t.Errorf("host pairs have guest flags: %s", r.raw)
	}
}

func santeeList(t *testing.T, r result) []map[string]any {
	t.Helper()
	raw, ok := r.body["santees"].([]any)
	if !ok || len(raw) != 4 {
		t.Fatalf("santees = %s", r.raw)
	}
	out := make([]map[string]any, len(raw))
	for i, sn := range raw {
		out[i] = sn.(map[string]any)
	}
	return out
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
