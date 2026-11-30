package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type FFmpeg struct {
	FFmpegPath  string
	FFprobePath string
}

func (f FFmpeg) Probe(ctx context.Context, path string) (models.Probe, error) {
	out, err := run(ctx, f.FFprobePath, "-v", "error", "-print_format", "json", "-show_format", "-show_streams", path)
	if err != nil {
		return models.Probe{}, err
	}
	return parseProbe(out)
}

func (f FFmpeg) Convert(ctx context.Context, in, out string, p models.Probe, maxSec int) error {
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

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func parseProbe(raw []byte) (models.Probe, error) {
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
		return models.Probe{}, fmt.Errorf("ffprobe output: %w", err)
	}
	var p models.Probe
	p.DurationSec, _ = strconv.ParseFloat(out.Format.Duration, 64)
	for _, s := range out.Streams {
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic == 1 {
				continue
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
			if !p.HasAudio && s.CodecName != "" && s.CodecName != "none" {
				// iPhones add a spatial-audio (APAC) track ffmpeg can't decode; use the first decodable one.
				p.HasAudio, p.AudioIndex = true, s.Index
			}
		}
	}
	return p, nil
}

func parseRate(r string) float64 {
	num, den, ok := strings.Cut(r, "/")
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if !ok || err1 != nil || err2 != nil || d == 0 {
		return 0
	}
	return math.Round(n/d*100) / 100
}

const shortSide = 720

const maxFPS = 30

func ConvertArgs(in, out string, p models.Probe, maxSec int) []string {
	s := strconv.Itoa(shortSide)
	// Resize before the HDR filters: they work in 32-bit float per pixel.
	filters := []string{"scale=w='if(gt(iw,ih),-2,min(" + s + ",iw))':h='if(gt(iw,ih),min(" + s + ",ih),-2)'"}
	if p.HDR {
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
	args = append(args,
		"-vf", strings.Join(filters, ","),
		// superfast was no quicker on real iPhone clips and made files 2.5x bigger.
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
