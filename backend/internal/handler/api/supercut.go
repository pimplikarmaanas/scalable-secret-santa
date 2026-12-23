package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const (
	msgSupercutNotQueued = "We couldn't start the supercut. Please try again in a minute."
	msgSupercutStuck     = "Making the supercut took too long, so it stopped."
)

var (
	errVideosLocked     = apiErr(http.StatusConflict, "VIDEOS_LOCKED", "unlock the videos first")
	errRevealNotDone    = apiErr(http.StatusConflict, "REVEAL_NOT_DONE", "reveal every guest's Secret Santa first")
	errNoSupercutClips  = apiErr(http.StatusConflict, "NO_CLIPS", "none of the videos can go in a supercut: YouTube links and expired videos are left out")
	errSupercutBusy     = apiErr(http.StatusConflict, "SUPERCUT_BUSY", models.ErrSupercutBusy.Error())
	errTooManyGuests    = apiErr(http.StatusConflict, "TOO_MANY_GUESTS", fmt.Sprintf("supercuts are for events of up to %d guests", models.MaxSupercutGuests))
	errSupercutDone     = apiErr(http.StatusConflict, "SUPERCUT_DONE", models.ErrSupercutDone.Error())
	errSupercutLimit    = apiErr(http.StatusConflict, "SUPERCUT_LIMIT", models.ErrSupercutLimit.Error())
	errSupercutDisabled = apiErr(http.StatusServiceUnavailable, "NOT_AVAILABLE", "supercuts aren't available yet")
)

// errVideosConverting refuses a supercut while a video is still uploading or converting: it would be left out, and a
// finished supercut is final.
func errVideosConverting(names []string) error {
	return apiErr(http.StatusConflict, "VIDEOS_CONVERTING",
		fmt.Sprintf("still uploading or converting: %s; try again in a few minutes", strings.Join(names, ", ")))
}

// supercutOrder ranks santees by the host's chosen order. Every ID must be a guest of the event, once.
func supercutOrder(ps []models.Participant, order []string) (map[string]int, error) {
	known := make(map[string]bool, len(ps))
	for _, p := range ps {
		known[p.ID] = true
	}
	rank := make(map[string]int, len(order))
	for i, id := range order {
		if !known[id] {
			return nil, badRequest("order: " + id + " isn't a guest of this event")
		}
		if _, dup := rank[id]; dup {
			return nil, badRequest("order: " + id + " is listed twice")
		}
		rank[id] = i
	}
	return rank, nil
}

// planSupercut picks the uploaded videos of current pairs. They go in the host's order (rank, by santee); any santee it
// leaves out follows, ordered by name like the reveal page. YouTube links can't be downloaded, and videos older than the
// bucket's expiry are gone or about to be, so both are skipped, and so is a video whose conversion failed with no earlier
// one to fall back on. A failed replacement keeps the earlier video, which plays at the party, so that one goes in.
// busy lists the santees whose video is still uploading or converting.
func planSupercut(ps []models.Participant, vs []models.Video, rank map[string]int, now time.Time) models.Supercut {
	byID := make(map[string]models.Participant, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}
	pos := func(v models.Video) int {
		if r, ok := rank[v.SanteeID]; ok {
			return r
		}
		return len(rank)
	}
	sort.Slice(vs, func(i, j int) bool {
		if a, b := pos(vs[i]), pos(vs[j]); a != b {
			return a < b
		}
		a, b := byID[vs[i].SanteeID].Name, byID[vs[j].SanteeID].Name
		if a != b {
			return a < b
		}
		return vs[i].SantaID < vs[j].SantaID
	})
	sc := models.Supercut{Clips: []models.SupercutClip{}, Skipped: []models.SupercutSkip{}}
	for _, v := range vs {
		v = v.DropExpired(now)
		santa, ok := byID[v.SantaID]
		if _, ok2 := byID[v.SanteeID]; !ok || !ok2 || santa.SanteeID != v.SanteeID {
			continue
		}
		skip := models.SupercutSkip{SantaID: v.SantaID, SanteeID: v.SanteeID}
		switch {
		case v.Status == models.VideoUploading || v.Status == models.VideoProcessing:
			sc.Busy = append(sc.Busy, v.SanteeID)
		case v.Expired:
			skip.Reason = models.SkipExpired
			sc.Skipped = append(sc.Skipped, skip)
		case v.OutputKey != "":
			sc.Clips = append(sc.Clips, models.SupercutClip{
				N: len(sc.Clips), SantaID: v.SantaID, SanteeID: v.SanteeID, Key: v.OutputKey, DurationSec: v.DurationSec,
			})
		case v.YouTubeID != "":
			skip.Reason, skip.YouTubeID = models.SkipYouTube, v.YouTubeID
			sc.Skipped = append(sc.Skipped, skip)
		case v.Status == models.VideoFailed:
			skip.Reason = models.SkipFailed
			sc.Skipped = append(sc.Skipped, skip)
		}
	}
	return sc
}

// allRevealed reports whether the host has revealed the Secret Santa of every guest who has one.
func allRevealed(ev models.Event, ps []models.Participant) bool {
	revealed := make(map[string]bool, len(ev.RevealedSantees))
	for _, id := range ev.RevealedSantees {
		revealed[id] = true
	}
	for _, p := range ps {
		if p.SantaID != "" && !revealed[p.ID] {
			return false
		}
	}
	return true
}

func unlockedEvent(s *Server, ctx context.Context, c *call) (models.Event, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err == nil && !unlocked(ev) {
		err = errVideosLocked
	}
	return ev, err
}

