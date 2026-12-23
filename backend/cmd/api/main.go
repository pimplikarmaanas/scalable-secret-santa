package main

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/ssm"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/api"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	s3Client := s3.NewFromConfig(cfg)
	srv := &api.Server{
		Store:  clients.NewDynamoDB(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Queue:  clients.SQS{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
		Google: clients.NewGoogle(mustEnv(log, "GOOGLE_CLIENT_ID")),
		Uploads: clients.S3{
			Client:  s3Client,
			Presign: s3.NewPresignClient(s3Client),
			Bucket:  mustEnv(log, "VIDEO_BUCKET"),
			Now:     time.Now,
		},
		Playback: &clients.CloudFront{
			CDNDomain: mustEnv(log, "VIDEO_CDN_DOMAIN"),
			KeyPairID: mustEnv(log, "VIDEO_KEY_PAIR_ID"),
			SSM:       ssm.NewFromConfig(cfg),
			KeyParam:  mustEnv(log, "VIDEO_SIGNING_KEY_PARAM"),
		},
		SiteURL: mustEnv(log, "SITE_URL"),
		Now:     time.Now,
		Log:     log,
	}
	if url := os.Getenv("SUPERCUT_QUEUE_URL"); url != "" {
		srv.Supercuts = clients.SQS{Client: sqs.NewFromConfig(cfg), URL: url}
	}
	lambda.Start(srv.Handle)
}

func mustEnv(log *slog.Logger, name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Error("missing environment variable", "name", name)
		os.Exit(1)
	}
	return v
}
