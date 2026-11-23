package email

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
)

func TestEveryTemplateRenders(t *testing.T) {
	d := Data{
		RecipientName: "Alice", EventName: "Office Party", EventDate: "2026-12-18", Budget: "$25",
		SanteeName: "Bob", FromLabel: "Secret Santa", Link: "https://flockmas.xyz/join?token=inv_x",
		SiteURL: "https://flockmas.xyz",
	}
	for name := range templates {
		m, err := Render(name, "alice@example.com", d)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.To != "alice@example.com" || m.Subject == "" || strings.Contains(m.Subject, "\n") {
			t.Errorf("%s: bad subject or recipient: %+v", name, m)
		}
		if strings.Contains(m.Text, "<no value>") || strings.Contains(m.HTML, "<no value>") {
			t.Errorf("%s: template used a missing field", name)
		}
		if !strings.HasPrefix(m.HTML, "<!doctype html>") {
			t.Errorf("%s: HTML part is missing the layout", name)
		}
	}
}

func TestLinksAndNamesAppear(t *testing.T) {
	m, _ := Render(Invite, "a@example.com", Data{RecipientName: "Alice", EventName: "Party", Link: "https://flockmas.xyz/join?token=inv_abc"})
	if !strings.Contains(m.Text, "https://flockmas.xyz/join?token=inv_abc") || !strings.Contains(m.HTML, "inv_abc") {
		t.Error("invite link missing")
	}
	m, _ = Render(Draw, "a@example.com", Data{RecipientName: "Alice", EventName: "Party", SanteeName: "Bob"})
	if !strings.Contains(m.Text, "Bob") || !strings.Contains(m.HTML, "Bob") {
		t.Error("santee name missing")
	}
}

func TestHTMLIsEscaped(t *testing.T) {
	m, err := Render(Draw, "a@example.com", Data{RecipientName: "<script>x</script>", EventName: "Party", SanteeName: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(m.HTML, "<script>") {
		t.Error("names must be HTML-escaped")
	}
	if !strings.Contains(m.Text, "<script>x</script>") {
		t.Error("plain-text part should keep the name as typed")
	}
}

func TestUnknownTemplate(t *testing.T) {
	if _, err := Render("nope", "a@example.com", Data{}); err == nil {
		t.Error("want error")
	}
}

type fakeSES struct{ in *sesv2.SendEmailInput }

func (f *fakeSES) SendEmail(_ context.Context, in *sesv2.SendEmailInput, _ ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error) {
	f.in = in
	return &sesv2.SendEmailOutput{}, nil
}

func TestSESSendsThroughTheConfigurationSet(t *testing.T) {
	m := Message{To: "a@example.com", Subject: "s", Text: "t", HTML: "h"}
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
