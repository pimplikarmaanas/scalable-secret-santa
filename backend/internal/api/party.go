package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
)

// At the party the host reveals the pairs one at a time, each with the video
// the santa made. The server hands out one pair per call, so a host who is
// also a guest can't look ahead. Then the host unlocks the videos: from then
// on every guest can see all the pairs, watch and download every video.

var (
	errNotDrawn    = apiErr(http.StatusConflict, "NOT_ASSIGNED", "names haven't been drawn yet")
	errRevealDone  = apiErr(http.StatusConflict, "REVEAL_DONE", "every pair has been revealed")
	errNotUnlocked = apiErr(http.StatusNotFound, "NOT_FOUND", "not found")
)

type pairVideo struct {
	URL         string  `json:"url"`
	DownloadURL string  `json:"downloadUrl,omitempty"`
	DurationSec float64 `json:"durationSec"`
}

type pair struct {
	santaID, santeeID string

	SantaName  string `json:"santaName"`
	SanteeName string `json:"santeeName"`
	// Video is null when the santa has no video that plays.
	Video *pairVideo `json:"video"`
}

// pairs builds the pairs for these santas, in order, from the event's current
// participants and videos. A santa who is gone or has no santee is left out.
// withDownload adds download links.
func (s *Server) pairs(ctx context.Context, eventID string, santas []string, withDownload bool) ([]pair, error) {
	ps, err := s.Store.ListParticipants(ctx, eventID)
	if err != nil {
		return nil, err
	}
	vs, err := s.Store.ListVideos(ctx, eventID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]models.Participant, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}
	videos := make(map[[2]string]models.Video, len(vs))
	for _, v := range vs {
		videos[[2]string{v.SantaID, v.SanteeID}] = v
	}
	expires := s.now().Add(playbackTTL)
	out := []pair{}
	for _, id := range santas {
		santa, ok := byID[id]
		santee, ok2 := byID[santa.SanteeID]
		if !ok || !ok2 {
			continue
		}
		pr := pair{santaID: santa.ID, santeeID: santee.ID, SantaName: santa.Name, SanteeName: santee.Name}
		if v, ok := videos[[2]string{santa.ID, santee.ID}]; ok && v.Playable() {
			pv := &pairVideo{DurationSec: v.DurationSec}
			if pv.URL, err = s.Videos.PlaybackURL(ctx, v.OutputKey, "", expires); err != nil {
				return nil, err
			}
			if withDownload {
				if pv.DownloadURL, err = s.Videos.PlaybackURL(ctx, v.OutputKey, downloadName(santa.Name, santee.Name), expires); err != nil {
					return nil, err
				}
			}
			pr.Video = pv
		}
		out = append(out, pr)
	}
	return out, nil
}

// downloadName is the filename a downloaded video saves as.
func downloadName(santa, santee string) string {
	return "Secret Santa video from " + santa + " to " + santee + ".mp4"
}

// drawnEvent loads the host's event and checks the names have been drawn.
func drawnEvent(s *Server, ctx context.Context, c *call) (models.Event, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err == nil && ev.Status != models.StatusAssigned {
		err = errNotDrawn
	}
	return ev, err
}

// revealNext reveals the next pair. The first call fixes a random order.
func revealNext(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	order, from := ev.RevealOrder, ev.Revealed
	var start []string
	if len(order) == 0 {
		ps, err := s.Store.ListParticipants(ctx, ev.ID)
		if err != nil {
			return Response{}, err
		}
		for _, p := range ps {
			if p.SanteeID != "" {
				start = append(start, p.ID)
			}
		}
		if len(start) == 0 {
			return Response{}, errNotDrawn
		}
		s.rand().Shuffle(len(start), func(i, j int) { start[i], start[j] = start[j], start[i] })
		order, from = start, 0
	}
	if from >= len(order) {
		return Response{}, errRevealDone
	}
	// A double click loses here with a 409 instead of skipping a pair.
	if err := s.Store.AdvanceReveal(ctx, ev.ID, start, from); err != nil {
		return Response{}, err
	}
	shown, err := s.pairs(ctx, ev.ID, order[from:from+1], false)
	if err != nil {
		return Response{}, err
	}
	var next *pair
	if len(shown) == 1 {
		next = &shown[0]
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"revealed": from + 1, "total": len(order), "pair": next,
	}), nil
}

