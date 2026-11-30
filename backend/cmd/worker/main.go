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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/worker"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Error("load aws config", "error", err)
		os.Exit(1)
	}
	// 2 worker copies x 2000 ms stays under the SES sandbox's 1 email/s.
	gap, err := strconv.Atoi(os.Getenv("SEND_GAP_MS"))
	if err != nil {
		gap = 2000
	}
	w := &worker.Worker{
		Store: clients.NewDynamoDB(dynamodb.NewFromConfig(cfg), mustEnv(log, "TABLE_NAME")),
		Sender: clients.SES{
			Client:           sesv2.NewFromConfig(cfg),
			From:             mustEnv(log, "FROM_ADDRESS"),
			ConfigurationSet: mustEnv(log, "SES_CONFIGURATION_SET"),
		},
		Queue:   clients.SQS{Client: sqs.NewFromConfig(cfg), URL: mustEnv(log, "JOBS_QUEUE_URL")},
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
