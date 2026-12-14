package models

import (
	"testing"
)

func TestKeys(t *testing.T) {
	src := SourceKey("evt_1", "p_a", "p_b", "vid_1")
	if src != "uploads/evt_1/p_a/p_b/vid_1" {
		t.Errorf("SourceKey = %q", src)
	}
	if out := OutputKey("evt_1", "vid_1"); out != "videos/evt_1/vid_1.mp4" {
		t.Errorf("OutputKey = %q", out)
	}
	got, err := ParseSourceKey(src)
	if err != nil || got != (VideoSource{"evt_1", "p_a", "p_b", "vid_1"}) {
		t.Errorf("ParseSourceKey = %+v, %v", got, err)
	}
	for _, bad := range []string{"videos/evt_1/p_a/p_b/vid_1", "uploads/evt_1/p_a/vid_1", "uploads/evt_1//p_b/vid_1", "uploads/a/b/c/d/e"} {
		if _, err := ParseSourceKey(bad); err == nil {
			t.Errorf("ParseSourceKey(%q) accepted", bad)
		}
	}
}

func TestParseYouTubeID(t *testing.T) {
	for _, in := range []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com/watch?feature=share&v=dQw4w9WgXcQ&t=10",
		"  youtu.be/dQw4w9WgXcQ?si=abc ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ",
		"https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ?feature=share",
	} {
		if id, ok := ParseYouTubeID(in); !ok || id != "dQw4w9WgXcQ" {
			t.Errorf("ParseYouTubeID(%q) = %q, %v", in, id, ok)
		}
	}
	for _, bad := range []string{
		"", "dQw4w9WgXcQ", "https://vimeo.com/123456789", "https://www.youtube.com/watch?v=short",
		"https://www.youtube.com/@channel", "https://evil.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com.evil.com/watch?v=dQw4w9WgXcQ", "javascript:alert(1)//youtu.be/dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ\"><script>",
	} {
		if id, ok := ParseYouTubeID(bad); ok {
			t.Errorf("ParseYouTubeID(%q) accepted as %q", bad, id)
		}
	}
}
