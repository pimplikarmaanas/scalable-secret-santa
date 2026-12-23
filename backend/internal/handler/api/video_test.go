package api

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type fakeVideos struct{ deleted *[]string }

func (f fakeVideos) DeleteObjects(_ context.Context, keys []string) error {
	if f.deleted != nil {
		*f.deleted = append(*f.deleted, keys...)
	}
	return nil
}

func (fakeVideos) PresignUpload(_ context.Context, key, contentType string) (models.VideoUpload, error) {
	return models.VideoUpload{URL: "https://bucket.s3.test/", Fields: map[string]string{"key": key, "Content-Type": contentType}}, nil
}

func (fakeVideos) PlaybackURL(_ context.Context, key, downloadAs string, _ time.Time) (string, error) {
	if downloadAs != "" {
		return "https://cdn.test/" + key + "?download=" + url.QueryEscape(downloadAs) + "&Signature=x", nil
	}
	return "https://cdn.test/" + key + "?Signature=x", nil
}

func videoList(t *testing.T, r result) []map[string]any {
	t.Helper()
	raw, ok := r.body["videos"].([]any)
	if !ok {
		t.Fatalf("no videos in %s", r.raw)
	}
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func markReady(t *testing.T, st *clients.DynamoDB, eventID, santaID, santeeID string) {
	t.Helper()
	v, err := st.GetVideo(context.Background(), eventID, santaID, santeeID)
	if err != nil {
		t.Fatal(err)
	}
	err = st.UpdateVideo(context.Background(), eventID, santaID, santeeID, v.UploadID, models.VideoUpdate{
		Status: models.VideoReady, OutputKey: models.OutputKey(eventID, v.UploadID), DurationSec: 61,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVideoUploadNeedsTheDraw(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)

	r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[ids["Alice"]], map[string]any{"contentType": "video/mp4", "size": 1000}), 409)
	if errCode(r) != "NOT_ASSIGNED" {
		t.Errorf("code = %s", errCode(r))
	}
	expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[ids["Alice"]], nil), 404)
}

func TestVideoSurpriseRules(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol", "Host")
	tokens := inviteAll(t, s, q, eventID)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	q.take()
	people := requireOneCircle(t, st, eventID, 4)
	name := map[string]string{}
	for n, id := range ids {
		name[id] = n
	}

	santaOfHost := people[ids["Host"]].SantaID
	santa := santaOfHost
	santee := ids["Host"]
	other := people[santee].SanteeID
	if other == santaOfHost {
		t.Fatal("test needs 4 people in one circle")
	}
	otherSantee := people[other].SanteeID

	for _, body := range []map[string]any{
		{"contentType": "image/png", "size": 1000},
		{"contentType": "video/mp4", "size": 0},
		{"contentType": "video/mp4", "size": models.MaxUploadBytes + 1},
	} {
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], body), 400)
	}

	expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 404)

	for _, sa := range []string{santa, other} {
		r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[sa], map[string]any{"contentType": "Video/QuickTime", "size": 50 << 20}), 201)
		key := field(t, r, "upload", "fields", "key")
		if !strings.HasPrefix(key, "uploads/"+eventID+"/"+sa+"/"+people[sa].SanteeID+"/vid_") {
			t.Errorf("upload key = %s", key)
		}
		if field(t, r, "upload", "fields", "Content-Type") != "video/quicktime" || field(t, r, "video", "status") != models.VideoUploading {
			t.Errorf("upload = %s", r.raw)
		}
	}
	for i, j := range q.take() {
		sa := []string{santa, other}[i]
		if j.Type != models.JobVideoUploadCheck || j.ParticipantID != sa || j.UploadID == "" || j.Delay != models.UploadCheckEvery {
			t.Errorf("queued %+v, want an upload check for %s", j, name[sa])
		}
	}

	r := expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 200)
	if field(t, r, "video", "status") != models.VideoUploading || strings.Contains(r.raw, "url") {
		t.Errorf("my video while uploading = %s", r.raw)
	}
	markReady(t, st, eventID, santa, santee)
	markReady(t, st, eventID, other, otherSantee)
	r = expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 200)
	if !strings.HasPrefix(field(t, r, "video", "url"), "https://cdn.test/videos/") {
		t.Errorf("my ready video = %s", r.raw)
	}

	for _, se := range []string{santee, otherSantee} {
		expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[se], nil), 404)
	}

	r = expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", hostToken, nil), 200)
	if strings.Contains(r.raw, santa) || strings.Contains(r.raw, other) || strings.Contains(r.raw, "https://") {
		t.Errorf("host list gives something away: %s", r.raw)
	}
	vs := videoList(t, r)
	if len(vs) != 2 {
		t.Fatalf("host list = %s", r.raw)
	}
	allowed := map[string]bool{"santeeName": true, "status": true, "playable": true, "youtube": true, "durationSec": true}
	for _, v := range vs {
		for k := range v {
			if !allowed[k] {
				t.Errorf("host list entry has %q: %v", k, v)
			}
		}
		if v["playable"] != true || (v["santeeName"] != "Host" && v["santeeName"] != name[otherSantee]) {
			t.Errorf("unexpected entry %v", v)
		}
	}
	expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", "google.other.token", nil), 404)

	s.Now = func() time.Time { return time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC) }
	expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[otherSantee], nil), 404)
	expect(t, do(t, s, "GET", "/v1/me/pairs", tokens[otherSantee], nil), 404)

	revealAllAndUnlock(t, s, eventID)
	r = expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[otherSantee], nil), 200)
	if field(t, r, "video", "url") == "" {
		t.Errorf("received = %s", r.raw)
	}
	expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[people[otherSantee].SanteeID], nil), 404)
}

