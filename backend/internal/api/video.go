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
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
)

// Videos are a surprise. Before the party each santa sees only their own.
// At the party the host reveals the pairs one at a time, each with its video
// (party.go). Only when the host unlocks the videos can guests see them all.

// playbackTTL is how long a signed playback link works: long enough for a party.
const playbackTTL = 6 * time.Hour

type VideoService interface {
	PresignUpload(ctx context.Context, key, contentType string) (video.Upload, error)
	// PlaybackURL signs a link to key. A downloadAs filename makes it a download.
	PlaybackURL(ctx context.Context, key, downloadAs string, expires time.Time) (string, error)
	// DeleteObjects deletes video files, for a deleted event.
	DeleteObjects(ctx context.Context, keys []string) error
}

// unlocked is true once the host has unlocked the videos. Nothing unlocks by date.
func unlocked(ev models.Event) bool { return ev.VideosUnlockedAt != "" }

// withURL fills in a playback link if there is an MP4 to play. A re-upload in
// progress doesn't stop the earlier MP4 from playing.
func (s *Server) withURL(ctx context.Context, v models.Video) (models.Video, error) {
	if !v.Playable() {
		return v, nil
	}
	u, err := s.Videos.PlaybackURL(ctx, v.OutputKey, "", s.now().Add(playbackTTL))
	v.URL = u
	return v, err
}

func startVideoUpload(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	var in struct {
		ContentType string `json:"contentType"`
		Size        int64  `json:"size"`
	}
	if err := decode(c.req, &in); err != nil {
		return Response{}, err
	}
	ct := strings.ToLower(strings.TrimSpace(in.ContentType))
	if !video.ContentTypes[ct] {
		return Response{}, badRequest("contentType must be video/mp4, video/quicktime or video/webm")
	}
	if in.Size <= 0 || in.Size > video.MaxUploadBytes {
		return Response{}, badRequest(fmt.Sprintf("size must be between 1 byte and %d MB", video.MaxUploadBytes>>20))
	}

	uploadID := auth.NewID("vid_")
	key := video.SourceKey(c.event.ID, c.me.ID, c.me.SanteeID, uploadID)
	up, err := s.Videos.PresignUpload(ctx, key, ct)
	if err != nil {
		return Response{}, err
	}
	v := models.Video{
		SantaID: c.me.ID, SanteeID: c.me.SanteeID, UploadID: uploadID, Status: models.VideoUploading,
		ContentType: ct, SourceKey: key, UpdatedAt: s.now().Format(time.RFC3339),
	}
	// If the file never arrives (the tab was closed), this check finds out and
	// emails the santa. Queued first: a check for an upload that wasn't saved
	// just finds nothing to do.
	check := jobs.New(jobs.VideoUploadCheck)
	check.EventID, check.ParticipantID, check.UploadID = c.event.ID, c.me.ID, uploadID
	check.Delay = video.UploadCheckEvery
	if err := s.Queue.Enqueue(ctx, check); err != nil {
		return Response{}, err
	}
	if err := s.Store.StartVideoUpload(ctx, c.event.ID, v); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusCreated, map[string]any{"upload": up, "video": v}), nil
}

// getMyVideo is the santa's own video for their current santee.
func getMyVideo(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	v, err := s.Store.GetVideo(ctx, c.event.ID, c.me.ID, c.me.SanteeID)
	if err != nil {
		return Response{}, err
	}
	if v, err = s.withURL(ctx, v); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"video": v}), nil
}

