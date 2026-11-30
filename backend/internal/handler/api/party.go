package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

var (
	errNotDrawn    = apiErr(http.StatusConflict, "NOT_ASSIGNED", "names haven't been drawn yet")
	errRevealDone  = apiErr(http.StatusConflict, "REVEAL_DONE", "every pair has been revealed")
	errNotUnlocked = apiErr(http.StatusNotFound, "NOT_FOUND", "not found")
)

func (s *Server) pairs(ctx context.Context, eventID string, santas []string, withDownload bool) ([]models.PairView, error) {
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
	out := []models.PairView{}
	for _, id := range santas {
		santa, ok := byID[id]
		santee, ok2 := byID[santa.SanteeID]
		if !ok || !ok2 {
			continue
		}
		pr := models.PairView{SantaID: santa.ID, SanteeID: santee.ID, SantaName: santa.Name, SanteeName: santee.Name}
		if v, ok := videos[[2]string{santa.ID, santee.ID}]; ok && v.Playable() {
			pv := &models.PairVideo{DurationSec: v.DurationSec}
			if pv.URL, err = s.Playback.PlaybackURL(ctx, v.OutputKey, "", expires); err != nil {
				return nil, err
			}
			if withDownload {
				if pv.DownloadURL, err = s.Playback.PlaybackURL(ctx, v.OutputKey, downloadName(santa.Name, santee.Name), expires); err != nil {
					return nil, err
				}
			}
			pr.Video = pv
		}
		out = append(out, pr)
	}
	return out, nil
}

func downloadName(santa, santee string) string {
	return "Secret Santa video from " + santa + " to " + santee + ".mp4"
}

func drawnEvent(s *Server, ctx context.Context, c *call) (models.Event, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err == nil && ev.Status != models.StatusAssigned {
		err = errNotDrawn
	}
	return ev, err
}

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
	if err := s.Store.AdvanceReveal(ctx, ev.ID, start, from); err != nil {
		return Response{}, err
	}
	shown, err := s.pairs(ctx, ev.ID, order[from:from+1], false)
	if err != nil {
		return Response{}, err
	}
	var next *models.PairView
	if len(shown) == 1 {
		next = &shown[0]
	}
	return jsonResponse(http.StatusOK, map[string]any{
		"revealed": from + 1, "total": len(order), "pair": next,
	}), nil
}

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

func unlockVideos(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	at := s.now().Format(time.RFC3339)
	first, err := s.Store.UnlockVideos(ctx, ev.ID, at)
	if errors.Is(err, models.ErrEventLocked) {
		return Response{}, errNotDrawn
	}
	if err != nil {
		return Response{}, err
	}
	if !first {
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
	js := make([]models.Job, len(ps))
	for i, p := range ps {
		js[i] = unlockJob(ev.ID, p.ID)
	}
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return Response{}, err
	}
	if err := s.Store.MarkUnlockEmailsQueued(ctx, ev.ID); err != nil {
		s.Log.ErrorContext(ctx, "unlock emails queued but not marked", "eventId", ev.ID, "error", err)
	}
	return jsonResponse(http.StatusOK, map[string]any{"videosUnlockedAt": at, "emailsQueued": len(js)}), nil
}

func unlockJob(eventID, participantID string) models.Job {
	j := drawJob(models.JobVideosUnlocked, eventID, participantID)
	j.ID = "unlock-" + eventID + "-" + participantID
	return j
}

func (s *Server) allPairs(ctx context.Context, ev models.Event) ([]models.PairView, error) {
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

func listMyEventPairs(s *Server, ctx context.Context, c *call) (Response, error) {
	ps, err := s.allPairs(ctx, c.event)
	if err != nil {
		return Response{}, err
	}
	out := make([]models.GuestPair, len(ps))
	for i, p := range ps {
		out[i] = models.GuestPair{PairView: p, Mine: p.SantaID == c.me.ID, ForMe: p.SanteeID == c.me.ID}
	}
	return jsonResponse(http.StatusOK, map[string]any{"pairs": out, "videosUnlockedAt": c.event.VideosUnlockedAt}), nil
}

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
