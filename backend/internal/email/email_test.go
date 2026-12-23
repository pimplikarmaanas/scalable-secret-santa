package email

import (
	"strings"
	"testing"

	"github.com/pimplikarmaanas/scalable-secret-santa/backend/internal/models"
)

func TestEveryTemplateRenders(t *testing.T) {
	d := models.EmailData{
		RecipientName: "Alice", EventName: "Office Party", EventWhen: "Fri, Dec 18, 2026", Budget: "$25",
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

func TestTimeAndCallLinkAppear(t *testing.T) {
	d := models.EmailData{
		RecipientName: "Alice", EventName: "Party", EventWhen: When("2026-12-18", "18:30", "America/New_York"),
		Virtual: true, CallURL: "https://meet.example.com/abc?x=1&y=2",
	}
	for _, name := range []string{Invite, Draw} {
		m, err := Render(name, "a@example.com", d)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(m.HTML, "Date: Fri, Dec 18, 2026 at 6:30 PM (New York time)") || !strings.Contains(m.HTML, "Where: Online") ||
			!strings.Contains(m.HTML, `href="https://meet.example.com/abc?x=1&amp;y=2"`) {
			t.Errorf("%s HTML is missing the time or call link:\n%s", name, m.HTML)
		}
	}
	m, _ := Render(Invite, "a@example.com", d)
	if !strings.Contains(m.Text, "Date: Fri, Dec 18, 2026 at 6:30 PM (New York time)") || !strings.Contains(m.Text, "Call link: https://meet.example.com/abc?x=1&y=2") {
		t.Errorf("invite text is missing the time or call link:\n%s", m.Text)
	}
}

func TestWhen(t *testing.T) {
	for _, tc := range []struct{ date, clock, zone, want string }{
		{"", "", "", ""},
		{"2026-12-18", "", "", "Fri, Dec 18, 2026"},
		{"2027-01-02", "09:05", "America/Argentina/Buenos_Aires", "Sat, Jan 2, 2027 at 9:05 AM (Buenos Aires time)"},
		{"2026-12-31", "00:00", "UTC", "Thu, Dec 31, 2026 at 12:00 AM (UTC time)"},
	} {
		if got := When(tc.date, tc.clock, tc.zone); got != tc.want {
			t.Errorf("When(%q, %q, %q) = %q, want %q", tc.date, tc.clock, tc.zone, got, tc.want)
		}
	}
}

func TestLinksAndNamesAppear(t *testing.T) {
	m, _ := Render(Invite, "a@example.com", models.EmailData{RecipientName: "Alice", EventName: "Party", Link: "https://flockmas.xyz/join?token=inv_abc"})
	if !strings.Contains(m.Text, "https://flockmas.xyz/join?token=inv_abc") || !strings.Contains(m.HTML, "inv_abc") {
		t.Error("invite link missing")
	}
	m, _ = Render(Draw, "a@example.com", models.EmailData{RecipientName: "Alice", EventName: "Party", SanteeName: "Bob"})
	if strings.Contains(m.Subject+m.Text+m.HTML, "Bob") {
		t.Error("the draw email gives away the santee's name")
	}
}

func TestFollowUpsUseThePersonalLink(t *testing.T) {
	d := models.EmailData{RecipientName: "Alice", EventName: "Party", SanteeName: "Bob", SiteURL: "https://flockmas.xyz", Link: "https://flockmas.xyz/join?token=inv_abc"}
	for _, name := range []string{Draw, EventUpdated, MessageAlert, VideoFailed, VideosUnlocked} {
		m, err := Render(name, "a@example.com", d)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(m.Text, d.Link) || !strings.Contains(m.HTML, `href="`+d.Link+`"`) {
			t.Errorf("%s: missing the personal link", name)
		}
		if strings.Contains(m.Text, "flockmas.xyz/me") || strings.Contains(m.HTML, "first opened") {
			t.Errorf("%s: still has the /me link or the device note", name)
		}
		if !strings.Contains(m.Text, "Keep it to yourself") || !strings.Contains(m.HTML, "Keep it to yourself") {
			t.Errorf("%s: missing the keep-it-private note", name)
		}
	}
}

func TestHTMLIsEscaped(t *testing.T) {
	m, err := Render(Draw, "a@example.com", models.EmailData{RecipientName: "<script>x</script>", EventName: "Party", SanteeName: "Bob"})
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
	if _, err := Render("nope", "a@example.com", models.EmailData{}); err == nil {
		t.Error("want error")
	}
}
