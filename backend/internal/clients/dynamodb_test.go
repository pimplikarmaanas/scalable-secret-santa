package clients_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/clients"
	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func localStore(t *testing.T) *clients.DynamoDB {
	t.Helper()
	endpoint := os.Getenv("DYNAMODB_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_ENDPOINT not set; run scripts/test-dynamodb.sh")
	}
	db := dynamodb.New(dynamodb.Options{
		Region:       "us-east-2",
		BaseEndpoint: aws.String(endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	table := fmt.Sprintf("test-%d", time.Now().UnixNano())
	if err := clients.CreateTable(context.Background(), db, table); err != nil {
		t.Fatalf("create table in DynamoDB Local: %v", err)
	}
	t.Cleanup(func() { db.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)}) })
	return clients.NewDynamoDB(db, table)
}

func upload(id string) models.Video {
	return models.Video{
		SantaID: "p_alice", SanteeID: "p_bob", UploadID: id, Status: models.VideoUploading,
		ContentType: "video/mp4", SourceKey: "uploads/" + id, UpdatedAt: "2026-11-23T00:00:00Z",
	}
}

func TestVideoLifecycle(t *testing.T) {
	st, ctx := localStore(t), context.Background()
	const ev = "evt_1"

	if _, err := st.GetVideo(ctx, ev, "p_alice", "p_bob"); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("GetVideo before upload: %v, want ErrNotFound", err)
	}
	if err := st.StartVideoUpload(ctx, ev, upload("vid_1")); err != nil {
		t.Fatal(err)
	}
	if err := st.UpdateVideo(ctx, ev, "p_alice", "p_bob", "vid_1", models.VideoUpdate{
		Status: models.VideoReady, OutputKey: "videos/vid_1.mp4", DurationSec: 42.25,
	}); err != nil {
		t.Fatal(err)
	}
	v, err := st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if err != nil {
		t.Fatal(err)
	}
	if v.Status != models.VideoReady || v.OutputKey != "videos/vid_1.mp4" || v.DurationSec < 42 {
		t.Fatalf("after ready: %+v", v)
	}

	if err := st.StartVideoUpload(ctx, ev, upload("vid_2")); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if v.UploadID != "vid_2" || v.Status != models.VideoUploading || v.OutputKey != "videos/vid_1.mp4" || !v.Playable() {
		t.Fatalf("after re-upload: %+v", v)
	}

	err = st.UpdateVideo(ctx, ev, "p_alice", "p_bob", "vid_1", models.VideoUpdate{Status: models.VideoFailed, Error: "x"})
	if !errors.Is(err, models.ErrStaleVideo) {
		t.Fatalf("stale update: %v, want ErrStaleVideo", err)
	}

	if err := st.UpdateVideo(ctx, ev, "p_alice", "p_bob", "vid_2", models.VideoUpdate{Status: models.VideoFailed, Error: "not a video"}); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if v.Status != models.VideoFailed || v.Error != "not a video" || v.OutputKey != "videos/vid_1.mp4" || v.DurationSec < 42 {
		t.Fatalf("after failed re-upload: %+v", v)
	}

	if err := st.StartVideoUpload(ctx, ev, upload("vid_3")); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if v.Error != "" {
		t.Fatalf("new attempt kept the old error: %+v", v)
	}
	if err := st.UpdateVideo(ctx, ev, "p_alice", "p_bob", "vid_3", models.VideoUpdate{
		Status: models.VideoReady, OutputKey: "videos/vid_3.mp4", DurationSec: 90,
	}); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if v.Status != models.VideoReady || v.OutputKey != "videos/vid_3.mp4" || v.PreviousKey != "videos/vid_1.mp4" || v.DurationSec != 90 {
		t.Fatalf("after successful re-upload: %+v", v)
	}
	if err := st.UpdateVideo(ctx, ev, "p_alice", "p_bob", "vid_3", models.VideoUpdate{Status: models.VideoReady, ClearPrevious: true}); err != nil {
		t.Fatal(err)
	}
	v, _ = st.GetVideo(ctx, ev, "p_alice", "p_bob")
	if v.PreviousKey != "" || v.OutputKey != "videos/vid_3.mp4" {
		t.Fatalf("after clearing previous: %+v", v)
	}

	if err := st.UpdateVideo(ctx, ev, "p_x", "p_y", "vid_9", models.VideoUpdate{Status: models.VideoReady}); !errors.Is(err, models.ErrStaleVideo) {
		t.Fatalf("missing item: %v, want ErrStaleVideo", err)
	}

	other := upload("vid_4")
	other.SantaID, other.SanteeID = "p_bob", "p_carol"
	if err := st.StartVideoUpload(ctx, ev, other); err != nil {
		t.Fatal(err)
	}
	vs, err := st.ListVideos(ctx, ev)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 {
		t.Fatalf("ListVideos = %d items, want 2", len(vs))
	}
}
