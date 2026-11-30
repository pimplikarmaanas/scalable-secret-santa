package main

import (
	"context"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sqs"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/email"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	// SEND_GAP_MS spaces out this instance's emails. With 2 instances at most,
	// 2000 ms keeps us at 1 email/s, the SES sandbox limit.
	gap, err := strconv.Atoi(os.Getenv("SEND_GAP_MS"))
	if err != nil {
		gap = 2000
	}
	w := &worker.Worker{
		Store: store.New(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Sender: email.SES{
			Client:           sesv2.NewFromConfig(cfg),
			From:             mustEnv(log, "FROM_ADDRESS"),
			ConfigurationSet: mustEnv(log, "SES_CONFIGURATION_SET"),
		},
		Queue:   jobs.Queue{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
		SiteURL: mustEnv(log, "SITE_URL"),
		Log:     log,
		MinGap:  time.Duration(gap) * time.Millisecond,
		Now:     time.Now,
		Sleep:   worker.SleepContext,
	}
	lambda.Start(w.Handle)
}

func mustEnv(log *slog.Logger, name string) string {
	v := os.Getenv(name)
	if v == "" {
		log.Error("missing environment variable", "name", name)
		os.Exit(1)
	}
	return v
}
