package models

import (
	"encoding/json"
	"errors"
	"testing"
)

func encode(t *testing.T, j Job) string {
	t.Helper()
	b, err := json.Marshal(j)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestDecodeRoundTrip(t *testing.T) {
	j := NewJob(JobInvite)
	j.EventID, j.ParticipantID, j.Link = "evt_1", "p_1", "https://flockmas.xyz/join?token=inv_x"
	got, err := DecodeJob(encode(t, j))
	if err != nil {
		t.Fatal(err)
	}
	if got != j {
		t.Errorf("got %+v, want %+v", got, j)
	}
}

func TestDecodeRejectsBadJobs(t *testing.T) {
	ok := NewJob(JobDraw)
	ok.EventID, ok.ParticipantID = "evt_1", "p_1"
	bad := map[string]string{
		"not json":         "{",
		"old version":      `{"v":0,"id":"x","type":"email.draw","eventId":"e","participantId":"p"}`,
		"no id":            `{"v":1,"type":"email.draw","eventId":"e","participantId":"p"}`,
		"unknown type":     `{"v":1,"id":"x","type":"email.nope"}`,
		"missing field":    `{"v":1,"id":"x","type":"email.invite","eventId":"e","participantId":"p"}`,
		"bad alert sender": `{"v":1,"id":"x","type":"email.message_alert","eventId":"e","participantId":"p","from":"host"}`,
	}
	for name, body := range bad {
		if _, err := DecodeJob(body); !errors.Is(err, ErrInvalidJob) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := DecodeJob(encode(t, ok)); err != nil {
		t.Errorf("valid job: %v", err)
	}
}
