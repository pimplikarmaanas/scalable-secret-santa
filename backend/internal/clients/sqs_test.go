package clients

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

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
	js := make([]models.Job, 23)
	for i := range js {
		js[i] = models.NewJob(models.JobDraw)
	}
	if err := (SQS{Client: f, URL: "q"}).Enqueue(context.Background(), js...); err != nil {
		t.Fatal(err)
	}
	if len(f.batches) != 3 || len(f.batches[0]) != 10 || len(f.batches[2]) != 3 {
		t.Fatalf("batch sizes wrong: %d batches", len(f.batches))
	}
}

func TestEnqueueReportsRejectedJobs(t *testing.T) {
	err := (SQS{Client: &fakeSQS{fail: true}, URL: "q"}).Enqueue(context.Background(), models.NewJob(models.JobDraw))
	if err == nil {
		t.Fatal("want error when SQS rejects a job")
	}
}

func TestEnqueueDelays(t *testing.T) {
	f := &fakeSQS{}
	j := models.NewJob(models.JobVideoUploadCheck)
	j.EventID, j.ParticipantID, j.UploadID = "evt_1", "p_1", "vid_1"
	j.Delay = 15 * time.Minute
	if err := (SQS{Client: f, URL: "q"}).Enqueue(context.Background(), j, models.NewJob(models.JobDraw)); err != nil {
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
	if err := (SQS{Client: f, URL: "q"}).Enqueue(context.Background(), j); err == nil {
		t.Error("want an error for a delay SQS can't do")
	}

	f.batches = nil
	js := make([]models.Job, 11)
	for i := range js {
		js[i] = models.NewJob(models.JobDraw)
	}
	js[10].Delay = -time.Second
	if err := (SQS{Client: f, URL: "q"}).Enqueue(context.Background(), js...); err == nil || !strings.Contains(err.Error(), "between 0 and") {
		t.Errorf("err = %v", err)
	}
	if len(f.batches) != 0 {
		t.Errorf("sent %d batches before failing", len(f.batches))
	}
}
