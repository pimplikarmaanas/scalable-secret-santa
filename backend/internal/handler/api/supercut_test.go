package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type fakeSupercuts struct {
	mu    sync.Mutex
	tasks []models.SupercutTask
	fail  error
}

func (q *fakeSupercuts) EnqueueSupercut(_ context.Context, ts ...models.SupercutTask) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.fail != nil {
		return q.fail
	}
	q.tasks = append(q.tasks, ts...)
	return nil
}

func (q *fakeSupercuts) take() []models.SupercutTask {
	q.mu.Lock()
	defer q.mu.Unlock()
	ts := q.tasks
	q.tasks = nil
	return ts
}

func TestPlanSupercut(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Hour).Format(time.RFC3339)
	ps := []models.Participant{
		{ID: "a", Name: "Ana", SanteeID: "b"},
		{ID: "b", Name: "Ben", SanteeID: "c"},
		{ID: "c", Name: "Cy", SanteeID: "d"},
		{ID: "d", Name: "Abe", SanteeID: "a"},
	}
	vs := []models.Video{
		{SantaID: "a", SanteeID: "b", OutputKey: "videos/e/1.mp4", DurationSec: 30, UpdatedAt: fresh},
		{SantaID: "b", SanteeID: "c", YouTubeID: "dQw4w9WgXcQ", UpdatedAt: fresh},
		{SantaID: "c", SanteeID: "d", OutputKey: "videos/e/2.mp4", UpdatedAt: now.Add(-models.VideoKeep - time.Hour).Format(time.RFC3339)},
		{SantaID: "d", SanteeID: "a", OutputKey: "videos/e/3.mp4", UpdatedAt: fresh},
		{SantaID: "x", SanteeID: "a", OutputKey: "videos/e/old-pair.mp4", UpdatedAt: fresh},
		{SantaID: "a", SanteeID: "c", OutputKey: "videos/e/not-a-pair.mp4", UpdatedAt: fresh},
	}
	sc := planSupercut(ps, vs, nil, now)

	// Santee names: Ana (from d), Ben (from a), Cy (YouTube), Abe (expired).
	want := []models.SupercutClip{
		{N: 0, SantaID: "d", SanteeID: "a", Key: "videos/e/3.mp4"},
		{N: 1, SantaID: "a", SanteeID: "b", Key: "videos/e/1.mp4", DurationSec: 30},
	}
	if !slices.Equal(sc.Clips, want) {
		t.Errorf("clips = %+v, want %+v", sc.Clips, want)
	}
	wantSkips := []models.SupercutSkip{
		{SantaID: "c", SanteeID: "d", Reason: models.SkipExpired},
		{SantaID: "b", SanteeID: "c", Reason: models.SkipYouTube, YouTubeID: "dQw4w9WgXcQ"},
	}
	if !slices.Equal(sc.Skipped, wantSkips) {
		t.Errorf("skipped = %+v, want %+v", sc.Skipped, wantSkips)
	}

	// The host's order puts Ben first; santees it leaves out (Ana) follow by name.
	sc = planSupercut(ps, vs, map[string]int{"c": 0, "b": 1}, now)
	if len(sc.Clips) != 2 || sc.Clips[0].SanteeID != "b" || sc.Clips[0].N != 0 || sc.Clips[1].SanteeID != "a" || sc.Clips[1].N != 1 {
		t.Errorf("ordered clips = %+v", sc.Clips)
	}
}

