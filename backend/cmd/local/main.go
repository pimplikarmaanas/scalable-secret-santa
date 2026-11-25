// Command local runs the API on your machine for manual testing: a plain HTTP
// server in front of the same handlers the API Lambda uses, DynamoDB Local
// for storage, and the worker running in-process instead of behind SQS.
// Start it with scripts/dev.sh. It's never deployed.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/api"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/auth"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/email"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/jobs"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/store"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/video"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/worker"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to serve the API on")
	endpoint := flag.String("dynamodb", "http://127.0.0.1:8766", "DynamoDB Local endpoint")
	table := flag.String("table", "flockmas-local", "table name (created if missing)")
	mode := flag.String("email", "print", `"print" shows emails here; "ses" really sends them through SES (sandbox: verified addresses only)`)
	from := flag.String("from", "Flockmas <noreply@flockmas.xyz>", "sender for -email ses")
	site := flag.String("site", "https://flockmas.xyz", "site address used in email links")
	clientID := flag.String("google-client-id", "535824273539-uh1d9n3d6ooahf13c269qbvtoia6a48n.apps.googleusercontent.com", "Google OAuth client ID")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx := context.Background()

	db := dynamodb.New(dynamodb.Options{
		Region:       "us-east-2",
		BaseEndpoint: aws.String(*endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	if err := store.CreateTable(ctx, db, *table); err != nil {
		fail(log, "create table in DynamoDB Local (is scripts/dev.sh running it?)", err)
	}
	st := store.New(db, *table)

	var sender email.Sender = printSender{}
	if *mode == "ses" {
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("us-east-2"))
		if err != nil {
			fail(log, "load AWS config (run `aws login`)", err)
		}
		sender = email.SES{Client: sesv2.NewFromConfig(cfg), From: *from}
	} else if *mode != "print" {
		fail(log, "bad -email", fmt.Errorf("%q: want print or ses", *mode))
	}

	w := &worker.Worker{
		Store: st, Sender: sender, SiteURL: *site, Log: log,
		MinGap: time.Second, Now: time.Now, Sleep: worker.SleepContext,
	}
	queue := inProcessQueue{w, log}
	w.Queue = queue // jobs the worker queues itself, like the next upload check
	srv := &api.Server{
		Store: st, Queue: queue, Google: auth.NewGoogleVerifier(*clientID),
		Videos: localVideos{}, SiteURL: *site, Now: time.Now, Log: log,
	}

	log.Info("API ready", "url", "http://"+*addr+"/v1/health", "email", *mode, "table", *table)
	if err := http.ListenAndServe(*addr, handler(srv, log)); err != nil {
		fail(log, "serve", err)
	}
}

func fail(log *slog.Logger, what string, err error) {
	log.Error(what, "error", err)
	os.Exit(1)
}

// handler turns an HTTP request into the API Gateway event the Lambda gets.
func handler(srv *api.Server, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			http.Error(rw, err.Error(), http.StatusBadRequest)
			return
		}
		var req events.APIGatewayV2HTTPRequest
		req.RequestContext.HTTP.Method = r.Method
		req.RawPath = r.URL.Path
		req.RawQueryString = r.URL.RawQuery
		req.Body = string(body)
		req.Headers = map[string]string{}
		for k, v := range r.Header {
			req.Headers[strings.ToLower(k)] = strings.Join(v, ",")
		}
		if q := r.URL.Query(); len(q) > 0 {
			req.QueryStringParameters = map[string]string{}
			for k := range q {
				req.QueryStringParameters[k] = q.Get(k)
			}
		}

		resp, err := srv.Handle(r.Context(), req)
		if err != nil {
			http.Error(rw, err.Error(), http.StatusInternalServerError)
			return
		}
		for k, v := range resp.Headers {
			rw.Header().Set(k, v)
		}
		rw.WriteHeader(resp.StatusCode)
		io.WriteString(rw, resp.Body)
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", resp.StatusCode)
	})
}

// inProcessQueue hands jobs straight to the worker in the background, the way
// SQS would. There are no retries or dead-letter queue locally: failures are logged.
type inProcessQueue struct {
	w   *worker.Worker
	log *slog.Logger
}

// Enqueue runs each job in the background, after its Delay like SQS would
// (the video upload check waits 15 minutes between looks).
func (q inProcessQueue) Enqueue(_ context.Context, js ...jobs.Job) error {
	for _, j := range js {
		b, err := json.Marshal(j)
		if err != nil {
			return err
		}
		ev := events.SQSEvent{Records: []events.SQSMessage{{MessageId: j.ID, Body: string(b)}}}
		run := func() {
			resp, _ := q.w.Handle(context.Background(), ev)
			for _, f := range resp.BatchItemFailures {
				q.log.Error("job failed (in AWS, SQS would retry it)", "jobId", f.ItemIdentifier)
			}
		}
		if j.Delay > 0 {
			time.AfterFunc(j.Delay, run)
		} else {
			go run()
		}
	}
	return nil
}

// localVideos stands in for S3 and CloudFront: the upload form and playback
// links it returns don't work, but the video routes and their checks do.
type localVideos struct{}

func (localVideos) PresignUpload(_ context.Context, key, contentType string) (video.Upload, error) {
	return video.Upload{
		URL:       "http://localhost/no-s3-locally",
		Fields:    map[string]string{"key": key, "Content-Type": contentType},
		MaxBytes:  video.MaxUploadBytes,
		ExpiresAt: time.Now().UTC().Add(video.UploadExpiry).Format(time.RFC3339),
	}, nil
}

func (localVideos) DeleteObjects(context.Context, []string) error { return nil }

func (localVideos) PlaybackURL(_ context.Context, key, downloadAs string, _ time.Time) (string, error) {
	u := "http://localhost/no-cloudfront-locally/" + key
	if downloadAs != "" {
		u += "?" + url.Values{video.DispositionParam: {video.Attachment(downloadAs)}}.Encode()
	}
	return u, nil
}

type printSender struct{}

func (printSender) Send(_ context.Context, m email.Message) error {
	fmt.Fprintf(os.Stdout, "\n===== email to %s =====\nSubject: %s\n\n%s=====\n\n", m.To, m.Subject, m.Text)
	return nil
}
