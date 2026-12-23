package models

type PairVideo struct {
	URL         string  `json:"url,omitempty"`
	YouTubeID   string  `json:"youtubeId,omitempty"`
	DownloadURL string  `json:"downloadUrl,omitempty"`
	DurationSec float64 `json:"durationSec"`
}

type PairView struct {
	SantaID  string `json:"-"`
	SanteeID string `json:"-"`

	SantaName  string     `json:"santaName"`
	SanteeName string     `json:"santeeName"`
	Video      *PairVideo `json:"video"`
}

type RevealSantee struct {
	SanteeID   string `json:"santeeId"`
	SanteeName string `json:"santeeName"`
	// Santa is only filled in once the host has revealed this pair.
	SantaID   string     `json:"santaId,omitempty"`
	SantaName string     `json:"santaName,omitempty"`
	Video     *PairVideo `json:"video"`
}

type GuestPair struct {
	PairView
	Mine  bool `json:"mine"`
	ForMe bool `json:"forMe"`
}

type Pair struct{ SanteeID, SantaID string }

type DrawCommit struct {
	Event      Event
	Pairs      map[string]Pair
	AssignedAt string
}
