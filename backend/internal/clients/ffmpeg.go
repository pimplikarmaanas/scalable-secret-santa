package clients

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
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
	// The short side is rounded down to an even number (H.264 needs both even); -2 does the same for the long side.
	short := func(side string) string { return "trunc(min(" + strconv.Itoa(shortSide) + "," + side + ")/2)*2" }
	// Resize before the HDR filters: they work in 32-bit float per pixel.
	filters := []string{"scale=w='if(gt(iw,ih),-2," + short("iw") + ")':h='if(gt(iw,ih)," + short("ih") + ",-2)'"}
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

// Every supercut part has exactly this format, so the join copies them without re-encoding.
const (
	partW, partH = 1280, 720
	partFPS      = 30
	// Caps a part at about 2 Mbps (~80 MB for 5 minutes), so a 30-guest supercut stays near 2.4 GB.
	partMaxRate = "2M"
)

func (f FFmpeg) NormalizeClip(ctx context.Context, in, out string, p models.Probe) error {
	_, err := run(ctx, f.FFmpegPath, ClipArgs(in, out, p)...)
	return err
}

func (f FFmpeg) Join(ctx context.Context, parts []string, out string) error {
	list := out + ".txt"
	var b strings.Builder
	for _, p := range parts {
		b.WriteString("file '" + strings.ReplaceAll(p, "'", `'\''`) + "'\n")
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		return err
	}
	defer os.Remove(list)
	_, err := run(ctx, f.FFmpegPath, JoinArgs(list, out)...)
	return err
}

// ClipArgs converts a clip to a 1280x720, 30 fps part. A clip of another shape (portrait, square) is centered over
// a blurred, enlarged copy of itself instead of black bars. A clip with no sound gets a silent track, since joining
// parts with and without audio fails.
func ClipArgs(in, out string, p models.Probe) []string {
	w, h, fps := strconv.Itoa(partW), strconv.Itoa(partH), strconv.Itoa(partFPS)
	args := []string{"-hide_banner", "-nostdin", "-y", "-i", in}
	if !p.HasAudio {
		args = append(args, "-f", "lavfi", "-i", "anullsrc=r=48000:cl=stereo")
	}
	var video string
	if p.Width*partH == p.Height*partW {
		video = "[0:v:0]fps=" + fps + ",scale=" + w + ":" + h + ",setsar=1,format=yuv420p[v]"
	} else {
		video = "[0:v:0]fps=" + fps + ",split=2[a][b];" +
			"[a]scale=" + w + ":" + h + ":force_original_aspect_ratio=increase,crop=" + w + ":" + h + ",boxblur=20:2[bg];" +
			"[b]scale=" + w + ":" + h + ":force_original_aspect_ratio=decrease[fg];" +
			"[bg][fg]overlay=(W-w)/2:(H-h)/2,setsar=1,format=yuv420p[v]"
	}
	args = append(args, "-filter_complex", video, "-map", "[v]")
	if p.HasAudio {
		args = append(args, "-map", "0:"+strconv.Itoa(p.AudioIndex))
	} else {
		args = append(args, "-map", "1:a", "-shortest")
	}
	return append(args,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", partMaxRate, "-bufsize", "4M",
		"-profile:v", "high", "-level", "4.0",
		// A keyframe every 2 s, so seeking in the supercut lands within 2 s.
		"-g", strconv.Itoa(2*partFPS), "-keyint_min", strconv.Itoa(2*partFPS), "-sc_threshold", "0",
		"-video_track_timescale", "30000",
		"-colorspace", "bt709", "-color_primaries", "bt709", "-color_trc", "bt709",
		"-c:a", "aac", "-b:a", "128k", "-ar", "48000", "-ac", "2",
		"-movflags", "+faststart",
		"-max_muxing_queue_size", "1024",
		out)
}

// JoinArgs joins parts listed in a concat file without re-encoding. faststart puts the index first (rewriting the
// file in place, so the disk needs about 1x its size), which lets browsers start playing at once.
func JoinArgs(list, out string) []string {
	return []string{
		"-hide_banner", "-nostdin", "-y",
		"-f", "concat", "-safe", "0", "-i", list,
		"-c", "copy", "-movflags", "+faststart",
		out,
	}
}