// cancelVideoUpload is the page's Cancel during an upload. Without it the
// server would wait 2 hours for the file and then email the santa that their
// upload didn't finish.
func cancelVideoUpload(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SanteeID == "" {
		return Response{}, errNotAssigned
	}
	source, err := s.Store.CancelVideoUpload(ctx, c.event.ID, c.me.ID, c.me.SanteeID)
	if errors.Is(err, store.ErrStaleVideo) {
		return Response{}, apiErr(http.StatusConflict, "CONFLICT", "the upload already arrived, so it can't be cancelled")
	}
	if err != nil {
		return Response{}, err
	}
	// Whatever part of the file reached S3. The transcoder would also drop it
	// if it arrives later, so a failure here is only logged.
	if source != "" {
		s.deleteVideoFiles(ctx, []string{source}, false)
	}
	return noContent(), nil
}

// deleteMyVideo is the santa changing their mind: their video for their santee
// goes for good, files included, so the reveal shows no video for that pair.
// Only before the unlock: after it, everyone may already have seen or
// downloaded it.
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
	// The record is gone, so nothing plays these any more; a file left behind
	// is only logged (the bucket's lifecycle rule removes it in the end).
	s.deleteVideoFiles(ctx, v.Files(), false)
	return noContent(), nil
}

// deleteVideoFiles deletes these files from the video bucket. When the caller
// can't do anything about a failure (the record is already gone), it's only
// logged and nil returned; with mustSucceed it's returned instead.
func (s *Server) deleteVideoFiles(ctx context.Context, keys []string, mustSucceed bool) error {
	if len(keys) == 0 || s.Videos == nil {
		return nil
	}
	err := s.Videos.DeleteObjects(ctx, keys)
	if err != nil && !mustSucceed {
		s.Log.WarnContext(ctx, "could not delete video files", "keys", keys, "error", err)
		return nil
	}
	return err
}

// getReceivedVideo is the video from the santee's santa. Until the host
// unlocks the videos it is a plain 404, the same as when there is no video, so
// nothing is given away.
func getReceivedVideo(s *Server, ctx context.Context, c *call) (Response, error) {
	if c.me.SantaID == "" || !unlocked(c.event) {
		return Response{}, store.ErrNotFound
	}
	v, err := s.Store.GetVideo(ctx, c.event.ID, c.me.SantaID, c.me.ID)
	if err != nil {
		return Response{}, err
	}
	if !v.Playable() {
		return Response{}, store.ErrNotFound
	}
	santa, err := s.Store.GetParticipant(ctx, c.event.ID, c.me.SantaID)
	if err != nil {
		return Response{}, err
	}
	// The same links as GET /v1/me/pairs: after the unlock the pairs aren't secret.
	expires := s.now().Add(playbackTTL)
	out := pairVideo{DurationSec: v.DurationSec}
	if out.URL, err = s.Videos.PlaybackURL(ctx, v.OutputKey, "", expires); err != nil {
		return Response{}, err
	}
	if out.DownloadURL, err = s.Videos.PlaybackURL(ctx, v.OutputKey, downloadName(santa.Name, c.me.Name), expires); err != nil {
		return Response{}, err
	}
	return jsonResponse(http.StatusOK, map[string]any{"video": out}), nil
}

type hostVideo struct {
	SanteeName string `json:"santeeName"`
	// Status is the latest upload's. A newer upload processing or failed
	// doesn't undo an earlier one that's ready: see Playable.
	Status      string  `json:"status"`
	Playable    bool    `json:"playable"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

// listEventVideos is the host's status board before the party: which santees
// have a video. It has no links and no santa names, so the host (who is often
// a guest too) can't watch ahead or work out the pairs. Videos are played
// through the reveal, and everything opens up with the unlock.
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
	out := []hostVideo{}
	for _, v := range vs {
		santa, ok := byID[v.SantaID]
		if !ok || santa.SanteeID != v.SanteeID {
			continue // not a current pair (pairs are fixed after the draw, so this is only a guard)
		}
		out = append(out, hostVideo{
			SanteeName: byID[v.SanteeID].Name, Status: v.Status, Playable: v.Playable(), DurationSec: v.DurationSec,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SanteeName < out[j].SanteeName })
	return jsonResponse(http.StatusOK, map[string]any{"videos": out}), nil
}
