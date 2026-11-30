package clients

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

func TestPresignUploadLimitsSizeTypeAndKey(t *testing.T) {
	client := s3.New(s3.Options{
		Region:      "us-east-2",
		Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "secret", ""),
	})
	s := S3{Presign: s3.NewPresignClient(client), Bucket: "video-bucket", Now: time.Now}
	up, err := s.PresignUpload(context.Background(), "uploads/e/a/b/v", "video/quicktime")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(up.URL, "video-bucket") {
		t.Errorf("URL = %q", up.URL)
	}
	if up.Fields["key"] != "uploads/e/a/b/v" || up.Fields["Content-Type"] != "video/quicktime" {
		t.Errorf("fields = %v", up.Fields)
	}
	raw, err := base64.StdEncoding.DecodeString(up.Fields["policy"])
	if err != nil {
		t.Fatal(err)
	}
	var policy struct{ Conditions []any }
	if err := json.Unmarshal(raw, &policy); err != nil {
		t.Fatal(err)
	}
	conds, _ := json.Marshal(policy.Conditions)
	for _, want := range []string{`["content-length-range",1,1073741824]`, `{"Content-Type":"video/quicktime"}`, `{"key":"uploads/e/a/b/v"}`} {
		if !strings.Contains(string(conds), want) {
			t.Errorf("policy conditions %s are missing %s", conds, want)
		}
	}
}

type fakeS3 struct {
	S3API
	batches [][]string
	failKey string
}

func (f *fakeS3) DeleteObjects(_ context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	var keys []string
	out := &s3.DeleteObjectsOutput{}
	for _, o := range in.Delete.Objects {
		keys = append(keys, aws.ToString(o.Key))
		if aws.ToString(o.Key) == f.failKey {
			out.Errors = append(out.Errors, s3types.Error{Key: o.Key, Code: aws.String("AccessDenied")})
		}
	}
	f.batches = append(f.batches, keys)
	return out, nil
}

func TestDeleteObjectsBatchesAndReportsFailures(t *testing.T) {
	keys := make([]string, 2500)
	for i := range keys {
		keys[i] = fmt.Sprintf("videos/evt_1/vid_%d.mp4", i)
	}
	f := &fakeS3{}
	svc := S3{Client: f, Bucket: "b"}
	if err := svc.DeleteObjects(context.Background(), keys); err != nil {
		t.Fatal(err)
	}
	if len(f.batches) != 3 || len(f.batches[0]) != 1000 || len(f.batches[2]) != 500 {
		t.Errorf("batches of %d, %d, %d; want 1000, 1000, 500", len(f.batches[0]), len(f.batches[1]), len(f.batches[2]))
	}
	f = &fakeS3{failKey: keys[3]}
	svc.Client = f
	if err := svc.DeleteObjects(context.Background(), keys[:10]); err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Errorf("err = %v, want the S3 error", err)
	}
}
