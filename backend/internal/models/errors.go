package models

import (
	"errors"
	"fmt"
)

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ErrorBody struct {
	Error APIError `json:"error"`
}

var ErrUnverifiedEmail = errors.New("google account email is not verified")

var (
	ErrNotFound       = errors.New("not found")
	ErrDuplicateEmail = errors.New("email is already in this event")
	ErrEventLocked    = errors.New("event is not in the state this change needs")
	ErrEventFull      = fmt.Errorf("event already has %d participants", MaxParticipants)
	ErrConflict       = errors.New("event changed while saving; try again")
)

var ErrStaleVideo = errors.New("video was replaced by a newer upload")

var ErrWishlistFull = fmt.Errorf("a wishlist can have up to %d ideas", MaxWishes)
