package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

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

func TestEnqueueDelays(t *testing.T) {
	f := &fakeSQS{}
	j := New(VideoUploadCheck)
	j.EventID, j.ParticipantID, j.UploadID = "evt_1", "p_1", "vid_1"
	j.Delay = 15 * time.Minute
	if err := (Queue{Client: f, URL: "q"}).Enqueue(context.Background(), j, New(Draw)); err != nil {
		t.Fatal(err)
	}
	if got := f.batches[0][0].DelaySeconds; got != 900 {
		t.Errorf("DelaySeconds = %d, want 900", got)
	}
	if got := f.batches[0][1].DelaySeconds; got != 0 {
		t.Errorf("an undelayed job got DelaySeconds = %d", got)
	}
	if strings.Contains(aws.ToString(f.batches[0][0].MessageBody), "elay") {
		t.Error("the delay leaked into the message body")
	}

	j.Delay = 16 * time.Minute
	if err := (Queue{Client: f, URL: "q"}).Enqueue(context.Background(), j); err == nil {
		t.Error("want an error for a delay SQS can't do")
	}

	// One bad job in the 2nd batch stops the whole call before anything is sent.
	f.batches = nil
	js := make([]Job, 11)
	for i := range js {
		js[i] = New(Draw)
	}
	js[10].Delay = -time.Second
	if err := (Queue{Client: f, URL: "q"}).Enqueue(context.Background(), js...); err == nil || !strings.Contains(err.Error(), "between 0 and") {
		t.Errorf("err = %v", err)
	}
	if len(f.batches) != 0 {
		t.Errorf("sent %d batches before failing", len(f.batches))
	}
}
