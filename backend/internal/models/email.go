package models

type EmailData struct {
	RecipientName string
	EventName     string
	EventDate     string
	EventTime     string
	TimeZone      string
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
	TriesLeft     int
}

type EmailMessage struct {
	To, Subject, Text, HTML string
}
