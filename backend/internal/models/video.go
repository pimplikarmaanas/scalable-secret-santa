package models

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	VideoUploading  = "uploading"
	VideoProcessing = "processing"
	VideoReady      = "ready"
	VideoFailed     = "failed"
)

// VideoKeep matches the video bucket's expiry rule (infra/lib/backend-stack.ts).
const VideoKeep = 180 * 24 * time.Hour

type Video struct {
	SantaID  string `json:"-" dynamodbav:"santaId"`
	SanteeID string `json:"-" dynamodbav:"santeeId"`

	UploadID    string `json:"-" dynamodbav:"uploadId"`
	Status      string `json:"status" dynamodbav:"status"`
	ContentType string `json:"-" dynamodbav:"contentType"`
	SourceKey   string `json:"-" dynamodbav:"sourceKey"`
	Error       string `json:"error,omitempty" dynamodbav:"error,omitempty"`
	UpdatedAt   string `json:"updatedAt" dynamodbav:"updatedAt"`

	OutputKey   string  `json:"-" dynamodbav:"outputKey,omitempty"`
	OutputAt    string  `json:"-" dynamodbav:"outputAt,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty" dynamodbav:"durationSec,omitempty"`
	PreviousKey string  `json:"-" dynamodbav:"previousKey,omitempty"`

	YouTubeID string `json:"youtubeId,omitempty" dynamodbav:"youtubeId,omitempty"`

	URL     string `json:"url,omitempty" dynamodbav:"-"`
	Expired bool   `json:"expired,omitempty" dynamodbav:"-"`
}

func (v Video) Playable() bool { return v.OutputKey != "" || v.YouTubeID != "" }

// DropExpired forgets the converted file once the bucket has deleted it, so the video no longer counts as playable.
func (v Video) DropExpired(now time.Time) Video {
	if v.OutputKey == "" {
		return v
	}
	made := v.OutputAt
	if made == "" { // converted before outputAt was stored
		made = v.UpdatedAt
	}
	if at, err := time.Parse(time.RFC3339, made); err == nil && now.Sub(at) >= VideoKeep {
		v.OutputKey, v.DurationSec, v.Expired = "", 0, true
	}
	return v
}

func (v Video) Files() []string {
	var keys []string
	for _, k := range []string{v.SourceKey, v.OutputKey, v.PreviousKey} {
		if k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}

type HostVideo struct {
	SanteeName  string  `json:"santeeName"`
	Status      string  `json:"status"`
	Playable    bool    `json:"playable"`
	Expired     bool    `json:"expired,omitempty"`
	YouTube     bool    `json:"youtube,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty"`
}

type VideoUpdate struct {
	Status        string
	OutputKey     string
	DurationSec   float64
	Error         string
	ClearPrevious bool
	OnlyIfStatus  string
}

type Probe struct {
	DurationSec   float64
	HasVideo      bool
	HasAudio      bool
	AudioIndex    int
	HDR           bool
	Transfer      string
	VideoCodec    string
	Width, Height int
	FPS           float64
}

const (
	MaxUploadBytes = 1 << 30
	UploadExpiry   = 15 * time.Minute

	UploadCheckEvery  = 15 * time.Minute
	UploadGiveUpAfter = 2 * time.Hour
	MsgUploadNotDone  = "Your upload didn't finish. Open your invite link and try again."
	MsgConvertGaveUp  = "Something went wrong on our side while preparing that video. Please try uploading it again."
)

var VideoContentTypes = map[string]bool{
	"video/mp4":       true,
	"video/quicktime": true,
	"video/webm":      true,
}

const (
	SourcePrefix = "uploads/"
	OutputPrefix = "videos/"
)

func SourceKey(eventID, santaID, santeeID, uploadID string) string {
	return SourcePrefix + strings.Join([]string{eventID, santaID, santeeID, uploadID}, "/")
}

// No participant IDs: the key shows up in playback links.
func OutputKey(eventID, uploadID string) string {
	return OutputPrefix + eventID + "/" + uploadID + ".mp4"
}

type VideoSource struct{ EventID, SantaID, SanteeID, UploadID string }

func ParseSourceKey(key string) (VideoSource, error) {
	rest, ok := strings.CutPrefix(key, SourcePrefix)
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 4 {
		return VideoSource{}, fmt.Errorf("not an upload key: %q", key)
	}
	for _, p := range parts {
		if p == "" {
			return VideoSource{}, fmt.Errorf("not an upload key: %q", key)
		}
	}
	return VideoSource{parts[0], parts[1], parts[2], parts[3]}, nil
}

var youTubeIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func ParseYouTubeID(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var id string
	switch host {
	case "youtu.be":
		id, _, _ = strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	case "youtube.com", "m.youtube.com", "youtube-nocookie.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
			break
		}
		for _, prefix := range []string{"/shorts/", "/embed/", "/live/"} {
			if rest, ok := strings.CutPrefix(u.Path, prefix); ok {
				id, _, _ = strings.Cut(rest, "/")
			}
		}
	}
	if !youTubeIDPattern.MatchString(id) {
		return "", false
	}
	return id, true
}

type VideoUpload struct {
	URL       string            `json:"url"`
	Fields    map[string]string `json:"fields"`
	MaxBytes  int64             `json:"maxBytes"`
	ExpiresAt string            `json:"expiresAt"`
}