func TestSupercutAfterAnEarlyUnlockWaitsForTheReveals(t *testing.T) {
	// Events unlocked before every reveal was required can still finish the reveal, then make a supercut.
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback, s.Supercuts = fakeVideos{}, fakeVideos{}, &fakeSupercuts{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID
	expect(t, do(t, s, "POST", base+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	santa := people[ids["Alice"]].SantaID
	expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	markReady(t, st, eventID, santa, ids["Alice"])
	if _, err := st.UnlockVideos(context.Background(), eventID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409); errCode(r) != "REVEAL_NOT_DONE" {
		t.Errorf("before the reveals: %s", r.raw)
	}
	expect(t, do(t, s, "POST", base+"/unlock", hostToken, nil), 200) // resending the emails still works
	revealAllAndUnlock(t, s, eventID)
	expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 202)
}

func supercutOf(t *testing.T, r result) map[string]any {
	t.Helper()
	sc, ok := r.body["supercut"].(map[string]any)
	if !ok {
		t.Fatalf("no supercut in %s", r.raw)
	}
	return sc
}

func TestSupercut(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	var deleted []string
	s.Uploads, s.Playback = fakeVideos{deleted: &deleted}, fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol", "Host")
	tokens := inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID
	cuts := &fakeSupercuts{}
	s.Supercuts = cuts
	ctx := context.Background()

	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409); errCode(r) != "NOT_ASSIGNED" {
		t.Errorf("before the draw: %s", r.raw)
	}
	r := expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200)
	if r.body["supercut"] != nil || r.body["triesLeft"] != 3.0 {
		t.Errorf("no supercut yet = %s", r.raw)
	}

	expect(t, do(t, s, "POST", base+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 4)
	santaOf := func(n string) string { return people[ids[n]].SantaID }
	for _, n := range []string{"Alice", "Carol"} {
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santaOf(n)], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
		markReady(t, st, eventID, santaOf(n), ids[n])
	}
	expect(t, do(t, s, "PUT", "/v1/me/video/link", tokens[santaOf("Bob")], map[string]string{"url": "https://youtu.be/dQw4w9WgXcQ"}), 200)
	q.take()

	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409); errCode(r) != "VIDEOS_LOCKED" {
		t.Errorf("before the unlock: %s", r.raw)
	}
	revealAllAndUnlock(t, s, eventID)

	s.Supercuts = nil
	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 503); errCode(r) != "NOT_AVAILABLE" {
		t.Errorf("without a queue: %s", r.raw)
	}
	s.Supercuts = cuts

	cuts.fail = errors.New("sqs down")
	expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 500)
	cuts.fail = nil
	r = expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200)
	if sc := supercutOf(t, r); sc["status"] != "failed" || sc["error"] == nil || sc["triesLeft"] != 3.0 {
		t.Errorf("a failed enqueue costs nothing, so it isn't counted: %s", r.raw)
	}

	expect(t, do(t, s, "POST", base+"/supercut", "google.other.token", nil), 404)
	expect(t, do(t, s, "GET", base+"/supercut", "google.other.token", nil), 404)

	for _, order := range [][]string{{"nobody"}, {ids["Carol"], ids["Carol"]}} {
		if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, map[string]any{"order": order}), 400); errCode(r) != "VALIDATION_ERROR" {
			t.Errorf("order %v: %s", order, r.raw)
		}
	}

	// Two presses at once start one build, in the host's order: Carol, then Alice (Bob's YouTube link can't go in).
	var wg sync.WaitGroup
	presses := make([]result, 2)
	order := map[string]any{"order": []string{ids["Carol"], ids["Bob"]}}
	for i := range presses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			presses[i] = do(t, s, "POST", base+"/supercut", hostToken, order)
		}()
	}
	wg.Wait()
	if presses[0].status == 409 {
		presses[0], presses[1] = presses[1], presses[0]
	}
	r = expect(t, presses[0], 202)
	if p := expect(t, presses[1], 409); errCode(p) != "SUPERCUT_BUSY" {
		t.Errorf("second of two presses at once: %s", p.raw)
	}
	sc := supercutOf(t, r)
	if sc["status"] != "building" || sc["clipsTotal"] != 2.0 || sc["clipsDone"] != 0.0 || sc["triesLeft"] != 0.0 || sc["ready"] != nil {
		t.Errorf("started = %s", r.raw)
	}
	skipped := sc["skipped"].([]any)
	if len(skipped) != 1 {
		t.Fatalf("skipped = %v", skipped)
	}
	if sk := skipped[0].(map[string]any); sk["santeeName"] != "Bob" || sk["reason"] != "youtube" || sk["youtubeId"] != "dQw4w9WgXcQ" || sk["santaName"] == "" {
		t.Errorf("skipped = %v", sk)
	}
	tasks := cuts.take()
	if len(tasks) != 2 {
		t.Fatalf("tasks = %+v, want 2 from one build", tasks)
	}
	runID := tasks[0].RunID
	for i, task := range tasks {
		if task.Type != models.SupercutClipTask || task.EventID != eventID || task.RunID != runID || task.N != i || task.V != models.JobVersion {
			t.Errorf("task %d = %+v", i, task)
		}
	}
	stored, err := st.GetSupercut(ctx, eventID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.RunID != runID || len(stored.Clips) != 2 || stored.Clips[0].SanteeID != ids["Carol"] || stored.Clips[1].SanteeID != ids["Alice"] {
		t.Errorf("stored = %+v", stored)
	}
	if _, ok := expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 200).body["supercut"]; ok {
		t.Error("guests see a supercut before one is ready")
	}

	// A worker failure counts.
	if err := st.FailSupercut(ctx, eventID, runID, "ffmpeg broke", true); err != nil {
		t.Fatal(err)
	}
	r = expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200)
	if sc := supercutOf(t, r); sc["status"] != "failed" || sc["error"] != "ffmpeg broke" || sc["triesLeft"] != 2.0 {
		t.Errorf("after a worker failure = %s", r.raw)
	}

	// A build stuck for hours counts as a failure too, and the host can try again.
	expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 202)
	stuck := cuts.take()[0].RunID
	clock := time.Now().Add(models.SupercutStaleAfter + time.Minute)
	s.Now, st.Now = func() time.Time { return clock }, func() time.Time { return clock }
	r = expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200)
	if sc := supercutOf(t, r); sc["status"] != "failed" || sc["error"] != msgSupercutStuck || sc["triesLeft"] != 1.0 {
		t.Errorf("a stuck build = %s, want failed with 1 try left", r.raw)
	}
	expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 202)
	last := cuts.take()[0].RunID
	if stored, _ := st.GetSupercut(ctx, eventID); stored.RunID != last || stored.Failures != 2 {
		t.Errorf("after restarting a stuck build = %+v", stored)
	}
	if err := st.FailSupercut(ctx, eventID, stuck, "late", true); !errors.Is(err, models.ErrStaleSupercut) {
		t.Errorf("failing the replaced stuck run: %v", err)
	}

	out := models.SupercutKey(eventID, last)
	if err := st.FinishSupercut(ctx, eventID, last, out, 95); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishSupercut(ctx, eventID, last, out, 95); !errors.Is(err, models.ErrStaleSupercut) {
		t.Errorf("finishing twice: %v", err)
	}
	r = expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200)
	sc = supercutOf(t, r)
	ready, _ := sc["ready"].(map[string]any)
	if sc["status"] != "ready" || sc["triesLeft"] != 0.0 || ready == nil || !strings.HasPrefix(ready["url"].(string), "https://cdn.test/supercuts/") ||
		!strings.Contains(ready["downloadUrl"].(string), "supercut.mp4") || ready["durationSec"] != 95.0 {
		t.Fatalf("ready = %s", r.raw)
	}
	readyAt, _ := time.Parse(time.RFC3339, ready["readyAt"].(string))
	if ready["expiresAt"] != readyAt.Add(models.SupercutKeep).Format(time.RFC3339) {
		t.Errorf("expiresAt = %v, readyAt %v", ready["expiresAt"], ready["readyAt"])
	}
	guest := expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 200)
	if g, _ := guest.body["supercut"].(map[string]any); g == nil || g["url"] != ready["url"] {
		t.Errorf("guest supercut = %s", guest.raw)
	}

	// A finished supercut is final.
	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409); errCode(r) != "SUPERCUT_DONE" {
		t.Errorf("start after it's ready: %s", r.raw)
	}

	// Once its time is up the supercut is gone.
	clock = clock.Add(models.SupercutKeep + time.Hour)
	if r := expect(t, do(t, s, "GET", base+"/supercut", hostToken, nil), 200); r.body["supercut"] != nil {
		t.Errorf("after it expired = %s", r.raw)
	}
	if _, ok := expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[ids["Alice"]], nil), 200).body["supercut"]; ok {
		t.Error("guests still see the supercut after it expired")
	}
	clock = time.Now()

	expect(t, do(t, s, "DELETE", base, hostToken, nil), 204)
	if !slices.Contains(deleted, out) {
		t.Errorf("deleting the event removed %v, not the supercut %s", deleted, out)
	}
}