func TestReceivedVideoNeedsAReadyVideo(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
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
	expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	revealAllAndUnlock(t, s, eventID)
	expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[santee], nil), 404)
	markReady(t, st, eventID, santa, santee)
	r := expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[santee], nil), 200)
	want := "download=" + url.QueryEscape("Secret Santa video from "+people[santa].Name+" to "+people[santee].Name+".mp4")
	if field(t, r, "video", "url") == "" || !strings.Contains(field(t, r, "video", "downloadUrl"), want) {
		t.Errorf("received = %s", r.raw)
	}
}

func TestCancellingAnUploadForgetsIt(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	var deleted []string
	s.Uploads, s.Playback = fakeVideos{deleted: &deleted}, fakeVideos{deleted: &deleted}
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
	tok := tokens[santa]
	upload := func() string {
		r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tok, map[string]any{"contentType": "video/mp4", "size": 10}), 201)
		return field(t, r, "upload", "fields", "key")
	}

	expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tok, nil), 404)

	first := upload()
	expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tok, nil), 204)
	expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 404)
	if len(deleted) != 1 || deleted[0] != first {
		t.Errorf("deleted %v, want %s", deleted, first)
	}

	upload()
	markReady(t, st, eventID, santa, santee)
	upload()
	expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tok, nil), 204)
	r := expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
	if field(t, r, "video", "status") != models.VideoReady || field(t, r, "video", "url") == "" {
		t.Errorf("after cancelling a replacement = %s", r.raw)
	}
	if v, err := st.GetVideo(context.Background(), eventID, santa, santee); err != nil || v.UploadID != "" || v.SourceKey != "" {
		t.Errorf("video after cancel = %+v, %v", v, err)
	}

	upload()
	v, _ := st.GetVideo(context.Background(), eventID, santa, santee)
	if err := st.UpdateVideo(context.Background(), eventID, santa, santee, v.UploadID, models.VideoUpdate{Status: models.VideoProcessing}); err != nil {
		t.Fatal(err)
	}
	r = expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tok, nil), 409)
	if errCode(r) != "CONFLICT" {
		t.Errorf("late cancel = %s", r.raw)
	}
}

