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
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/api"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/supercut"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/transcode"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/worker"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to serve the API on")
	endpoint := flag.String("dynamodb", "http://127.0.0.1:8766", "DynamoDB Local endpoint")
	table := flag.String("table", "flockmas-local", "table name (created if missing)")
	mode := flag.String("email", "print", `"print" shows emails here; "ses" really sends them through SES (sandbox: verified addresses only)`)
	from := flag.String("from", "Flockmas <noreply@flockmas.xyz>", "sender for -email ses")
	site := flag.String("site", "https://flockmas.xyz", "site address used in email links")
	ffmpegDir := flag.String("ffmpeg-dir", "", "folder with ffmpeg and ffprobe: runs the real upload, transcode and supercut pipeline (see scripts/dev-video.sh)")
	filesDir := flag.String("files", "/tmp/flockmas-local-bucket", "with -ffmpeg-dir: folder standing in for the S3 bucket")
	publicURL := flag.String("public-url", "", "with -ffmpeg-dir: address browsers use to reach this server (default http://<addr>)")
	clientID := flag.String("google-client-id", "535824273539-uh1d9n3d6ooahf13c269qbvtoia6a48n.apps.googleusercontent.com", "Google OAuth client ID")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx := context.Background()

	db := dynamodb.New(dynamodb.Options{
		Region:       "us-east-2",
		BaseEndpoint: aws.String(*endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	if err := clients.CreateTable(ctx, db, *table); err != nil {
		fail(log, "create table in DynamoDB Local (is scripts/dev.sh running it?)", err)
	}
	st := clients.NewDynamoDB(db, *table)

	var sender models.Sender = printSender{}
	if *mode == "ses" {
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("us-east-2"))
		if err != nil {
			fail(log, "load AWS config (run `aws login`)", err)
		}
		sender = clients.SES{Client: sesv2.NewFromConfig(cfg), From: *from}
	} else if *mode != "print" {
		fail(log, "bad -email", fmt.Errorf("%q: want print or ses", *mode))
	}

	w := &worker.Worker{
		Store: st, Sender: sender, SiteURL: *site, Log: log,
		MinGap: time.Second, Now: time.Now, Sleep: worker.SleepContext,
	}
	queue := inProcessQueue{w, log}
	w.Queue = queue
	srv := &api.Server{
		Store: st, Queue: queue, Google: clients.NewGoogle(*clientID),
		Uploads: localVideos{}, Playback: localVideos{}, SiteURL: *site, Now: time.Now, Log: log,
		Supercuts: printSupercuts{log},
	}

	mux := http.NewServeMux()
	if *ffmpegDir == "" {
		mux.Handle("/", handler(srv, st, true, log))
	} else {
		if *publicURL == "" {
			*publicURL = "http://" + *addr
		}
		bucket := localBucket{dir: *filesDir, publicURL: strings.TrimRight(*publicURL, "/")}
		media := clients.FFmpeg{FFmpegPath: filepath.Join(*ffmpegDir, "ffmpeg"), FFprobePath: filepath.Join(*ffmpegDir, "ffprobe")}
		tr := &transcode.Transcoder{Store: st, Objects: bucket, Media: media, Queue: queue, TmpDir: os.TempDir(), Log: log}
		cuts := &supercutQueue{slot: make(chan struct{}, 5), log: log}
		cuts.w = &supercut.Worker{Store: st, Objects: bucket, Media: media, Queue: cuts, Jobs: queue, TmpDir: os.TempDir(), Log: log}
		srv.Uploads, srv.Playback, srv.Supercuts = bucket, bucket, cuts
		mux.Handle(uploadPath, bucket.uploads(tr, log))
		mux.Handle(filesPath, bucket.files())
		mux.Handle("/", handler(srv, st, false, log))
		log.Info("real video pipeline on", "ffmpeg", *ffmpegDir, "files", *filesDir)
	}

	log.Info("API ready", "url", "http://"+*addr+"/v1/health", "email", *mode, "table", *table)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		fail(log, "serve", err)
	}
}

