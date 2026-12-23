package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

const (
	SupercutBuilding = "building"
	SupercutReady    = "ready"
	SupercutFailed   = "failed"
)

const (
	// Events this size or smaller can have a supercut: 30 five-minute clips make about 2.5 h, 2.4 GB.
	MaxSupercutGuests = 30
	// Each try re-encodes every clip, so a supercut that keeps failing stops after this many failures.
	// A finished supercut is final: the videos can't change after the unlock.
	MaxSupercutFailures = 3
	// Matches the video bucket's expiry, counted from when the supercut is written.
	SupercutKeep = VideoKeep
	// A build still "building" after this is assumed lost (its messages went to the DLQ). It counts as a failure, and the host may try again.
	SupercutStaleAfter = 2 * time.Hour
)

const (
	SkipYouTube = "youtube"
	SkipExpired = "expired"
	SkipMissing = "missing"
	SkipFailed  = "failed"
)

var (
	ErrSupercutBusy  = errors.New("a supercut is already being made")
	ErrSupercutDone  = errors.New("the supercut is already made")
	ErrSupercutLimit = fmt.Errorf("the supercut failed %d times, so it can't be tried again", MaxSupercutFailures)
	ErrStaleSupercut = errors.New("supercut build was replaced or already finished")
)

type SupercutClip struct {
	N           int     `json:"n" dynamodbav:"n"`
	SantaID     string  `json:"santaId" dynamodbav:"santaId"`
	SanteeID    string  `json:"santeeId" dynamodbav:"santeeId"`
	Key         string  `json:"key" dynamodbav:"key"`
	DurationSec float64 `json:"durationSec,omitempty" dynamodbav:"durationSec,omitempty"`
}

type SupercutSkip struct {
	SantaID   string `dynamodbav:"santaId"`
	SanteeID  string `dynamodbav:"santeeId"`
	Reason    string `dynamodbav:"reason"`
	YouTubeID string `dynamodbav:"youtubeId,omitempty"`
}

type Supercut struct {
	RunID      string         `dynamodbav:"runId"`
	Status     string         `dynamodbav:"status"`
	ClipsTotal int            `dynamodbav:"clipsTotal"`
	ClipsDone  int            `dynamodbav:"clipsDone"`
	DoneClips  []int          `dynamodbav:"doneClips,numberset,omitempty"`
	Clips      []SupercutClip `dynamodbav:"clips"`
	Skipped    []SupercutSkip `dynamodbav:"skipped"`
	Failures   int            `dynamodbav:"failures"`
	Error      string         `dynamodbav:"error,omitempty"`
	StartedAt  string         `dynamodbav:"startedAt"`

	// Set once the supercut is ready.
	OutputKey   string  `dynamodbav:"outputKey,omitempty"`
	ReadyAt     string  `dynamodbav:"readyAt,omitempty"`
	DurationSec float64 `dynamodbav:"durationSec,omitempty"`

	TTL int64 `dynamodbav:"ttl,omitempty"`

	// Busy is planning only, never stored: santees whose video is still uploading or converting.
	Busy []string `json:"-" dynamodbav:"-"`
}

// Stuck reports a build that has been running too long to still finish.
func (s Supercut) Stuck(now time.Time) bool {
	return s.Status == SupercutBuilding && s.StartedAt < now.Add(-SupercutStaleAfter).UTC().Format(time.RFC3339)
}

func (s Supercut) ExpiresAt() string {
	at, err := time.Parse(time.RFC3339, s.ReadyAt)
	if err != nil {
		return ""
	}
	return at.Add(SupercutKeep).UTC().Format(time.RFC3339)
}

type SupercutView struct {
	Status     string             `json:"status"`
	ClipsTotal int                `json:"clipsTotal"`
	ClipsDone  int                `json:"clipsDone"`
	TriesLeft  int                `json:"triesLeft"`
	Error      string             `json:"error,omitempty"`
	StartedAt  string             `json:"startedAt"`
	Skipped    []SupercutSkipView `json:"skipped"`
	Ready      *SupercutFile      `json:"ready,omitempty"`
}

type SupercutSkipView struct {
	SantaName  string `json:"santaName"`
	SanteeName string `json:"santeeName"`
	Reason     string `json:"reason"`
	YouTubeID  string `json:"youtubeId,omitempty"`
}

type SupercutFile struct {
	URL         string  `json:"url"`
	DownloadURL string  `json:"downloadUrl"`
	DurationSec float64 `json:"durationSec,omitempty"`
	ReadyAt     string  `json:"readyAt"`
	ExpiresAt   string  `json:"expiresAt"`
}

const (
	SupercutPrefix     = "supercuts/"
	SupercutPartPrefix = "supercut-parts/"
)

// No participant IDs: the key shows up in playback links.
func SupercutKey(eventID, runID string) string {
	return SupercutPrefix + eventID + "/" + runID + ".mp4"
}

func SupercutPartKey(eventID, runID string, n int) string {
	return SupercutPartPrefix + eventID + "/" + runID + "/" + strconv.Itoa(n) + ".mp4"
}

type SupercutTaskType string

const (
	SupercutClipTask SupercutTaskType = "supercut.clip"
	SupercutJoinTask SupercutTaskType = "supercut.join"
)

// One message on the Supercut queue.
type SupercutTask struct {
	V       int              `json:"v"`
	Type    SupercutTaskType `json:"type"`
	EventID string           `json:"eventId"`
	RunID   string           `json:"runId"`
	N       int              `json:"n,omitempty"`
}

func DecodeSupercutTask(body string) (SupercutTask, error) {
	var t SupercutTask
	if err := json.Unmarshal([]byte(body), &t); err != nil {
		return t, fmt.Errorf("%w: %v", ErrInvalidJob, err)
	}
	if t.V != JobVersion || t.EventID == "" || t.RunID == "" {
		return t, fmt.Errorf("%w: supercut task %+v", ErrInvalidJob, t)
	}
	if t.Type != SupercutClipTask && t.Type != SupercutJoinTask {
		return t, fmt.Errorf("%w: unknown supercut task %q", ErrInvalidJob, t.Type)
	}
	return t, nil
}

func (s Supercut) Clip(n int) (SupercutClip, bool) {
	for _, c := range s.Clips {
		if c.N == n {
			return c, true
		}
	}
	return SupercutClip{}, false
}

func (s Supercut) ClipCounted(n int) bool {
	for _, d := range s.DoneClips {
		if d == n {
			return true
		}
	}
	return false
}

// UsableClips are the clips that weren't skipped while the supercut was made (source gone or unconvertible).
func (s Supercut) UsableClips() []SupercutClip {
	skipped := map[[2]string]bool{}
	for _, sk := range s.Skipped {
		if sk.Reason == SkipMissing || sk.Reason == SkipFailed {
			skipped[[2]string{sk.SantaID, sk.SanteeID}] = true
		}
	}
	var out []SupercutClip
	for _, c := range s.Clips {
		if !skipped[[2]string{c.SantaID, c.SanteeID}] {
			out = append(out, c)
		}
	}
	return out
}