func TestDeletingMyVideo(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	var deleted []string
	s.Uploads, s.Playback = fakeVideos{deleted: &deleted}, fakeVideos{deleted: &deleted}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)

	expect(t, do(t, s, "DELETE", "/v1/me/video", tokens[ids["Alice"]], nil), 409)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	var santa string
	for id := range people {
		santa = id
		break
	}
	santee := people[santa].SanteeID
	tok := tokens[santa]
	upload := func() string {
		r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tok, map[string]any{"contentType": "video/mp4", "size": 10}), 201)
		return field(t, r, "upload", "fields", "key")
	}

	expect(t, do(t, s, "DELETE", "/v1/me/video", tok, nil), 404)

	upload()
	markReady(t, st, eventID, santa, santee)
	ready, _ := st.GetVideo(context.Background(), eventID, santa, santee)
	replacement := upload()
	inFlight, _ := st.GetVideo(context.Background(), eventID, santa, santee)
	deleted = nil
	expect(t, do(t, s, "DELETE", "/v1/me/video", tok, nil), 204)
	expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 404)
	if len(deleted) != 2 || deleted[0] != replacement || deleted[1] != ready.OutputKey {
		t.Errorf("deleted %v, want %s and %s", deleted, replacement, ready.OutputKey)
	}
	if vs := videoList(t, expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", hostToken, nil), 200)); len(vs) != 0 {
		t.Errorf("host board after delete = %v", vs)
	}
	err := st.UpdateVideo(context.Background(), eventID, santa, santee, inFlight.UploadID, models.VideoUpdate{Status: models.VideoReady, OutputKey: "late.mp4"})
	if !errors.Is(err, models.ErrStaleVideo) {
		t.Errorf("late transcoder update = %v, want ErrStaleVideo", err)
	}

	upload()
	markReady(t, st, eventID, santa, santee)
	expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)

	revealAllAndUnlock(t, s, eventID)
	r := expect(t, do(t, s, "DELETE", "/v1/me/video", tok, nil), 409)
	if errCode(r) != "VIDEOS_UNLOCKED" {
		t.Errorf("delete after unlock = %s", r.raw)
	}
	expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
}

func TestDeleteEventRemovesEverything(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	var deleted []string
	s.Uploads, s.Playback = fakeVideos{deleted: &deleted}, fakeVideos{deleted: &deleted}
	eventID := newEvent(t, s)
	keep := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	var santa string
	for id := range people {
		santa = id
		break
	}
	expect(t, do(t, s, "POST", "/v1/me/messages", tokens[santa], map[string]string{"with": "santee", "body": "hi"}), 201)
	r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	source := field(t, r, "upload", "fields", "key")
	markReady(t, st, eventID, santa, people[santa].SanteeID)
	q.take()

	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID, "google.other.token", nil), 404)
	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID, hostToken, nil), 204)

	v := strings.Join(deleted, " ")
	if !strings.Contains(v, source) || !strings.Contains(v, "videos/"+eventID+"/") {
		t.Errorf("deleted files %v, want the upload %s and its MP4", deleted, source)
	}
	expect(t, do(t, s, "GET", "/v1/events/"+eventID, hostToken, nil), 404)
	expect(t, do(t, s, "DELETE", "/v1/events/"+eventID, hostToken, nil), 404)
	r = expect(t, do(t, s, "GET", "/v1/events", hostToken, nil), 200)
	if strings.Contains(r.raw, eventID) || !strings.Contains(r.raw, keep) {
		t.Errorf("events after delete = %s", r.raw)
	}
	for _, tok := range tokens {
		expect(t, do(t, s, "GET", "/v1/me", tok, nil), 401)
	}
	if _, err := st.GetParticipant(context.Background(), eventID, santa); !errors.Is(err, models.ErrNotFound) {
		t.Errorf("participant after delete: %v", err)
	}
	if vs, err := st.ListVideos(context.Background(), eventID); err != nil || len(vs) != 0 {
		t.Errorf("videos after delete = %v, %v", vs, err)
	}
	if js := q.take(); len(js) != 0 {
		t.Errorf("deleting queued %+v", js)
	}
}