func TestSupercutStopsAfterThreeFailures(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	clip := []models.SupercutClip{{N: 0, SantaID: "a", SanteeID: "b", Key: "videos/e/1.mp4"}}
	start := func(run string) error {
		_, err := st.StartSupercut(ctx, "e1", models.Supercut{RunID: run, Clips: clip})
		return err
	}
	if err := start("cut_0"); err != nil {
		t.Fatal(err)
	}
	if err := st.FailSupercut(ctx, "e1", "cut_0", "queue down", false); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= models.MaxSupercutFailures; i++ {
		run := fmt.Sprintf("cut_%d", i)
		if err := start(run); err != nil {
			t.Fatalf("try %d: %v", i, err)
		}
		if err := st.FailSupercut(ctx, "e1", run, "ffmpeg broke", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := start("cut_x"); !errors.Is(err, models.ErrSupercutLimit) {
		t.Errorf("after %d failures: %v", models.MaxSupercutFailures, err)
	}
}

func TestSupercutIsForEventsOfUpTo30Guests(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback, s.Supercuts = fakeVideos{}, fakeVideos{}, &fakeSupercuts{}
	eventID := newEvent(t, s)
	names := make([]string, models.MaxSupercutGuests+1)
	for i := range names {
		names[i] = fmt.Sprintf("Guest%02d", i)
	}
	addPeople(t, s, eventID, names...)
	inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID
	expect(t, do(t, s, "POST", base+"/assign", hostToken, nil), 200)
	revealAllAndUnlock(t, s, eventID)
	if r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409); errCode(r) != "TOO_MANY_GUESTS" {
		t.Errorf("31 guests: %s", r.raw)
	}
}

func TestPlanSupercutWaitsForConvertingVideos(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	fresh := now.Add(-time.Hour).Format(time.RFC3339)
	ps := []models.Participant{
		{ID: "a", Name: "Ana", SanteeID: "b"},
		{ID: "b", Name: "Ben", SanteeID: "c"},
		{ID: "c", Name: "Cy", SanteeID: "d"},
		{ID: "d", Name: "Dee", SanteeID: "a"},
	}
	vs := []models.Video{
		{SantaID: "a", SanteeID: "b", Status: models.VideoProcessing, UpdatedAt: fresh},
		{SantaID: "b", SanteeID: "c", Status: models.VideoFailed, UpdatedAt: fresh},
		// A failed replacement keeps the earlier video, which is what plays at the party.
		{SantaID: "c", SanteeID: "d", Status: models.VideoFailed, OutputKey: "videos/e/earlier.mp4", UpdatedAt: fresh},
		{SantaID: "d", SanteeID: "a", Status: models.VideoUploading, UpdatedAt: fresh},
	}
	sc := planSupercut(ps, vs, nil, now)
	if !slices.Equal(sc.Busy, []string{"a", "b"}) {
		t.Errorf("busy = %v, want Ana's and Ben's santees (the uploading and converting videos)", sc.Busy)
	}
	if len(sc.Clips) != 1 || sc.Clips[0].Key != "videos/e/earlier.mp4" {
		t.Errorf("clips = %+v, want the earlier video of the failed replacement", sc.Clips)
	}
	if want := []models.SupercutSkip{{SantaID: "b", SanteeID: "c", Reason: models.SkipFailed}}; !slices.Equal(sc.Skipped, want) {
		t.Errorf("skipped = %+v, want the failed video listed", sc.Skipped)
	}
}

func TestSupercutWaitsWhileAVideoIsConverting(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback, s.Supercuts = fakeVideos{}, fakeVideos{}, &fakeSupercuts{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	base := "/v1/events/" + eventID
	expect(t, do(t, s, "POST", base+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	for _, n := range []string{"Alice", "Bob"} {
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[people[ids[n]].SantaID], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	}
	markReady(t, st, eventID, people[ids["Alice"]].SantaID, ids["Alice"])
	revealAllAndUnlock(t, s, eventID)

	r := expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 409)
	if errCode(r) != "VIDEOS_CONVERTING" || !strings.Contains(r.raw, "Bob") {
		t.Errorf("with Bob's video still uploading: %s", r.raw)
	}
	markReady(t, st, eventID, people[ids["Bob"]].SantaID, ids["Bob"])
	if sc := supercutOf(t, expect(t, do(t, s, "POST", base+"/supercut", hostToken, nil), 202)); sc["clipsTotal"] != 2.0 {
		t.Errorf("once converted: %v", sc)
	}
}
