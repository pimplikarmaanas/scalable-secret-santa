package models

type Host struct {
	ID    string `json:"hostId"`
	Email string `json:"email"`
	Name  string `json:"name"`
}
