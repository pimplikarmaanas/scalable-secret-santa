package clients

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

	"github.com/aws/aws-sdk-go-v2/feature/cloudfront/sign"
)

type CloudFront struct {
	CDNDomain string
	KeyPairID string
	SSM       SSMAPI
	KeyParam  string

	mu     sync.Mutex
	signer *sign.URLSigner
}

func (s *CloudFront) PlaybackURL(ctx context.Context, key, downloadAs string, expires time.Time) (string, error) {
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

const DispositionParam = "response-content-disposition"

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

func isAttrChar(b byte) bool {
	switch {
	case 'a' <= b && b <= 'z', 'A' <= b && b <= 'Z', '0' <= b && b <= '9':
		return true
	}
	return strings.IndexByte("!#$&+-.^_`|~", b) >= 0
}

func (s *CloudFront) urlSigner(ctx context.Context) (*sign.URLSigner, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.signer != nil {
		return s.signer, nil
	}
	pemText, err := secureParameter(ctx, s.SSM, s.KeyParam)
	if err != nil {
		return nil, fmt.Errorf("load video signing key: %w", err)
	}
	key, err := ParsePrivateKey([]byte(pemText))
	if err != nil {
		return nil, err
	}
	s.signer = sign.NewURLSigner(s.KeyPairID, key)
	return s.signer, nil
}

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
