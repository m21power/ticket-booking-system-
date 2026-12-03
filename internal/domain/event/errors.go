package event

import "errors"

var (
	ErrNotFound             = errors.New("event not found")
	ErrForbidden            = errors.New("you do not own this event")
	ErrInvalidTransition    = errors.New("invalid status transition")
	ErrOrganizerNotApproved = errors.New("organizer is not approved")
	ErrNoOrganizerProfile   = errors.New("organizer profile required")
	ErrNoTicketTypes        = errors.New("an event needs at least one active ticket type before it can be published")
	ErrEventEnded           = errors.New("event has already ended")
)
