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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/supercut"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	w := &supercut.Worker{
		Store:   clients.NewDynamoDB(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Objects: clients.S3{Client: s3.NewFromConfig(cfg), Bucket: mustEnv(log, "VIDEO_BUCKET")},
		Media: clients.FFmpeg{
			FFmpegPath:  envOr("FFMPEG_PATH", "/opt/bin/ffmpeg"),
			FFprobePath: envOr("FFPROBE_PATH", "/opt/bin/ffprobe"),
		},
		Queue:  clients.SQS{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "SUPERCUT_QUEUE_URL")},
		Jobs:   clients.SQS{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
		TmpDir: os.TempDir(),
		Log:    log,
	}
	lambda.Start(w.Handle)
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
