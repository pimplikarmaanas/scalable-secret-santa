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
		videos[[2]string{v.SantaID, v.SanteeID}] = v.DropExpired(s.now())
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
			downloadAs := ""
			if withDownload {
				downloadAs = downloadName(santa.Name, santee.Name)
			}
			if pr.Video, err = s.pairVideo(ctx, v, downloadAs, expires); err != nil {
				return nil, err
			}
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

func getReveal(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	var santas []string
	for _, p := range ps {
		if p.SanteeID != "" {
			santas = append(santas, p.ID)
		}
	}
	pairs, err := s.pairs(ctx, ev.ID, santas, false)
	if err != nil {
		return Response{}, err
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].SanteeName < pairs[j].SanteeName })
	revealed := make(map[string]bool, len(ev.RevealedSantees))
	for _, id := range ev.RevealedSantees {
		revealed[id] = true
	}
	santees := make([]models.RevealSantee, len(pairs))
	for i, p := range pairs {
		santees[i] = models.RevealSantee{SanteeID: p.SanteeID, SanteeName: p.SanteeName, Video: p.Video}
		if revealed[p.SanteeID] {
			santees[i].SantaID, santees[i].SantaName = p.SantaID, p.SantaName
		}
	}
	out := map[string]any{"santees": santees}
	if ev.VideosUnlockedAt != "" {
		out["videosUnlockedAt"] = ev.VideosUnlockedAt
	}
	return jsonResponse(http.StatusOK, out), nil
}

func revealSanta(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	santee, err := s.Store.GetParticipant(ctx, ev.ID, c.params["santeeId"])
	if err != nil {
		return Response{}, err
	}
	santa, err := s.Store.GetParticipant(ctx, ev.ID, santee.SantaID)
	if err != nil {
		return Response{}, err
	}
	if err := s.Store.MarkRevealed(ctx, ev.ID, santee.ID); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"santeeId": santee.ID, "santaName": santa.Name}), nil
}

func unlockVideos(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := drawnEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	// Unlocking ends the party flow, so every Secret Santa must be revealed first (a supercut needs it too).
	// Pressing it again after the unlock, to resend emails, still works.
	if !unlocked(ev) && !allRevealed(ev, ps) {
		return Response{}, errRevealNotDone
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
		if !ev.UnlockEmailsPending {
			return jsonResponse(http.StatusOK, map[string]any{"videosUnlockedAt": at, "emailsQueued": 0}), nil
		}
	}
	js := make([]models.Job, len(ps))
	for i, p := range ps {
		js[i] = unlockJob(ev.ID, p.ID)
	}
	if err := s.Queue.Enqueue(ctx, js...); err != nil {
		return Response{}, err
	}
	if err := s.Store.ClearUnlockEmailsPending(ctx, ev.ID); err != nil {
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
	resp := map[string]any{"pairs": out, "videosUnlockedAt": c.event.VideosUnlockedAt}
	sc, err := s.guestSupercut(ctx, c.event)
	if err != nil {
		return Response{}, err
	}
	if sc != nil {
		resp["supercut"] = sc
	}
	return jsonResponse(http.StatusOK, resp), nil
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
