// Package email renders the app's emails and sends them through SES.
package email

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	htmltemplate "html/template"
	texttemplate "text/template"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sesv2"
	"github.com/aws/aws-sdk-go-v2/service/sesv2/types"
)

const (
	SignIn       = "signin"
	Invite       = "invite"
	Draw         = "draw"
	Redraw       = "redraw"
	MessageAlert = "message_alert"
	VideoFailed  = "video_failed"
	// VideosUnlocked tells a guest the host has unlocked every pair's video.
	VideosUnlocked = "videos_unlocked"
	// EventUpdated shows a guest the event's details after the host changed them.
	EventUpdated = "event_updated"
)

//go:embed templates/*.tmpl
var files embed.FS

type template struct {
	text *texttemplate.Template
	html *htmltemplate.Template
}

var templates = map[string]template{}

// Each file defines "subject" and "text" (plain text) and "html". The HTML
// part shares layout.tmpl and is escaped by html/template.
func init() {
	for _, name := range []string{SignIn, Invite, Draw, Redraw, MessageAlert, VideoFailed, VideosUnlocked, EventUpdated} {
		file := "templates/" + name + ".tmpl"
		templates[name] = template{
			text: texttemplate.Must(texttemplate.ParseFS(files, file)),
			html: htmltemplate.Must(htmltemplate.ParseFS(files, "templates/layout.tmpl", file)),
		}
	}
}

// Data fills the templates. Each email uses only some of the fields.
type Data struct {
	RecipientName string
	EventName     string
	EventDate     string
	EventTime     string // HH:MM, only with EventDate
	TimeZone      string
	Location      string
	Virtual       bool
	CallURL       string
	Budget        string
	SanteeName    string
	FromLabel     string // "Secret Santa" or "giftee"
	Link          string
	SiteURL       string
	Reason        string // why a video upload failed
	KeptPrevious  bool   // an earlier video still plays
}

type Message struct {
	To, Subject, Text, HTML string
}

func Render(name, to string, d Data) (Message, error) {
	t, ok := templates[name]
	if !ok {
		return Message{}, fmt.Errorf("no email template %q", name)
	}
	var subject, text, html bytes.Buffer
	if err := t.text.ExecuteTemplate(&subject, "subject", d); err != nil {
		return Message{}, err
	}
	if err := t.text.ExecuteTemplate(&text, "text", d); err != nil {
		return Message{}, err
	}
	if err := t.html.ExecuteTemplate(&html, "html", d); err != nil {
		return Message{}, err
	}
	return Message{To: to, Subject: subject.String(), Text: text.String(), HTML: html.String()}, nil
}

type Sender interface {
	Send(ctx context.Context, m Message) error
}

type SESClient interface {
	SendEmail(context.Context, *sesv2.SendEmailInput, ...func(*sesv2.Options)) (*sesv2.SendEmailOutput, error)
}

type SES struct {
	Client SESClient
	From   string // e.g. "Flockmas <noreply@flockmas.xyz>"
	// ConfigurationSet publishes bounces and complaints to SNS. Empty sends without one (local runs).
	ConfigurationSet string
}

func (s SES) Send(ctx context.Context, m Message) error {
	content := func(v string) *types.Content {
		return &types.Content{Data: aws.String(v), Charset: aws.String("UTF-8")}
	}
	in := &sesv2.SendEmailInput{
		FromEmailAddress: aws.String(s.From),
		Destination:      &types.Destination{ToAddresses: []string{m.To}},
		Content: &types.EmailContent{Simple: &types.Message{
			Subject: content(m.Subject),
			Body:    &types.Body{Text: content(m.Text), Html: content(m.HTML)},
		}},
	}
	if s.ConfigurationSet != "" {
		in.ConfigurationSetName = aws.String(s.ConfigurationSet)
	}
	_, err := s.Client.SendEmail(ctx, in)
	return err
}
