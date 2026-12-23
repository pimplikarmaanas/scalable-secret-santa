package models

import (
	_ "time/tzdata"
)

const (
	StatusDraft    = "draft"
	StatusAssigned = "assigned"
)

// One DynamoDB transaction holds 100 items: the participants plus the event.
const MaxParticipants = 99

type Event struct {
	ID                  string   `json:"eventId" dynamodbav:"eventId"`
	HostID              string   `json:"-" dynamodbav:"hostId"`
	Name                string   `json:"name" dynamodbav:"name"`
	Date                string   `json:"date,omitempty" dynamodbav:"date,omitempty"`
	Time                string   `json:"time,omitempty" dynamodbav:"time,omitempty"`
	TimeZone            string   `json:"timeZone,omitempty" dynamodbav:"timeZone,omitempty"`
	Location            string   `json:"location,omitempty" dynamodbav:"location,omitempty"`
	Virtual             bool     `json:"virtual" dynamodbav:"virtual,omitempty"`
	CallURL             string   `json:"callUrl,omitempty" dynamodbav:"callUrl,omitempty"`
	Budget              string   `json:"budget,omitempty" dynamodbav:"budget,omitempty"`
	Notes               string   `json:"notes,omitempty" dynamodbav:"notes,omitempty"`
	VideoRequired       bool     `json:"videoRequired" dynamodbav:"videoRequired"`
	Status              string   `json:"status" dynamodbav:"status"`
	CreatedAt           string   `json:"createdAt" dynamodbav:"createdAt"`
	AssignedAt          string   `json:"assignedAt,omitempty" dynamodbav:"assignedAt,omitempty"`
	ParticipantCount    int      `json:"participantCount" dynamodbav:"participantCount"`
	RevealedSantees     []string `json:"-" dynamodbav:"revealedSantees,stringset,omitempty"`
	Revealed            int      `json:"revealed" dynamodbav:"revealed,omitempty"`
	VideosUnlockedAt    string   `json:"videosUnlockedAt,omitempty" dynamodbav:"videosUnlockedAt,omitempty"`
	UnlockEmailsPending bool     `json:"unlockEmailsPending,omitempty" dynamodbav:"unlockEmailsPending,omitempty"`
	DrawEmailsPending   bool     `json:"drawEmailsPending,omitempty" dynamodbav:"drawEmailsPending,omitempty"`
	DetailEmailsPending string   `json:"-" dynamodbav:"detailEmailsPending,omitempty"`
	Version             int      `json:"-" dynamodbav:"version"`
}

type Participant struct {
	ID                  string `json:"participantId" dynamodbav:"participantId"`
	EventID             string `json:"-" dynamodbav:"eventId"`
	Name                string `json:"name" dynamodbav:"name"`
	Email               string `json:"email" dynamodbav:"email"`
	Joined              bool   `json:"joined" dynamodbav:"joined"`
	InvitedAt           string `json:"invitedAt,omitempty" dynamodbav:"invitedAt,omitempty"`
	TokenHash           string `json:"-" dynamodbav:"tokenHash,omitempty"`
	SanteeID            string `json:"-" dynamodbav:"santeeId,omitempty"`
	SantaID             string `json:"-" dynamodbav:"santaId,omitempty"`
	AlertFromSanta      string `json:"-" dynamodbav:"noteAlertFromSanta,omitempty"`
	AlertFromSantee     string `json:"-" dynamodbav:"noteAlertFromSantee,omitempty"`
	AlertedFromSantaAt  string `json:"-" dynamodbav:"noteAlertedFromSantaAt,omitempty"`
	AlertedFromSanteeAt string `json:"-" dynamodbav:"noteAlertedFromSanteeAt,omitempty"`
}

const (
	NotesFromSanta  = "santa"
	NotesFromSantee = "santee"
)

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
	From     string `json:"from" dynamodbav:"-"`
	Body     string `json:"body" dynamodbav:"body"`
	SentAt   string `json:"sentAt" dynamodbav:"sentAt"`
}

// The order endpoint rewrites every item in one transaction, which holds 100.
const MaxWishes = 50

type WishItem struct {
	ID    string `json:"itemId" dynamodbav:"itemId"`
	Title string `json:"title" dynamodbav:"title"`
	URL   string `json:"url,omitempty" dynamodbav:"url,omitempty"`
	Price string `json:"price,omitempty" dynamodbav:"price,omitempty"`
	Note  string `json:"note,omitempty" dynamodbav:"note,omitempty"`
	Rank  int    `json:"-" dynamodbav:"rank"`
}

type EventDetails struct {
	Date, Time, TimeZone, Location, CallURL, Budget string
	Virtual                                         bool
}

const (
	ProviderGoogle = "google"
	ProviderEmail  = "email"
)

type Host struct {
	ID       string `json:"hostId" dynamodbav:"hostId"`
	Email    string `json:"email" dynamodbav:"email"`
	Name     string `json:"name,omitempty" dynamodbav:"name,omitempty"`
	Provider string `json:"provider" dynamodbav:"provider"`
}

type SanteeBySanta map[string]string
