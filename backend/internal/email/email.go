package email

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	texttemplate "text/template"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

const (
	SignIn         = "signin"
	Invite         = "invite"
	Draw           = "draw"
	MessageAlert   = "message_alert"
	VideoFailed    = "video_failed"
	VideosUnlocked = "videos_unlocked"
	EventUpdated   = "event_updated"
	SupercutFailed = "supercut_failed"
)

//go:embed templates/*.tmpl
var files embed.FS

type template struct {
	text *texttemplate.Template
	html *htmltemplate.Template
}

var templates = map[string]template{}

func init() {
	for _, name := range []string{SignIn, Invite, Draw, MessageAlert, VideoFailed, VideosUnlocked, EventUpdated, SupercutFailed} {
		file := "templates/" + name + ".tmpl"
		templates[name] = template{
			text: texttemplate.Must(texttemplate.ParseFS(files, file)),
			html: htmltemplate.Must(htmltemplate.ParseFS(files, "templates/layout.tmpl", file)),
		}
	}
}

func Render(name, to string, d models.EmailData) (models.EmailMessage, error) {
	t, ok := templates[name]
	if !ok {
		return models.EmailMessage{}, fmt.Errorf("no email template %q", name)
	}
	var subject, text, html bytes.Buffer
	if err := t.text.ExecuteTemplate(&subject, "subject", d); err != nil {
		return models.EmailMessage{}, err
	}
	if err := t.text.ExecuteTemplate(&text, "text", d); err != nil {
		return models.EmailMessage{}, err
	}
	if err := t.html.ExecuteTemplate(&html, "html", d); err != nil {
		return models.EmailMessage{}, err
	}
	return models.EmailMessage{To: to, Subject: subject.String(), Text: text.String(), HTML: html.String()}, nil
}
