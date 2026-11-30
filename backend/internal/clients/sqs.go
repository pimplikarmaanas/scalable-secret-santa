package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type SQSAPI interface {
	SendMessageBatch(context.Context, *sqs.SendMessageBatchInput, ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error)
}

type SQS struct {
	Client SQSAPI
	URL    string
}

func (q SQS) Enqueue(ctx context.Context, js ...models.Job) error {
	for _, j := range js {
		if j.Delay < 0 || j.Delay > models.MaxJobDelay {
			return fmt.Errorf("job %s: delay %s must be between 0 and %s", j.ID, j.Delay, models.MaxJobDelay)
		}
	}
	for start := 0; start < len(js); start += 10 {
		batch := js[start:min(start+10, len(js))]
		entries := make([]types.SendMessageBatchRequestEntry, len(batch))
		for i, j := range batch {
			body, err := json.Marshal(j)
			if err != nil {
				return err
			}
			entries[i] = types.SendMessageBatchRequestEntry{
				Id: aws.String(strconv.Itoa(i)), MessageBody: aws.String(string(body)),
				DelaySeconds: int32(j.Delay / time.Second),
			}
		}
		out, err := q.Client.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{QueueUrl: aws.String(q.URL), Entries: entries})
		if err != nil {
			return err
		}
		if len(out.Failed) > 0 {
			f := out.Failed[0]
			return fmt.Errorf("sqs rejected %d of %d jobs: %s %s", len(out.Failed), len(batch), aws.ToString(f.Code), aws.ToString(f.Message))
		}
	}
	return nil
}
