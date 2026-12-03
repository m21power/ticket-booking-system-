package organizer

import "errors"

var (
	ErrNotFound          = errors.New("organizer not found")
	ErrAlreadyExists     = errors.New("this user already has an organizer profile")
	ErrInvalidTransition = errors.New("invalid status transition")
	ErrReasonRequired    = errors.New("a reason is required")
)
