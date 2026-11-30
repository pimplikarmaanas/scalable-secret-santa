package transcode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// Probe is what ffprobe found in a file.
type Probe struct {
	DurationSec float64
	HasVideo    bool
	// HasAudio is true when there's an audio track ffmpeg can decode;
	// AudioIndex is that track's stream number in the file.
	HasAudio   bool
	AudioIndex int
	// HDR is true for HLG or PQ video (iPhones record HLG by default). It needs
	// tone mapping, or it looks washed out once converted to ordinary H.264.
	// Transfer is the HDR curve: "arib-std-b67" (HLG) or "smpte2084" (PQ).
	HDR      bool
	Transfer string
	// Only logged, to explain slow conversions.
	VideoCodec    string
	Width, Height int
	FPS           float64
}

// FFmpeg runs the ffmpeg and ffprobe binaries (in the Lambda, from the layer at /opt/bin).
type FFmpeg struct {
	FFmpegPath  string
	FFprobePath string
}

func (f FFmpeg) Probe(ctx context.Context, path string) (Probe, error) {
	out, err := run(ctx, f.FFprobePath, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return Probe{}, err
	}
	return parseProbe(out)
}

func (f FFmpeg) Convert(ctx context.Context, in, out string, p Probe, maxSec int) error {
	_, err := run(ctx, f.FFmpegPath, ConvertArgs(in, out, p, maxSec)...)
	return err
}

func run(ctx context.Context, bin string, args ...string) ([]byte, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", bin, err, tail(stderr.String(), 800))
	}
	return stdout.Bytes(), nil
}

// tail keeps the end of ffmpeg's output, where the actual error is.
func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func parseProbe(raw []byte) (Probe, error) {
	var out struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			Index         int    `json:"index"`
			CodecType     string `json:"codec_type"`
			CodecName     string `json:"codec_name"`
			ColorTransfer string `json:"color_transfer"`
			Duration      string `json:"duration"`
			Width         int    `json:"width"`
			Height        int    `json:"height"`
			FrameRate     string `json:"avg_frame_rate"`
			Disposition   struct {
				AttachedPic int `json:"attached_pic"`
			} `json:"disposition"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Probe{}, fmt.Errorf("ffprobe output: %w", err)
	}
	var p Probe
	p.DurationSec, _ = strconv.ParseFloat(out.Format.Duration, 64)
	for _, s := range out.Streams {
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic == 1 {
				continue // cover art, not a video
			}
			if !p.HasVideo {
				p.VideoCodec, p.Width, p.Height, p.FPS = s.CodecName, s.Width, s.Height, parseRate(s.FrameRate)
			}
			p.HasVideo = true
			if !p.HDR && (s.ColorTransfer == "arib-std-b67" || s.ColorTransfer == "smpte2084") {
				p.HDR, p.Transfer = true, s.ColorTransfer
			}
			if p.DurationSec == 0 {
				p.DurationSec, _ = strconv.ParseFloat(s.Duration, 64)
			}
		case "audio":
			// iPhones add a spatial-audio (APAC) track before the normal AAC one.
			// ffmpeg can't decode it and leaves codec_name empty, so take the
			// first track it can decode.
			if !p.HasAudio && s.CodecName != "" && s.CodecName != "none" {
				p.HasAudio, p.AudioIndex = true, s.Index
			}
		}
	}
	return p, nil
}

// parseRate turns ffprobe's "30000/1001" into 29.97. 0 if unknown.
func parseRate(r string) float64 {
	num, den, ok := strings.Cut(r, "/")
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if !ok || err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return math.Round(n/d*100) / 100
}

// Short side of the output, in pixels. 720p looks fine on a TV at a party and
// keeps files around 20 MB a minute.
const shortSide = 720

// maxFPS caps the frame rate. iPhones often record at 60; 30 is plenty for a
// party video and halves the work.
const maxFPS = 30

// ConvertArgs builds the ffmpeg command: H.264 + AAC in an MP4 that starts
// playing before it has fully downloaded, cut to maxSec.
func ConvertArgs(in, out string, p Probe, maxSec int) []string {
	// Shrink first so the short side is at most 720, keeping the aspect ratio,
	// for both landscape and portrait (ffmpeg has already applied phone rotation
	// by the time filters run). Never upscale. -2 keeps the width/height even.
	// Doing this before the HDR steps matters: they work in 32-bit float per
	// pixel, and a 4K frame has 9x the pixels of a 720p one.
	s := strconv.Itoa(shortSide)
	filters := []string{"scale=w='if(gt(iw,ih),-2,min(" + s + ",iw))':h='if(gt(iw,ih),min(" + s + ",ih),-2)'"}
	if p.HDR {
		// HLG/PQ → linear light → BT.709 primaries → tone map → SDR BT.709. The
		// input curve is given explicitly, in case resizing dropped the frame's tags.
		filters = append(filters,
			"zscale=tin="+p.Transfer+":pin=bt2020:min=bt2020nc:t=linear:npl=100", "format=gbrpf32le", "zscale=p=bt709",
			"tonemap=tonemap=hable:desat=0", "zscale=t=bt709:m=bt709:r=tv")
	}
	filters = append(filters, "format=yuv420p")

	args := []string{
		"-hide_banner", "-nostdin", "-y",
		"-i", in,
		"-t", strconv.Itoa(maxSec),
		"-fpsmax", strconv.Itoa(maxFPS),
		"-map", "0:v:0",
	}
	if p.HasAudio {
		args = append(args, "-map", "0:"+strconv.Itoa(p.AudioIndex))
	}
	// veryfast, not superfast: on a real iPhone clip superfast made a file 2.5x
	// bigger and wasn't any quicker (the time goes to decoding and HDR work).
	args = append(args,
		"-vf", strings.Join(filters, ","),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-profile:v", "high",
		"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
	)
	if p.HasAudio {
		args = append(args, "-c:a", "aac", "-b:a", "128k", "-ac", "2")
	}
	return append(args,
		"-movflags", "+faststart",
		"-max_muxing_queue_size", "1024",
		out)
}