func fail(log *slog.Logger, what string, err error) {
	log.Error(what, "error", err)
	os.Exit(1)
}

func handler(srv *api.Server, st *clients.DynamoDB, fakeUploads bool, log *slog.Logger) http.Handler {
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
		if fakeUploads && r.Method == http.MethodPost && r.URL.Path == "/v1/me/video/upload" && resp.StatusCode == http.StatusCreated {
			fakeTranscode(r.Context(), st, resp.Body, log)
		}
		for k, v := range resp.Headers {
			rw.Header().Set(k, v)
		}
		rw.WriteHeader(resp.StatusCode)
		io.WriteString(rw, resp.Body)
		log.Info("request", "method", r.Method, "path", r.URL.Path, "status", resp.StatusCode)
	})
}

// fakeTranscode marks a started upload as converted, since locally there is no S3 or transcoder.
// The video gets a made-up MP4 key and a 60 s length, so it can play its part in reveals and supercuts.
func fakeTranscode(ctx context.Context, st *clients.DynamoDB, body string, log *slog.Logger) {
	var out struct {
		Upload models.VideoUpload `json:"upload"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		log.Error("fake transcode: bad upload response", "error", err)
		return
	}
	src, err := models.ParseSourceKey(out.Upload.Fields["key"])
	if err != nil {
		log.Error("fake transcode: bad key", "error", err)
		return
	}
	err = st.UpdateVideo(ctx, src.EventID, src.SantaID, src.SanteeID, src.UploadID, models.VideoUpdate{
		Status: models.VideoReady, OutputKey: models.OutputKey(src.EventID, src.UploadID), DurationSec: 60,
	})
	if err != nil {
		log.Error("fake transcode failed", "error", err)
		return
	}
	log.Info("upload marked converted (local only: no S3 or transcoder)", "uploadId", src.UploadID)
}

// printSupercuts logs the supercut tasks instead of running them: there is no supercut worker yet,
// so a started supercut stays "building" (after 2 hours it counts as stuck and can be started again).
type printSupercuts struct{ log *slog.Logger }

func (q printSupercuts) EnqueueSupercut(_ context.Context, ts ...models.SupercutTask) error {
	for _, t := range ts {
		q.log.Info("supercut task (not run locally)", "type", t.Type, "eventId", t.EventID, "runId", t.RunID, "n", t.N)
	}
	return nil
}

type inProcessQueue struct {
	w   *worker.Worker
	log *slog.Logger
}

func (q inProcessQueue) Enqueue(_ context.Context, js ...models.Job) error {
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

type localVideos struct{}

func (localVideos) PresignUpload(_ context.Context, key, contentType string) (models.VideoUpload, error) {
	return models.VideoUpload{
		URL:       "http://localhost/no-s3-locally",
		Fields:    map[string]string{"key": key, "Content-Type": contentType},
		MaxBytes:  models.MaxUploadBytes,
		ExpiresAt: time.Now().UTC().Add(models.UploadExpiry).Format(time.RFC3339),
	}, nil
}

func (localVideos) DeleteObjects(context.Context, []string) error { return nil }

func (localVideos) PlaybackURL(_ context.Context, key, downloadAs string, _ time.Time) (string, error) {
	u := "http://localhost/no-cloudfront-locally/" + key
	if downloadAs != "" {
		u += "?" + url.Values{clients.DispositionParam: {clients.Attachment(downloadAs)}}.Encode()
	}
	return u, nil
}

type printSender struct{}

func (printSender) Send(_ context.Context, m models.EmailMessage) error {
	fmt.Fprintf(os.Stdout, "\n===== email to %s =====\nSubject: %s\n\n%s=====\n\n", m.To, m.Subject, m.Text)
	return nil
}