// getReveal is the pairs revealed so far, so the host page can pick up again
// after a refresh.
func getReveal(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	total := len(ev.RevealOrder)
	if total == 0 {
		ps, err := s.Store.ListParticipants(ctx, ev.ID)
		if err != nil {
			return Response{}, err
		}
		for _, p := range ps {
			if p.SanteeID != "" {
				total++
			}
		}
	}
	shown, err := s.pairs(ctx, ev.ID, ev.RevealOrder[:ev.Revealed], false)
	if err != nil {
		return Response{}, err
	}
	out := map[string]any{"revealed": ev.Revealed, "total": total, "pairs": shown}
	if ev.VideosUnlockedAt != "" {
		out["videosUnlockedAt"] = ev.VideosUnlockedAt
	}
	return jsonResponse(http.StatusOK, out), nil
}

// unlockVideos lets every guest see all the pairs and videos, right away, and
// emails them. Pressing it again changes nothing and sends no more emails.
func unlockVideos(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	at := s.now().Format(time.RFC3339)
	first, err := s.Store.UnlockVideos(ctx, ev.ID, at)
	if errors.Is(err, store.ErrEventLocked) {
		return Response{}, errNotDrawn
	}
	if err != nil {
		return Response{}, err
	}
	if !first {
		// Already unlocked: maybe by this host a moment ago, maybe a press whose emails didn't queue.
		if ev, err = s.Store.GetEvent(ctx, ev.ID); err != nil {
			return Response{}, err
		}
		at = ev.VideosUnlockedAt
		if ev.UnlockEmailsQueued {
			return jsonResponse(http.StatusOK, map[string]any{"videosUnlockedAt": at, "emailsQueued": 0}), nil
		}
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	js := make([]jobs.Job, len(ps))
	for i, p := range ps {
		js[i] = unlockJob(ev.ID, p.ID)
	}
	// On failure the videos are unlocked but nobody is told, so say so: the
	// host presses again, and this time it queues the emails.
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return Response{}, err
	}
	if err := s.Store.MarkUnlockEmailsQueued(ctx, ev.ID); err != nil {
		// A later press would queue them again; the fixed job IDs stop a second send.
		s.Log.ErrorContext(ctx, "unlock emails queued but not marked", "eventId", ev.ID, "error", err)
	}
	return jsonResponse(http.StatusOK, map[string]any{"videosUnlockedAt": at, "emailsQueued": len(js)}), nil
}

// unlockJob has a fixed ID per event and person, so if it's ever queued
// twice the worker sends it once (it remembers sent job IDs).
func unlockJob(eventID, participantID string) jobs.Job {
	j := drawJob(jobs.VideosUnlocked, eventID, participantID)
	j.ID = "unlock-" + eventID + "-" + participantID
	return j
}

// allPairs is every pair with its video, sorted by santa, once unlocked.
func (s *Server) allPairs(ctx context.Context, ev models.Event) ([]pair, error) {
	if !unlocked(ev) {
		return nil, errNotUnlocked
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	santas := make([]string, len(ps))
	for i, p := range ps {
		santas[i] = p.ID
	}
	return s.pairs(ctx, ev.ID, santas, true)
}

// guestPair marks the guest's own pairs by ID, so two guests with the same
// name can't be mixed up.
type guestPair struct {
	pair
	Mine  bool `json:"mine"`  // the guest is the santa
	ForMe bool `json:"forMe"` // the guest is the santee
}

// listMyEventPairs is for guests: a plain 404 until the host unlocks the videos.
func listMyEventPairs(s *Server, ctx context.Context, c *call) (Response, error) {
	ps, err := s.allPairs(ctx, c.event)
	if err != nil {
		return Response{}, err
	}
	out := make([]guestPair, len(ps))
	for i, p := range ps {
		out[i] = guestPair{pair: p, Mine: p.santaID == c.me.ID, ForMe: p.santeeID == c.me.ID}
	}
	return jsonResponse(http.StatusOK, map[string]any{"pairs": out, "videosUnlockedAt": c.event.VideosUnlockedAt}), nil
}

// listEventPairs is the host's view of the same list, for a host who isn't a guest.
func listEventPairs(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.allPairs(ctx, ev)
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"pairs": ps, "videosUnlockedAt": ev.VideosUnlockedAt}), nil
}
