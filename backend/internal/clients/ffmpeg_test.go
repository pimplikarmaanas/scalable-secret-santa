package clients

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func TestParseProbePicksADecodableAudioTrack(t *testing.T) {
	raw := `{"streams":[
		{"index":0,"codec_type":"video","codec_name":"hevc","color_transfer":"arib-std-b67"},
		{"index":1,"codec_type":"audio","codec_tag_string":"apac"},
		{"index":2,"codec_type":"audio","codec_name":"aac"},
		{"index":3,"codec_type":"data","codec_tag_string":"mebx"}
	],"format":{"duration":"8.2"}}`
	p, err := parseProbe([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasAudio || p.AudioIndex != 2 {
		t.Fatalf("probe = %+v, want audio stream 2", p)
	}
	args := strings.Join(ConvertArgs("in", "out.mp4", p, 125), " ")
	if !strings.Contains(args, "-map 0:2 ") || strings.Contains(args, "0:1") || strings.Contains(args, "0:a") {
		t.Errorf("args = %s", args)
	}

	p, _ = parseProbe([]byte(`{"streams":[{"index":0,"codec_type":"video","codec_name":"hevc"},{"index":1,"codec_type":"audio"}],"format":{}}`))
	if p.HasAudio {
		t.Errorf("undecodable-only audio counted: %+v", p)
	}
}

func TestParseProbe(t *testing.T) {
	raw := `{"streams":[
		{"codec_type":"video","codec_name":"hevc","color_transfer":"arib-std-b67","duration":"12.5"},
		{"index":1,"codec_type":"audio","codec_name":"aac"},
		{"index":2,"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}}
	],"format":{"duration":"12.533"}}`
	p, err := parseProbe([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !p.HasVideo || !p.HasAudio || !p.HDR || p.Transfer != "arib-std-b67" || p.DurationSec != 12.533 {
		t.Errorf("probe = %+v", p)
	}

	p, _ = parseProbe([]byte(`{"streams":[{"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}},{"codec_type":"audio"}],"format":{}}`))
	if p.HasVideo {
		t.Error("cover art counted as video")
	}
}

func TestConvertArgs(t *testing.T) {
	sdr := strings.Join(ConvertArgs("in", "out.mp4", models.Probe{HasVideo: true, HasAudio: true, AudioIndex: 1}, 125), " ")
	for _, want := range []string{"-t 125", "-c:v libx264", "-c:a aac", "+faststart", "-map 0:v:0 -map 0:1", "format=yuv420p"} {
		if !strings.Contains(sdr, want) {
			t.Errorf("SDR args missing %q: %s", want, sdr)
		}
	}
	if strings.Contains(sdr, "tonemap") {
		t.Error("SDR video was tone mapped")
	}

	if !strings.Contains(sdr, "trunc(min(720,iw)/2)*2") || !strings.Contains(sdr, "trunc(min(720,ih)/2)*2") {
		t.Errorf("an odd short side stays odd, which H.264 rejects: %s", sdr)
	}

	if !strings.Contains(sdr, "-fpsmax 30") {
		t.Errorf("no frame-rate cap: %s", sdr)
	}

	hdr := strings.Join(ConvertArgs("in", "out.mp4", models.Probe{HasVideo: true, HDR: true, Transfer: "smpte2084"}, 125), " ")
	if !strings.Contains(hdr, "tonemap=tonemap=hable") || strings.Contains(hdr, "-c:a") || strings.Count(hdr, "-map") != 1 {
		t.Errorf("HDR, no audio args: %s", hdr)
	}
	if !strings.Contains(hdr, "zscale=tin=smpte2084:") {
		t.Errorf("HDR input curve not given: %s", hdr)
	}
	if strings.Index(hdr, "scale=w=") > strings.Index(hdr, "zscale=tin") {
		t.Errorf("HDR steps run before resizing: %s", hdr)
	}
}

func TestRealFFmpeg(t *testing.T) {
	dir := os.Getenv("FFMPEG_DIR")
	if dir == "" {
		t.Skip("FFMPEG_DIR not set")
	}
	f := FFmpeg{FFmpegPath: filepath.Join(dir, "ffmpeg"), FFprobePath: filepath.Join(dir, "ffprobe")}
	ctx := context.Background()
	tmp := t.TempDir()

	gen := func(name string, args ...string) string {
		t.Helper()
		out := filepath.Join(tmp, name)
		cmd := exec.Command(f.FFmpegPath, append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), out)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make %s: %v\n%s", name, err, b)
		}
		return out
	}

	cases := []struct {
		name         string
		in           string
		wantW, wantH int
		wantHDR      bool
		wantDuration float64
		maxSec       int
	}{
		{
			name: "portrait 1080x1920 60fps HEVC HLG with audio, cut to 3 s",
			in: gen("hdr.mov",
				"-f", "lavfi", "-i", "testsrc2=size=1080x1920:rate=60:duration=5",
				"-f", "lavfi", "-i", "sine=frequency=440:duration=5",
				"-vf", "format=yuv420p10le", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error",
				"-color_primaries", "bt2020", "-color_trc", "arib-std-b67", "-colorspace", "bt2020nc", "-tag:v", "hvc1",
				"-c:a", "aac", "-shortest"),
			wantW: 720, wantH: 1280, wantHDR: true, wantDuration: 3, maxSec: 3,
		},
		{
			name: "landscape 4K VP9 webm without audio",
			in: gen("wide.webm",
				"-f", "lavfi", "-i", "testsrc2=size=3840x2160:rate=24:duration=2",
				"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8"),
			wantW: 1280, wantH: 720, wantDuration: 2, maxSec: 125,
		},
		{
			name: "small 640x360 is not upscaled",
			in: gen("small.mp4",
				"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=30:duration=2", "-c:v", "libx264", "-preset", "ultrafast"),
			wantW: 640, wantH: 360, wantDuration: 2, maxSec: 125,
		},
		{
			name: "odd 1001x563 screen recording",
			in: gen("odd.webm",
				"-f", "lavfi", "-i", "testsrc2=size=1001x563:rate=30:duration=2",
				"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8"),
			wantW: 1000, wantH: 562, wantDuration: 2, maxSec: 125,
		},
		{
			name: "odd portrait 563x1001",
			in: gen("odd-portrait.webm",
				"-f", "lavfi", "-i", "testsrc2=size=563x1001:rate=30:duration=2",
				"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8"),
			wantW: 562, wantH: 1000, wantDuration: 2, maxSec: 125,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, err := f.Probe(ctx, tc.in)
			if err != nil {
				t.Fatal(err)
			}
			if !p.HasVideo || p.HDR != tc.wantHDR {
				t.Fatalf("probe = %+v", p)
			}
			out := filepath.Join(tmp, tc.name+".mp4")
			if err := f.Convert(ctx, tc.in, out, p, tc.maxSec); err != nil {
				t.Fatal(err)
			}
			b, err := run(ctx, f.FFprobePath, "-v", "error", "-select_streams", "v:0",
				"-show_entries", "stream=codec_name,width,height,pix_fmt,color_transfer,r_frame_rate:format=duration", "-of", "default=nw=1", out)
			if err != nil {
				t.Fatal(err)
			}
			info := string(b)
			for _, want := range []string{
				"codec_name=h264", "pix_fmt=yuv420p",
				"width=" + strconv.Itoa(tc.wantW), "height=" + strconv.Itoa(tc.wantH),
			} {
				if !strings.Contains(info, want) {
					t.Errorf("output missing %s:\n%s", want, info)
				}
			}
			if !strings.Contains(info, "r_frame_rate=30/1") && !strings.Contains(info, "r_frame_rate=24/1") {
				t.Errorf("frame rate not capped at 30:\n%s", info)
			}
			op, _ := f.Probe(ctx, out)
			if d := op.DurationSec - tc.wantDuration; d < -0.2 || d > 0.2 {
				t.Errorf("duration = %.2f, want %.0f", op.DurationSec, tc.wantDuration)
			}
		})
	}
}

func TestParseRate(t *testing.T) {
	for in, want := range map[string]float64{"30/1": 30, "30000/1001": 29.97, "60/1": 60, "0/0": 0, "": 0, "x/1": 0} {
		if got := parseRate(in); got != want {
			t.Errorf("parseRate(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestParseProbeReadsTheVideoDetails(t *testing.T) {
	p, err := parseProbe([]byte(`{"format":{"duration":"101.7"},"streams":[
		{"index":0,"codec_type":"video","codec_name":"hevc","width":1080,"height":1920,"avg_frame_rate":"60/1","color_transfer":"arib-std-b67"},
		{"index":1,"codec_type":"video","codec_name":"mjpeg","width":320,"height":240,"disposition":{"attached_pic":1}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.VideoCodec != "hevc" || p.Width != 1080 || p.Height != 1920 || p.FPS != 60 {
		t.Errorf("got %+v", p)
	}
}

func TestRealSupercutParts(t *testing.T) {
	dir := os.Getenv("FFMPEG_DIR")
	if dir == "" {
		t.Skip("FFMPEG_DIR not set")
	}
	f := FFmpeg{FFmpegPath: filepath.Join(dir, "ffmpeg"), FFprobePath: filepath.Join(dir, "ffprobe")}
	ctx := context.Background()
	tmp := t.TempDir()
	gen := func(name string, args ...string) string {
		t.Helper()
		out := filepath.Join(tmp, name)
		cmd := exec.Command(f.FFmpegPath, append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), out)...)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make %s: %v\n%s", name, err, b)
		}
		return out
	}
	// Shaped like transcode output: H.264/AAC, 720 px short side, up to 30 fps (but test 60 too).
	sources := []string{
		gen("landscape.mp4", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=30:duration=4",
			"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=4", "-c:v", "libx264", "-c:a", "aac"),
		gen("portrait.mp4", "-f", "lavfi", "-i", "testsrc2=size=720x1280:rate=60:duration=3",
			"-f", "lavfi", "-i", "sine=frequency=660:sample_rate=48000:duration=3", "-ac", "1", "-c:v", "libx264", "-c:a", "aac"),
		gen("silent.mp4", "-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24:duration=2", "-c:v", "libx264"),
		gen("square.mp4", "-f", "lavfi", "-i", "testsrc2=size=720x720:rate=25:duration=2",
			"-f", "lavfi", "-i", "sine=frequency=550:duration=2", "-c:v", "libx264", "-c:a", "aac"),
	}
	var parts []string
	var total float64
	for i, src := range sources {
		p, err := f.Probe(ctx, src)
		if err != nil {
			t.Fatal(err)
		}
		part := filepath.Join(tmp, fmt.Sprintf("part-%d.mp4", i))
		if err := f.NormalizeClip(ctx, src, part, p); err != nil {
			t.Fatalf("%s: %v", filepath.Base(src), err)
		}
		got, err := f.Probe(ctx, part)
		if err != nil {
			t.Fatal(err)
		}
		if got.Width != partW || got.Height != partH || got.FPS != partFPS || !got.HasAudio || got.VideoCodec != "h264" {
			t.Errorf("%s part = %+v, want %dx%d at %d fps with audio", filepath.Base(src), got, partW, partH, partFPS)
		}
		if math.Abs(got.DurationSec-p.DurationSec) > 0.1 {
			t.Errorf("%s part lasts %.2f s, source %.2f s", filepath.Base(src), got.DurationSec, p.DurationSec)
		}
		parts = append(parts, part)
		total += got.DurationSec
	}

	out := filepath.Join(tmp, "supercut.mp4")
	if err := f.Join(ctx, parts, out); err != nil {
		t.Fatal(err)
	}
	got, err := f.Probe(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != partW || got.Height != partH || !got.HasAudio || math.Abs(got.DurationSec-total) > 0.2 {
		t.Errorf("supercut = %+v, want %.1f s at %dx%d with audio", got, total, partW, partH)
	}
	if b, err := exec.Command(f.FFmpegPath, "-v", "error", "-i", out, "-f", "null", "-").CombinedOutput(); err != nil || len(b) > 0 {
		t.Errorf("supercut doesn't decode cleanly: %v\n%s", err, b)
	}
	if head, _ := os.ReadFile(out); !strings.Contains(string(head[:min(len(head), 64)]), "ftyp") || !bytes.Contains(head[:min(len(head), 1<<20)], []byte("moov")) {
		t.Error("supercut index isn't at the front (no faststart)")
	}
}
