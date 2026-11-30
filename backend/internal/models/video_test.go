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
