package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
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
	j := New(Invite)
	j.EventID, j.ParticipantID, j.Link = "evt_1", "p_1", "https://flockmas.xyz/join?token=inv_x"
	got, err := Decode(encode(t, j))
	if err != nil {
		t.Fatal(err)
	}
	if got != j {
		t.Errorf("got %+v, want %+v", got, j)
	}
}

func TestDecodeRejectsBadJobs(t *testing.T) {
	ok := New(Draw)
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
		if _, err := Decode(body); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := Decode(encode(t, ok)); err != nil {
		t.Errorf("valid job: %v", err)
	}
}

type fakeSQS struct {
	batches [][]types.SendMessageBatchRequestEntry
	fail    bool
}

func (f *fakeSQS) SendMessageBatch(_ context.Context, in *sqs.SendMessageBatchInput, _ ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error) {
	f.batches = append(f.batches, in.Entries)
	out := &sqs.SendMessageBatchOutput{}
	if f.fail {
		out.Failed = []types.BatchResultErrorEntry{{Id: in.Entries[0].Id, Code: aws.String("X"), Message: aws.String("nope")}}
	}
	return out, nil
}

func TestEnqueueSplitsIntoBatchesOfTen(t *testing.T) {
	f := &fakeSQS{}
	js := make([]Job, 23)
	for i := range js {
		js[i] = New(Draw)
	}
	if err := (Queue{Client: f, URL: "q"}).Enqueue(context.Background(), js...); err != nil {
		t.Fatal(err)
	}
	if len(f.batches) != 3 || len(f.batches[0]) != 10 || len(f.batches[2]) != 3 {
		t.Fatalf("batch sizes wrong: %d batches", len(f.batches))
	}
}

func TestEnqueueReportsRejectedJobs(t *testing.T) {
	err := (Queue{Client: &fakeSQS{fail: true}, URL: "q"}).Enqueue(context.Background(), New(Draw))
	if err == nil {
		t.Fatal("want error when SQS rejects a job")
	}
}
