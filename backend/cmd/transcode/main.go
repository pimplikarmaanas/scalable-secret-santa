// Command transcode is the Lambda that converts uploaded videos to MP4. It
// reads S3 upload notifications from SQS; ffmpeg comes from a Lambda layer.
package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/transcode"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	t := &transcode.Transcoder{
		Store:   store.New(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Objects: transcode.Bucket{Client: s3.NewFromConfig(cfg), Name: mustEnv(log, "VIDEO_BUCKET")},
		Media: transcode.FFmpeg{
			FFmpegPath:  envOr("FFMPEG_PATH", "/opt/bin/ffmpeg"),
			FFprobePath: envOr("FFPROBE_PATH", "/opt/bin/ffprobe"),
		},
		Queue:  jobs.Queue{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
		TmpDir: os.TempDir(),
		Log:    log,
	}
	lambda.Start(t.Handle)
}

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func mustEnv(log *slog.Logger, name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Error("missing environment variable", "name", name)
		os.Exit(1)
	}
	return v
}
