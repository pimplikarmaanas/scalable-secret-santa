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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/api"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	srv := &api.Server{
		Store:  store.New(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Queue:  jobs.Queue{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
		Google: auth.NewGoogleVerifier(mustEnv(log, "GOOGLE_CLIENT_ID")),
		Videos: &video.Service{
			S3:        s3.NewFromConfig(cfg),
			Presign:   s3.NewPresignClient(s3.NewFromConfig(cfg)),
			Bucket:    mustEnv(log, "VIDEO_BUCKET"),
			CDNDomain: mustEnv(log, "VIDEO_CDN_DOMAIN"),
			KeyPairID: mustEnv(log, "VIDEO_KEY_PAIR_ID"),
			SSM:       ssm.NewFromConfig(cfg),
			KeyParam:  mustEnv(log, "VIDEO_SIGNING_KEY_PARAM"),
			Now:       time.Now,
		},
		SiteURL: mustEnv(log, "SITE_URL"),
		Now:     time.Now,
		Log:     log,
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