func startSupercut(s *Server, ctx context.Context, c *call) (Response, error) {
	if s.Supercuts == nil {
		return Response{}, errSupercutDisabled
	}
	var in struct {
		Order []string `json:"order"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ev, err := unlockedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	if ev.ParticipantCount > models.MaxSupercutGuests {
		return Response{}, errTooManyGuests
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	if !allRevealed(ev, ps) {
		return Response{}, errRevealNotDone
	}
	rank, err := supercutOrder(ps, in.Order)
	if err != nil {
		return Response{}, err
	}
	vs, err := s.Store.ListVideos(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	sc := planSupercut(ps, vs, rank, s.now())
	if len(sc.Busy) > 0 {
		names := make([]string, len(sc.Busy))
		for i, id := range sc.Busy {
			for _, p := range ps {
				if p.ID == id {
					names[i] = p.Name
				}
			}
		}
		return Response{}, errVideosConverting(names)
	}
	if len(sc.Clips) == 0 {
		return Response{}, errNoSupercutClips
	}
	sc.RunID = auth.NewID("cut_")
	sc, err = s.Store.StartSupercut(ctx, ev.ID, sc)
	switch {
	case errors.Is(err, models.ErrSupercutBusy):
		return Response{}, errSupercutBusy
	case errors.Is(err, models.ErrSupercutDone):
		return Response{}, errSupercutDone
	case errors.Is(err, models.ErrSupercutLimit):
		return Response{}, errSupercutLimit
	case err != nil:
		return Response{}, err
	}
	tasks := make([]models.SupercutTask, len(sc.Clips))
	for i, clip := range sc.Clips {
		tasks[i] = models.SupercutTask{V: models.JobVersion, Type: models.SupercutClipTask, EventID: ev.ID, RunID: sc.RunID, N: clip.N}
	}
	if err := s.Supercuts.EnqueueSupercut(ctx, tasks...); err != nil {
		// Clips queued before the error find the build failed and stop.
		if ferr := s.Store.FailSupercut(ctx, ev.ID, sc.RunID, msgSupercutNotQueued, false); ferr != nil {
			s.Log.ErrorContext(ctx, "supercut not queued and not marked failed", "eventId", ev.ID, "runId", sc.RunID, "error", ferr)
		}
		return Response{}, err
	}
	view, err := s.supercutView(ctx, ev, sc, ps)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusAccepted, map[string]any{"supercut": view}), nil
}

func getSupercut(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	sc, err := s.Store.GetSupercut(ctx, ev.ID)
	if errors.Is(err, models.ErrNotFound) {
		return jsonResponse(http.StatusOK, map[string]any{"supercut": nil, "triesLeft": models.MaxSupercutFailures}), nil
	}
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	view, err := s.supercutView(ctx, ev, sc, ps)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"supercut": view, "triesLeft": view.TriesLeft}), nil
}

func (s *Server) supercutView(ctx context.Context, ev models.Event, sc models.Supercut, ps []models.Participant) (models.SupercutView, error) {
	name := make(map[string]string, len(ps))
	for _, p := range ps {
		name[p.ID] = p.Name
	}
	// StartSupercut counts a stuck build as a failed one, so show it as one, with its Try again button.
	if sc.Stuck(s.now()) {
		sc.Status, sc.Error = models.SupercutFailed, msgSupercutStuck
		sc.Failures++
	}
	v := models.SupercutView{
		Status: sc.Status, ClipsTotal: sc.ClipsTotal, ClipsDone: sc.ClipsDone, Error: sc.Error, StartedAt: sc.StartedAt,
		TriesLeft: max(models.MaxSupercutFailures-sc.Failures, 0), Skipped: []models.SupercutSkipView{},
	}
	if sc.Status != models.SupercutFailed {
		v.TriesLeft = 0
	}
	for _, sk := range sc.Skipped {
		v.Skipped = append(v.Skipped, models.SupercutSkipView{
			SantaName: name[sk.SantaID], SanteeName: name[sk.SanteeID], Reason: sk.Reason, YouTubeID: sk.YouTubeID,
		})
	}
	var err error
	v.Ready, err = s.supercutFile(ctx, ev, sc)
	return v, err
}

// supercutFile signs links to the finished supercut, or returns nil if it isn't ready or has expired.
func (s *Server) supercutFile(ctx context.Context, ev models.Event, sc models.Supercut) (*models.SupercutFile, error) {
	expiresAt := sc.ExpiresAt()
	if sc.OutputKey == "" || expiresAt == "" || expiresAt <= s.now().Format(time.RFC3339) {
		return nil, nil
	}
	f := &models.SupercutFile{DurationSec: sc.DurationSec, ReadyAt: sc.ReadyAt, ExpiresAt: expiresAt}
	expires := s.now().Add(playbackTTL)
	var err error
	if f.URL, err = s.Playback.PlaybackURL(ctx, sc.OutputKey, "", expires); err != nil {
		return nil, err
	}
	if f.DownloadURL, err = s.Playback.PlaybackURL(ctx, sc.OutputKey, ev.Name+" Secret Santa supercut.mp4", expires); err != nil {
		return nil, err
	}
	return f, nil
}

// guestSupercut is the finished supercut for the guests' pairs page, or nil.
func (s *Server) guestSupercut(ctx context.Context, ev models.Event) (*models.SupercutFile, error) {
	sc, err := s.Store.GetSupercut(ctx, ev.ID)
	if errors.Is(err, models.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.supercutFile(ctx, ev, sc)
}
