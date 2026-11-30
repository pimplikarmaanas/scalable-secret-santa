package video

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

func TestKeys(t *testing.T) {
	src := SourceKey("evt_1", "p_a", "p_b", "vid_1")
	if src != "uploads/evt_1/p_a/p_b/vid_1" {
		t.Errorf("SourceKey = %q", src)
	}
	if out := OutputKey("evt_1", "vid_1"); out != "videos/evt_1/vid_1.mp4" {
		t.Errorf("OutputKey = %q", out)
	}
	got, err := ParseSourceKey(src)
	if err != nil || got != (Source{"evt_1", "p_a", "p_b", "vid_1"}) {
		t.Errorf("ParseSourceKey = %+v, %v", got, err)
	}
	for _, bad := range []string{"videos/evt_1/p_a/p_b/vid_1", "uploads/evt_1/p_a/vid_1", "uploads/evt_1//p_b/vid_1", "uploads/a/b/c/d/e"} {
		if _, err := ParseSourceKey(bad); err == nil {
			t.Errorf("ParseSourceKey(%q) accepted", bad)
		}
	}
}

func TestPresignUploadLimitsSizeTypeAndKey(t *testing.T) {
	client := s3.New(s3.Options{
		Region:      "us-east-2",
		Credentials: credentials.NewStaticCredentialsProvider("AKIDTEST", "secret", ""),
	})
	s := &Service{Presign: s3.NewPresignClient(client), Bucket: "video-bucket", Now: time.Now}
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

type fakeSSM struct {
	value string
	calls int
}

func (f *fakeSSM) GetParameter(_ context.Context, in *ssm.GetParameterInput, _ ...func(*ssm.Options)) (*ssm.GetParameterOutput, error) {
	f.calls++
	if !aws.ToBool(in.WithDecryption) {
		panic("key must be read with decryption")
	}
	return &ssm.GetParameterOutput{Parameter: &ssmtypes.Parameter{Value: aws.String(f.value)}}, nil
}

func TestPlaybackURLIsSignedAndKeyLoadedOnce(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeSSM{value: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))}
	s := &Service{CDNDomain: "d123.cloudfront.net", KeyPairID: "K123", SSM: f, KeyParam: "/k", Now: time.Now}

	for range 2 {
		got, err := s.PlaybackURL(context.Background(), "videos/e/a/b/v.mp4", "", time.Now().Add(time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(got)
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Host != "d123.cloudfront.net" || u.Path != "/videos/e/a/b/v.mp4" || q.Get("Key-Pair-Id") != "K123" || q.Get("Signature") == "" || q.Get("Expires") == "" {
			t.Errorf("signed URL = %s", got)
		}
	}
	if f.calls != 1 {
		t.Errorf("SSM read %d times, want 1", f.calls)
	}

	// A download link carries the filename, inside what's signed.
	got, err := s.PlaybackURL(context.Background(), "videos/e/v.mp4", "Video for Zoë.mp4", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(got)
	if d := u.Query().Get(DispositionParam); d != Attachment("Video for Zoë.mp4") || u.Query().Get("Signature") == "" {
		t.Errorf("download URL = %s", got)
	}
}

func TestAttachment(t *testing.T) {
	for name, want := range map[string]string{
		"Video for Bob.mp4": `attachment; filename="Video for Bob.mp4"; filename*=UTF-8''Video%20for%20Bob.mp4`,
		"Zoë \"Z\".mp4":     `attachment; filename="Zo_ _Z_.mp4"; filename*=UTF-8''Zo%C3%AB%20%22Z%22.mp4`,
	} {
		if got := Attachment(name); got != want {
			t.Errorf("Attachment(%q) = %s, want %s", name, got, want)
		}
	}
}

func TestParsePrivateKeyAcceptsPKCS1(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	p := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	if _, err := ParsePrivateKey(p); err != nil {
		t.Fatal(err)
	}
	if _, err := ParsePrivateKey([]byte("nope")); err == nil {
		t.Error("accepted non-PEM")
	}
}

type fakeS3 struct {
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
	svc := &Service{S3: f, Bucket: "b"}
	if err := svc.DeleteObjects(context.Background(), keys); err != nil {
		t.Fatal(err)
	}
	if len(f.batches) != 3 || len(f.batches[0]) != 1000 || len(f.batches[2]) != 500 {
		t.Errorf("batches of %d, %d, %d; want 1000, 1000, 500", len(f.batches[0]), len(f.batches[1]), len(f.batches[2]))
	}
	f = &fakeS3{failKey: keys[3]}
	svc.S3 = f
	if err := svc.DeleteObjects(context.Background(), keys[:10]); err == nil || !strings.Contains(err.Error(), "AccessDenied") {
		t.Errorf("err = %v, want the S3 error", err)
	}
}
