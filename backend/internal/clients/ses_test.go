package clients

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

type fakeSES struct{ in *sesv2.SendEmailInput }

func (f *fakeSES) SendEmail(_ context.Context, in *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	f.in = in
	return &sesv2.SendEmailOutput{}, nil
}

func TestSESSendsThroughTheConfigurationSet(t *testing.T) {
	m := models.EmailMessage{To: "a@example.com", Subject: "s", Text: "t", HTML: "h"}
	f := &fakeSES{}
	if err := (SES{Client: f, From: "Flockmas <noreply@flockmas.xyz>", ConfigurationSet: "events"}).Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if aws.ToString(f.in.ConfigurationSetName) != "events" || f.in.Destination.ToAddresses[0] != "a@example.com" {
		t.Errorf("input = %+v", f.in)
	}
	if err := (SES{Client: f, From: "x@flockmas.xyz"}).Send(context.Background(), m); err != nil || f.in.ConfigurationSetName != nil {
		t.Errorf("no set given, but sent with %v (err %v)", f.in.ConfigurationSetName, err)
	}
}