func TestYouTubeLink(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	var deleted []string
	s.Uploads, s.Playback = fakeVideos{deleted: &deleted}, fakeVideos{deleted: &deleted}
	eventID := newEvent(t, s)
	addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	link := map[string]string{"url": "https://youtu.be/dQw4w9WgXcQ"}
	for _, tok := range tokens {
		expect(t, do(t, s, "PUT", "/v1/me/video/link", tok, link), 409)
		break
	}
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	people := requireOneCircle(t, st, eventID, 3)
	var santa string
	for id := range people {
		santa = id
		break
	}
	santee := people[santa].SanteeID
	tok := tokens[santa]

	expect(t, do(t, s, "PUT", "/v1/me/video/link", tok, map[string]string{"url": "https://vimeo.com/1"}), 400)

	expect(t, do(t, s, "POST", "/v1/me/video/upload", tok, map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	markReady(t, st, eventID, santa, santee)
	uploaded, _ := st.GetVideo(context.Background(), eventID, santa, santee)
	r := expect(t, do(t, s, "PUT", "/v1/me/video/link", tok, link), 200)
	if field(t, r, "video", "youtubeId") != "dQw4w9WgXcQ" || field(t, r, "video", "status") != models.VideoReady {
		t.Errorf("set link = %s", r.raw)
	}
	if strings.Join(deleted, " ") != uploaded.SourceKey+" "+uploaded.OutputKey {
		t.Errorf("deleted %v, want the old upload and MP4", deleted)
	}
	r = expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
	if field(t, r, "video", "youtubeId") != "dQw4w9WgXcQ" || strings.Contains(r.raw, `"url"`) {
		t.Errorf("my video = %s", r.raw)
	}
	vs := videoList(t, expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", hostToken, nil), 200))
	if len(vs) != 1 || vs[0]["playable"] != true || vs[0]["youtube"] != true {
		t.Errorf("host list = %v", vs)
	}

	expect(t, do(t, s, "POST", "/v1/me/video/upload", tok, map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tok, nil), 204)
	r = expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
	if field(t, r, "video", "youtubeId") != "dQw4w9WgXcQ" || field(t, r, "video", "status") != models.VideoReady {
		t.Errorf("after cancelling an upload over a link = %s", r.raw)
	}

	revealAllAndUnlock(t, s, eventID)
	r = expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[santee], nil), 200)
	if field(t, r, "video", "youtubeId") != "dQw4w9WgXcQ" || strings.Contains(r.raw, "downloadUrl") {
		t.Errorf("received = %s", r.raw)
	}
	r = expect(t, do(t, s, "PUT", "/v1/me/video/link", tok, link), 409)
	if errCode(r) != "VIDEOS_UNLOCKED" {
		t.Errorf("link after unlock = %s", r.raw)
	}
}

func TestUploadReplacesYouTubeLink(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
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
	tok := tokens[santa]

	expect(t, do(t, s, "PUT", "/v1/me/video/link", tok, map[string]string{"url": "https://youtu.be/dQw4w9WgXcQ"}), 200)
	expect(t, do(t, s, "POST", "/v1/me/video/upload", tok, map[string]any{"contentType": "video/mp4", "size": 10}), 201)
	r := expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
	if field(t, r, "video", "status") != models.VideoUploading || field(t, r, "video", "youtubeId") != "dQw4w9WgXcQ" {
		t.Errorf("link should play while the upload runs: %s", r.raw)
	}
	markReady(t, st, eventID, santa, santee)
	r = expect(t, do(t, s, "GET", "/v1/me/video", tok, nil), 200)
	if field(t, r, "video", "url") == "" || strings.Contains(r.raw, "youtubeId") {
		t.Errorf("after the upload is ready = %s", r.raw)
	}
}

func TestReuploadKeepsTheOldVideoPlaying(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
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
	body := map[string]any{"contentType": "video/mp4", "size": 10}
	expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], body), 201)
	markReady(t, st, eventID, santa, santee)
	first := field(t, expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 200), "video", "url")

	expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[santa], body), 201)
	r := expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 200)
	if field(t, r, "video", "status") != models.VideoUploading || field(t, r, "video", "url") != first {
		t.Errorf("during re-upload = %s", r.raw)
	}
	vs := videoList(t, expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", hostToken, nil), 200))
	if len(vs) != 1 || vs[0]["playable"] != true || vs[0]["status"] != models.VideoUploading {
		t.Errorf("host list during re-upload = %v", vs)
	}

	v, _ := st.GetVideo(context.Background(), eventID, santa, santee)
	if err := st.UpdateVideo(context.Background(), eventID, santa, santee, v.UploadID, models.VideoUpdate{Status: models.VideoFailed, Error: "not a video"}); err != nil {
		t.Fatal(err)
	}
	r = expect(t, do(t, s, "GET", "/v1/me/video", tokens[santa], nil), 200)
	if field(t, r, "video", "status") != models.VideoFailed || field(t, r, "video", "error") != "not a video" || field(t, r, "video", "url") != first {
		t.Errorf("after failed re-upload = %s", r.raw)
	}
}

