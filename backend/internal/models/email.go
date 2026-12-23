package models

type EmailData struct {
	RecipientName string
	EventName     string
	EventWhen     string // "Fri, Dec 18, 2026 at 6:30 PM (New York time)"
	Location      string
	Virtual       bool
	CallURL       string
	Budget        string
	SanteeName    string
	FromLabel     string
	Link          string
	SiteURL       string
	Reason        string
	KeptPrevious  bool
	Unlocked      bool // the videos are unlocked, so nothing can be uploaded any more
	TriesLeft     int
}

type EmailMessage struct {
	To, Subject, Text, HTML string
}
