package models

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
