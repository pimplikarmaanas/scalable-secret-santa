package clients

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/url"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	ssmtypes "github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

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
	s := &CloudFront{CDNDomain: "d123.cloudfront.net", KeyPairID: "K123", SSM: f, KeyParam: "/k"}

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
