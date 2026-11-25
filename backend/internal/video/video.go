// Package video issues upload forms for the video bucket and signed playback
// links through the video CloudFront distribution.
package video

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/cloudfront/sign"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
)

const (
	// MaxUploadBytes covers 2 minutes of 4K at 60 fps from an iPhone (HEVC,
	// about 440 MB a minute). The transcode Lambda's 2 GB /tmp holds it and the MP4.
	MaxUploadBytes = 1 << 30
	// UploadExpiry is how long an upload form can be used to start an upload.
	UploadExpiry = 15 * time.Minute

	// Nothing tells us when a browser gives up on an upload (say, the tab was
	// closed), so the worker looks every UploadCheckEvery. If the file still
	// hasn't arrived UploadGiveUpAfter the upload started, it's marked failed
	// and the santa gets an email. 2 hours covers 1 GB on a slow (2 Mbps) connection.
	UploadCheckEvery  = 15 * time.Minute
	UploadGiveUpAfter = 2 * time.Hour
	MsgUploadNotDone  = "Your upload didn't finish. Open your invite link and try again."
)

// ContentTypes the upload form accepts.
var ContentTypes = map[string]bool{
	"video/mp4":       true,
	"video/quicktime": true,
	"video/webm":      true,
}

// S3 key layout. Originals land under uploads/, which triggers the transcoder;
// converted MP4s go under videos/.
const (
	SourcePrefix = "uploads/"
	OutputPrefix = "videos/"
)

func SourceKey(eventID, santaID, santeeID, uploadID string) string {
	return SourcePrefix + strings.Join([]string{eventID, santaID, santeeID, uploadID}, "/")
}

// OutputKey names a converted MP4. It shows up in playback links, so it holds
// no participant IDs: a host who saw one could otherwise work out the pairs.
func OutputKey(eventID, uploadID string) string {
	return OutputPrefix + eventID + "/" + uploadID + ".mp4"
}

// Source identifies an upload from its S3 key.
type Source struct{ EventID, SantaID, SanteeID, UploadID string }

func ParseSourceKey(key string) (Source, error) {
	rest, ok := strings.CutPrefix(key, SourcePrefix)
	parts := strings.Split(rest, "/")
	if !ok || len(parts) != 4 {
		return Source{}, fmt.Errorf("not an upload key: %q", key)
	}
	for _, p := range parts {
		if p == "" {
			return Source{}, fmt.Errorf("not an upload key: %q", key)
		}
	}
	return Source{parts[0], parts[1], parts[2], parts[3]}, nil
}

// Upload is a presigned POST: the browser sends Fields plus the file (last) as
// multipart/form-data to URL.
type Upload struct {
	URL       string            `json:"url"`
	Fields    map[string]string `json:"fields"`
	MaxBytes  int64             `json:"maxBytes"`
	ExpiresAt string            `json:"expiresAt"`
}

type SSMClient interface {
	GetParameter(context.Context, *ssm.GetParameterInput, ...func(*ssm.Options)) (*ssm.GetParameterOutput, error)
}

// S3Deleter is the one S3 call the API makes directly: deleting an event's videos.
type S3Deleter interface {
	DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

type Service struct {
	S3        S3Deleter
	Presign   *s3.PresignClient
	Bucket    string
	CDNDomain string // e.g. d123.cloudfront.net
	KeyPairID string // CloudFront public key ID
	SSM       SSMClient
	KeyParam  string // SSM SecureString holding the PEM private key
	Now       func() time.Time

	mu     sync.Mutex
	signer *sign.URLSigner
}

// PresignUpload returns a form that can upload one file of contentType to key,
// up to MaxUploadBytes.
func (s *Service) PresignUpload(ctx context.Context, key, contentType string) (Upload, error) {
	req, err := s.Presign.PresignPostObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(s.Bucket),
		Key:    aws.String(key),
	}, func(o *s3.PresignPostOptions) {
		o.Expires = UploadExpiry
		o.Conditions = []any{
			[]any{"content-length-range", 1, MaxUploadBytes},
			map[string]string{"Content-Type": contentType},
		}
	})
	if err != nil {
		return Upload{}, err
	}
	fields := map[string]string{"Content-Type": contentType}
	for k, v := range req.Values {
		fields[k] = v
	}
	return Upload{
		URL: req.URL, Fields: fields, MaxBytes: MaxUploadBytes,
		ExpiresAt: s.Now().UTC().Add(UploadExpiry).Format(time.RFC3339),
	}, nil
}

