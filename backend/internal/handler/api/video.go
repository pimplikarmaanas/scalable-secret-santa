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

const playbackTTL = 6 * time.Hour

func unlocked(ev models.Event) bool { return ev.VideosUnlockedAt != "" }

func (s *Server) withURL(ctx context.Context, v models.Video) (models.Video, error) {
	if v.OutputKey == "" {
		return v, nil
	}
	u, err := s.Playback.PlaybackURL(ctx, v.OutputKey, "", s.now().Add(playbackTTL))
	v.URL = u
	return v, err
}

func (s *Server) pairVideo(ctx context.Context, v models.Video, downloadAs string, expires time.Time) (*models.PairVideo, error) {
	pv := &models.PairVideo{DurationSec: v.DurationSec}
	if v.OutputKey == "" {
		pv.YouTubeID = v.YouTubeID
		return pv, nil
	}
	var err error
	if pv.URL, err = s.Playback.PlaybackURL(ctx, v.OutputKey, "", expires); err != nil {
		return nil, err
	}
	if downloadAs != "" {
		if pv.DownloadURL, err = s.Playback.PlaybackURL(ctx, v.OutputKey, downloadAs, expires); err != nil {
			return nil, err
		}
	}
	return pv, nil
}

func setVideoLink(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	if unlocked(c.event) {
		return Response{}, apiErr(http.StatusConflict, "VIDEOS_UNLOCKED", "the videos are unlocked, so it can't be changed")
	}
	var in struct {
		URL string `json:"url"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	id, ok := models.ParseYouTubeID(in.URL)
	if !ok {
		return Response{}, badRequest("url must be a YouTube video link")
	}
	v := models.Video{
		SantaID: c.me.ID, SanteeID: c.me.SanteeID, UploadID: auth.NewID("yt_"), Status: models.VideoReady,
		YouTubeID: id, UpdatedAt: s.now().Format(time.RFC3339),
	}
	old, err := s.Store.SetVideoLink(ctx, c.event.ID, v)
	if err != nil {
		return Response{}, err
	}
	s.deleteVideoFiles(ctx, old.Files(), false)
	return jsonResponse(http.StatusOK, map[string]any{"video": v}), nil
}

func startVideoUpload(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	if unlocked(c.event) {
		return Response{}, apiErr(http.StatusConflict, "VIDEOS_UNLOCKED", "the videos are unlocked, so new ones can't be added")
	}
	var in struct {
		ContentType string `json:"contentType"`
		Size        int64  `json:"size"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ct := strings.ToLower(strings.TrimSpace(in.ContentType))
	if !models.VideoContentTypes[ct] {
		return Response{}, badRequest("contentType must be video/mp4, video/quicktime or video/webm")
	}
	if in.Size <= 0 || in.Size > models.MaxUploadBytes {
		return Response{}, badRequest(fmt.Sprintf("size must be between 1 byte and %d MB", models.MaxUploadBytes>>20))
	}

	uploadID := auth.NewID("vid_")
	key := models.SourceKey(c.event.ID, c.me.ID, c.me.SanteeID, uploadID)
	up, err := s.Uploads.PresignUpload(ctx, key, ct)
	if err != nil {
		return Response{}, err
	}
	v := models.Video{
		SantaID: c.me.ID, SanteeID: c.me.SanteeID, UploadID: uploadID, Status: models.VideoUploading,
		ContentType: ct, SourceKey: key, UpdatedAt: s.now().Format(time.RFC3339),
	}
	check := models.NewJob(models.JobVideoUploadCheck)
	check.EventID, check.ParticipantID, check.UploadID = c.event.ID, c.me.ID, uploadID
	check.Delay = models.UploadCheckEvery
	if err := s.Queue.Enqueue(ctx, check); err != nil {
		return Response{}, err
	}
	if err := s.Store.StartVideoUpload(ctx, c.event.ID, v); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusCreated, map[string]any{"upload": up, "video": v}), nil
}

func getMyVideo(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	v, err := s.Store.GetVideo(ctx, c.event.ID, c.me.ID, c.me.SanteeID)
	if err != nil {
		return Response{}, err
	}
	if v, err = s.withURL(ctx, v.DropExpired(s.now())); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"video": v}), nil
}

func cancelVideoUpload(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	source, err := s.Store.CancelVideoUpload(ctx, c.event.ID, c.me.ID, c.me.SanteeID)
	if errors.Is(err, models.ErrStaleVideo) {
		return Response{}, apiErr(http.StatusConflict, "CONFLICT", "the upload already arrived, so it can't be cancelled")
	}
	if err != nil {
		return Response{}, err
	}
	if source != "" {
		s.deleteVideoFiles(ctx, []string{source}, false)
	}
	return noContent(), nil
}

func deleteMyVideo(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	if unlocked(c.event) {
		return Response{}, apiErr(http.StatusConflict, "VIDEOS_UNLOCKED", "the videos are unlocked, so it can't be deleted")
	}
	v, err := s.Store.DeleteVideo(ctx, c.event.ID, c.me.ID, c.me.SanteeID)
	if err != nil {
		return Response{}, err
	}
	s.deleteVideoFiles(ctx, v.Files(), false)
	return noContent(), nil
}

func (s *Server) deleteVideoFiles(ctx context.Context, keys []string, mustSucceed bool) error {
	if len(keys) == 0 || s.Uploads == nil {
		return nil
	}
	err := s.Uploads.DeleteObjects(ctx, keys)
	if err != nil && !mustSucceed {
		s.Log.WarnContext(ctx, "could not delete video files", "keys", keys, "error", err)
		return nil
	}
	return err
}

func getReceivedVideo(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SantaID == "" || !unlocked(c.event) {
		return Response{}, models.ErrNotFound
	}
	v, err := s.Store.GetVideo(ctx, c.event.ID, c.me.SantaID, c.me.ID)
	if err != nil {
		return Response{}, err
	}
	if v = v.DropExpired(s.now()); !v.Playable() {
		return Response{}, models.ErrNotFound
	}
	santa, err := s.Store.GetParticipant(ctx, c.event.ID, c.me.SantaID)
	if err != nil {
		return Response{}, err
	}
	out, err := s.pairVideo(ctx, v, downloadName(santa.Name, c.me.Name), s.now().Add(playbackTTL))
	if err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"video": out}), nil
}

func listEventVideos(s *Server, ctx context.Context, c *call) (Response, error) {
	ev, err := ownedEvent(s, ctx, c)
	if err != nil {
		return Response{}, err
	}
	ps, err := s.Store.ListParticipants(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	vs, err := s.Store.ListVideos(ctx, ev.ID)
	if err != nil {
		return Response{}, err
	}
	byID := make(map[string]models.Participant, len(ps))
	for _, p := range ps {
		byID[p.ID] = p
	}
	out := []models.HostVideo{}
	for _, v := range vs {
		santa, ok := byID[v.SantaID]
		if !ok || santa.SanteeID != v.SanteeID {
			continue
		}
		v = v.DropExpired(s.now())
		out = append(out, models.HostVideo{
			SanteeName: byID[v.SanteeID].Name, Status: v.Status, Playable: v.Playable(), Expired: v.Expired,
			YouTube: v.OutputKey == "" && v.YouTubeID != "", DurationSec: v.DurationSec,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SanteeName < out[j].SanteeName })
	return jsonResponse(http.StatusOK, map[string]any{"videos": out}), nil
}