func TestNoNewUploadsAfterTheUnlock(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	body := map[string]any{"contentType": "video/mp4", "size": 1000}
	alice, bob := ids["Alice"], ids["Bob"]
	expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[alice], body), 201)
	revealAllAndUnlock(t, s, eventID)
	q.take()

	// Neither a replacement nor a first video.
	for _, id := range []string{alice, bob} {
		if r := expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[id], body), 409); errCode(r) != "VIDEOS_UNLOCKED" {
			t.Errorf("upload after the unlock = %s", r.raw)
		}
	}
	if js := q.take(); len(js) != 0 {
		t.Errorf("refused uploads queued %+v", js)
	}
	// An upload already on its way still finishes.
	a, err := st.GetParticipant(context.Background(), eventID, alice)
	if err != nil {
		t.Fatal(err)
	}
	markReady(t, st, eventID, alice, a.SanteeID)
	expect(t, do(t, s, "GET", "/v1/me/video/received", tokens[a.SanteeID], nil), 200)
}

func TestExpiredVideosArentPlayable(t *testing.T) {
	st := testStore(t)
	s, q := newServer(st)
	s.Uploads, s.Playback = fakeVideos{}, fakeVideos{}
	ctx := context.Background()
	eventID := newEvent(t, s)
	ids := addPeople(t, s, eventID, "Alice", "Bob", "Carol")
	tokens := inviteAll(t, s, q, eventID)
	expect(t, do(t, s, "POST", "/v1/events/"+eventID+"/assign", hostToken, nil), 200)
	alice, err := st.GetParticipant(ctx, eventID, ids["Alice"])
	if err != nil {
		t.Fatal(err)
	}
	upload := func() {
		t.Helper()
		expect(t, do(t, s, "POST", "/v1/me/video/upload", tokens[alice.ID], map[string]any{"contentType": "video/mp4", "size": 1000}), 201)
	}
	upload()
	markReady(t, st, eventID, alice.ID, alice.SanteeID)
	made := time.Now()
	at := func(d time.Duration) {
		clock := made.Add(d)
		s.Now, st.Now = func() time.Time { return clock }, func() time.Time { return clock }
	}
	host := func() map[string]any {
		t.Helper()
		return videoList(t, expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/videos", hostToken, nil), 200))[0]
	}

	// A cancelled replacement touches updatedAt, but the file is as old as it was.
	at(models.VideoKeep - time.Hour)
	upload()
	expect(t, do(t, s, "DELETE", "/v1/me/video/upload", tokens[alice.ID], nil), 204)
	if v := host(); v["playable"] != true {
		t.Errorf("before it expires = %v", v)
	}

	at(models.VideoKeep + time.Hour)
	if v := host(); v["playable"] != false || v["expired"] != true {
		t.Errorf("host's list after it expired = %v", v)
	}
	// Alice's link lasts 90 days, so look through the store's rules rather than her page.
	v, err := st.GetVideo(ctx, eventID, alice.ID, alice.SanteeID)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.DropExpired(s.Now()); !got.Expired || got.Playable() {
		t.Errorf("my expired video = %+v", got)
	}
	r := expect(t, do(t, s, "GET", "/v1/events/"+eventID+"/reveal", hostToken, nil), 200)
	if strings.Contains(r.raw, "cdn.test") {
		t.Errorf("the reveal links to an expired video: %s", r.raw)
	}
}
