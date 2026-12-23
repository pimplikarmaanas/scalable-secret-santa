package main

import (
	"context"
	"encoding/json"
	"errors"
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

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/supercut"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/handler/transcode"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

// With -ffmpeg-dir the local server runs the real video pipeline: a folder stands in for the S3 bucket, uploads
// are POSTed to this server like a presigned S3 POST, the transcoder converts them, and the supercut worker makes
// supercuts. Videos play from this server.

const (
	uploadPath = "/local-s3/"
	filesPath  = "/local-files/"
	// Like the Lambdas' 15-minute limit, so the workers' time guards behave as in AWS.
	runTimeout = 15 * time.Minute
)

type localBucket struct {
	dir       string
	publicURL string
}

func (b localBucket) path(key string) (string, error) {
	p := filepath.Join(b.dir, filepath.FromSlash(key))
	if !strings.HasPrefix(p, filepath.Clean(b.dir)+string(os.PathSeparator)) {
		return "", fmt.Errorf("bad key %q", key)
	}
	return p, nil
}

func (b localBucket) Download(_ context.Context, key, path string) error {
	src, err := b.path(key)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", models.ErrNotFound, key)
	}
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFile(path, in)
}

func (b localBucket) Upload(_ context.Context, path, key, _ string) error {
	dst, err := b.path(key)
	if err != nil {
		return err
	}
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeFile(dst, in)
}

func writeFile(path string, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (b localBucket) Delete(_ context.Context, key string) error {
	p, err := b.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (b localBucket) DeleteObjects(ctx context.Context, keys []string) error {
	for _, k := range keys {
		if err := b.Delete(ctx, k); err != nil {
			return err
		}
	}
	return nil
}

func (b localBucket) PresignUpload(_ context.Context, key, contentType string) (models.VideoUpload, error) {
	return models.VideoUpload{
		URL:       b.publicURL + uploadPath,
		Fields:    map[string]string{"key": key, "Content-Type": contentType},
		MaxBytes:  models.MaxUploadBytes,
		ExpiresAt: time.Now().UTC().Add(models.UploadExpiry).Format(time.RFC3339),
	}, nil
}

func (b localBucket) PlaybackURL(_ context.Context, key, downloadAs string, _ time.Time) (string, error) {
	u := b.publicURL + filesPath + key
	if downloadAs != "" {
		u += "?" + url.Values{clients.DispositionParam: {clients.Attachment(downloadAs)}}.Encode()
	}
	return u, nil
}

// uploads takes a browser's form POST the way S3 does, saves the file, then runs the transcoder on it,
// as S3's notification to the VideoUploads queue would.
func (b localBucket) uploads(tr *transcode.Transcoder, log *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "*")
			return
		}
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, models.MaxUploadBytes+1<<20)
		mr, err := r.MultipartReader()
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var key string
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			switch part.FormName() {
			case "key":
				v, _ := io.ReadAll(io.LimitReader(part, 1024))
				key = string(v)
			case "file":
				if !strings.HasPrefix(key, models.SourcePrefix) {
					http.Error(w, "the key field must come before the file", http.StatusBadRequest)
					return
				}
				dst, err := b.path(key)
				if err == nil {
					err = writeFile(dst, part)
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
		}
		if key == "" {
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		log.Info("upload saved; converting", "key", key)
		go func() {
			n := events.S3Event{Records: []events.S3EventRecord{{S3: events.S3Entity{Object: events.S3Object{Key: url.QueryEscape(key)}}}}}
			body, _ := json.Marshal(n)
			ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
			defer cancel()
			resp, _ := tr.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: key, Body: string(body)}}})
			if len(resp.BatchItemFailures) > 0 {
				log.Error("transcode failed (in AWS, SQS would retry it)", "key", key)
			}
		}()
	}
}

func (b localBucket) files() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := b.path(strings.TrimPrefix(r.URL.Path, filesPath))
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if d := r.URL.Query().Get(clients.DispositionParam); d != "" {
			w.Header().Set("Content-Disposition", d)
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		http.ServeFile(w, r, p)
	}
}

// supercutQueue runs supercut tasks in this process, at most 5 at once like the Lambda's concurrency limit.
type supercutQueue struct {
	w    *supercut.Worker
	slot chan struct{}
	log  *slog.Logger
}

func (q *supercutQueue) EnqueueSupercut(_ context.Context, ts ...models.SupercutTask) error {
	for _, t := range ts {
		body, err := json.Marshal(t)
		if err != nil {
			return err
		}
		go func() {
			q.slot <- struct{}{}
			defer func() { <-q.slot }()
			ctx, cancel := context.WithTimeout(context.Background(), runTimeout)
			defer cancel()
			resp, _ := q.w.Handle(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: string(t.Type), Body: string(body)}}})
			if len(resp.BatchItemFailures) > 0 {
				q.log.Error("supercut task failed (in AWS, SQS would retry it)", "type", t.Type, "n", t.N)
			}
		}()
	}
	return nil
}
