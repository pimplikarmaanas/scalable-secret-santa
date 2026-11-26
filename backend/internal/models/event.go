package models

const (
	StatusDraft    = "draft"
	StatusAssigned = "assigned"
)

// MaxParticipants keeps a draw inside one DynamoDB transaction (100 items:
// one per participant plus the event).
const MaxParticipants = 99

type Event struct {
	ID     string `json:"eventId" dynamodbav:"eventId"`
	HostID string `json:"-" dynamodbav:"hostId"`
	Name   string `json:"name" dynamodbav:"name"`
	Date   string `json:"date,omitempty" dynamodbav:"date,omitempty"`
	// Time is the local start time, HH:MM (24-hour), in TimeZone (an IANA
	// name like America/New_York). Both or neither are set, and only with Date.
	Time     string `json:"time,omitempty" dynamodbav:"time,omitempty"`
	TimeZone string `json:"timeZone,omitempty" dynamodbav:"timeZone,omitempty"`
	Location string `json:"location,omitempty" dynamodbav:"location,omitempty"`
	// Virtual events meet on a call. CallURL is the link (http or https).
	Virtual          bool   `json:"virtual" dynamodbav:"virtual,omitempty"`
	CallURL          string `json:"callUrl,omitempty" dynamodbav:"callUrl,omitempty"`
	Budget           string `json:"budget,omitempty" dynamodbav:"budget,omitempty"`
	Notes            string `json:"notes,omitempty" dynamodbav:"notes,omitempty"`
	VideoRequired    bool   `json:"videoRequired" dynamodbav:"videoRequired"`
	Status           string `json:"status" dynamodbav:"status"`
	CreatedAt        string `json:"createdAt" dynamodbav:"createdAt"`
	AssignedAt       string `json:"assignedAt,omitempty" dynamodbav:"assignedAt,omitempty"`
	ParticipantCount int    `json:"participantCount" dynamodbav:"participantCount"`
	// RevealOrder is the santas in the order the host reveals their pairs at
	// the party, fixed on the first reveal. Revealed is how many are shown.
	RevealOrder []string `json:"-" dynamodbav:"revealOrder,omitempty"`
	Revealed    int      `json:"revealed" dynamodbav:"revealed,omitempty"`
	// VideosUnlockedAt is set when the host unlocks the videos. Only then can
	// guests see every pair and video. Nothing unlocks on its own.
	VideosUnlockedAt string `json:"videosUnlockedAt,omitempty" dynamodbav:"videosUnlockedAt,omitempty"`
	// UnlockEmailsQueued is set once the unlock emails are on the queue. If
	// queuing failed, pressing unlock again tries again.
	UnlockEmailsQueued bool `json:"-" dynamodbav:"unlockEmailsQueued,omitempty"`
	// DrawEmailsPending is set by the draw and cleared once the draw emails are
	// on the queue. If queuing failed, the host draws again (POST …/assign) to
	// queue them: the draw itself is never redone.
	DrawEmailsPending bool `json:"drawEmailsPending,omitempty" dynamodbav:"drawEmailsPending,omitempty"`
	// DetailEmailsPending is set, to a new ID, by an edit guests are emailed
	// about, and cleared once those emails are on the queue. If queuing
	// failed, the host saves again (any PATCH) to queue them. The ID goes in
	// the job IDs, so a retry never emails anyone twice for one edit.
	DetailEmailsPending string `json:"-" dynamodbav:"detailEmailsPending,omitempty"`
	// Version goes up on the draw, so two draws at once can't both win.
	Version int `json:"-" dynamodbav:"version"`
}

type Participant struct {
	ID        string `json:"participantId" dynamodbav:"participantId"`
	EventID   string `json:"-" dynamodbav:"eventId"`
	Name      string `json:"name" dynamodbav:"name"`
	Email     string `json:"email" dynamodbav:"email"`
	Joined    bool   `json:"joined" dynamodbav:"joined"`
	InvitedAt string `json:"invitedAt,omitempty" dynamodbav:"invitedAt,omitempty"`
	TokenHash string `json:"-" dynamodbav:"tokenHash,omitempty"`
	SanteeID  string `json:"-" dynamodbav:"santeeId,omitempty"`
	SantaID   string `json:"-" dynamodbav:"santaId,omitempty"`
	// New-note emails, per thread (notes from their santa, notes from their
	// santee). AlertFrom… holds the ID of the alert job covering their unread
	// notes, so they get one email per batch, not one per note; it's cleared
	// when they open the thread. AlertedFrom…At is when they were last
	// emailed, for the cooldown between emails.
	AlertFromSanta      string `json:"-" dynamodbav:"noteAlertFromSanta,omitempty"`
	AlertFromSantee     string `json:"-" dynamodbav:"noteAlertFromSantee,omitempty"`
	AlertedFromSantaAt  string `json:"-" dynamodbav:"noteAlertedFromSantaAt,omitempty"`
	AlertedFromSanteeAt string `json:"-" dynamodbav:"noteAlertedFromSanteeAt,omitempty"`
}

// Note alerts are kept per thread, named by who wrote: their santa or their
// santee (the same values as jobs.FromSanta and jobs.FromSantee).
const (
	NotesFromSanta  = "santa"
	NotesFromSantee = "santee"
)

// NoteAlert returns the alert job covering their unread notes from `from`,
// and when they were last emailed about that thread.
func (p Participant) NoteAlert(from string) (jobID, lastSent string) {
	if from == NotesFromSanta {
		return p.AlertFromSanta, p.AlertedFromSantaAt
	}
	return p.AlertFromSantee, p.AlertedFromSanteeAt
}

type Message struct {
	ID       string `json:"messageId" dynamodbav:"messageId"`
	SantaID  string `json:"-" dynamodbav:"santaId"`
	SanteeID string `json:"-" dynamodbav:"santeeId"`
	FromID   string `json:"-" dynamodbav:"fromId"`
	// From is "me" or "them", filled in per reader so the santa's ID never leaks.
	From   string `json:"from" dynamodbav:"-"`
	Body   string `json:"body" dynamodbav:"body"`
	SentAt string `json:"sentAt" dynamodbav:"sentAt"`
}

type WishItem struct {
	ID       string `json:"itemId" dynamodbav:"itemId"`
	URL      string `json:"url,omitempty" dynamodbav:"url,omitempty"`
	Title    string `json:"title" dynamodbav:"title"`
	Price    string `json:"price,omitempty" dynamodbav:"price,omitempty"`
	ImageURL string `json:"imageUrl,omitempty" dynamodbav:"imageUrl,omitempty"`
}
