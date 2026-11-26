package models

// Video states describe the latest upload attempt. It starts as uploading; the
// transcoder moves it to processing, then ready or failed.
const (
	VideoUploading  = "uploading"
	VideoProcessing = "processing"
	VideoReady      = "ready"
	VideoFailed     = "failed"
)

// Video is what a santa made for their santee. It holds the MP4 that plays now
// (OutputKey) and the latest upload attempt (UploadID, Status, Error)
// separately, so a re-upload that fails or is abandoned never loses the video
// that already works.
type Video struct {
	SantaID  string `json:"-" dynamodbav:"santaId"`
	SanteeID string `json:"-" dynamodbav:"santeeId"`

	// The latest upload attempt.
	UploadID    string `json:"-" dynamodbav:"uploadId"`
	Status      string `json:"status" dynamodbav:"status"`
	ContentType string `json:"-" dynamodbav:"contentType"`
	SourceKey   string `json:"-" dynamodbav:"sourceKey"`
	Error       string `json:"error,omitempty" dynamodbav:"error,omitempty"`
	UpdatedAt   string `json:"updatedAt" dynamodbav:"updatedAt"`

	// The MP4 that plays now, if any. It may come from an earlier upload than UploadID.
	OutputKey   string  `json:"-" dynamodbav:"outputKey,omitempty"`
	DurationSec float64 `json:"durationSec,omitempty" dynamodbav:"durationSec,omitempty"`
	// PreviousKey is the MP4 that OutputKey replaced. The transcoder deletes it.
	PreviousKey string `json:"-" dynamodbav:"previousKey,omitempty"`

	// URL is a short-lived signed link to OutputKey, filled in per request.
	URL string `json:"url,omitempty" dynamodbav:"-"`
}

// Playable is true when there is an MP4 to play, whatever the latest upload is doing.
func (v Video) Playable() bool { return v.OutputKey != "" }

// Files are the S3 keys this video names: the upload, the MP4 that plays, and
// the MP4 that one replaced.
func (v Video) Files() []string {
	var keys []string
	for _, k := range []string{v.SourceKey, v.OutputKey, v.PreviousKey} {
		if k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}