// DeleteObjects deletes these keys from the video bucket (1,000 per request,
// S3's limit). Keys that don't exist count as deleted.
func (s *Service) DeleteObjects(ctx context.Context, keys []string) error {
	for start := 0; start < len(keys); start += 1000 {
		batch := keys[start:min(start+1000, len(keys))]
		ids := make([]types.ObjectIdentifier, len(batch))
		for i, k := range batch {
			ids[i] = types.ObjectIdentifier{Key: aws.String(k)}
		}
		out, err := s.S3.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: aws.String(s.Bucket),
			Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
		})
		if err != nil {
			return err
		}
		if len(out.Errors) > 0 {
			e := out.Errors[0]
			return fmt.Errorf("delete %s: %s %s (%d failed)", aws.ToString(e.Key), aws.ToString(e.Code), aws.ToString(e.Message), len(out.Errors))
		}
	}
	return nil
}

// PlaybackURL signs a CloudFront link to key that works until expires. With a
// downloadAs filename, the link saves the file under that name instead of
// playing it: S3 sends the Content-Disposition named in the query string
// (CloudFront's cache policy forwards that one parameter).
func (s *Service) PlaybackURL(ctx context.Context, key, downloadAs string, expires time.Time) (string, error) {
	signer, err := s.urlSigner(ctx)
	if err != nil {
		return "", err
	}
	u := url.URL{Scheme: "https", Host: s.CDNDomain, Path: "/" + key}
	if downloadAs != "" {
		u.RawQuery = url.Values{DispositionParam: {Attachment(downloadAs)}}.Encode()
	}
	return signer.Sign(u.String(), expires)
}

// DispositionParam is the S3 query parameter that overrides Content-Disposition.
const DispositionParam = "response-content-disposition"

// Attachment is a Content-Disposition that saves a file as name. Browsers
// that read filename* get the name as is; the plain filename is an ASCII
// stand-in for the rest.
func Attachment(name string) string {
	var ascii, enc strings.Builder
	for _, r := range name {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			ascii.WriteByte('_')
		} else {
			ascii.WriteRune(r)
		}
	}
	for _, b := range []byte(name) {
		if isAttrChar(b) {
			enc.WriteByte(b)
		} else {
			fmt.Fprintf(&enc, "%%%02X", b)
		}
	}
	return `attachment; filename="` + ascii.String() + `"; filename*=UTF-8''` + enc.String()
}

// isAttrChar is RFC 5987's attr-char: bytes that need no %-escape in filename*.
func isAttrChar(b byte) bool {
	switch {
	case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", b) >= 0
}

// urlSigner loads the private key from SSM on first use and keeps it for the
// life of the Lambda. A failed load is retried on the next request.
func (s *Service) urlSigner(ctx context.Context) (*sign.URLSigner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer != nil {
		return s.signer, nil
	}
	out, err := s.SSM.GetParameter(ctx, &ssm.GetParameterInput{Name: aws.String(s.KeyParam), WithDecryption: aws.Bool(true)})
	if err != nil {
		return nil, fmt.Errorf("load video signing key: %w", err)
	}
	key, err := ParsePrivateKey([]byte(aws.ToString(out.Parameter.Value)))
	if err != nil {
		return nil, err
	}
	s.signer = sign.NewURLSigner(s.KeyPairID, key)
	return s.signer, nil
}

// ParsePrivateKey reads an RSA key in PKCS #1 ("RSA PRIVATE KEY") or PKCS #8
// ("PRIVATE KEY") PEM form. OpenSSL 3 writes PKCS #8 by default.
func ParsePrivateKey(pemBytes []byte) (crypto.Signer, error) {
	block, _ := pem.Decode(pemBytes)
	if block == nil {
		return nil, errors.New("video signing key is not PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse video signing key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("video signing key is %T, want RSA", k)
	}
	return rk, nil
}
