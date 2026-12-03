package event

import (
	"fmt"
	"time"

	"github.com/google/uuid"
)

// Details is the part of an event the organizer can edit.
type Details struct {
	Title       string
	Description *string
	Category    *string
	Venue       string
	Address     *string
	StartsAt    time.Time
	EndsAt      time.Time
	ImageURL    *string
}

type Event struct {
	ID          uuid.UUID
	OrganizerID uuid.UUID
	Title       string
	Description *string
	Category    *string
	Venue       string
	Address     *string
	StartsAt    time.Time
	EndsAt      time.Time
	ImageURL    *string
	Status      Status
	PublishedAt *time.Time
	CancelledAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func New(organizerID uuid.UUID, d Details) *Event {
	e := &Event{OrganizerID: organizerID, Status: StatusDraft}
	e.setDetails(d)
	return e
}

func (e *Event) setDetails(d Details) {
	e.Title, e.Description, e.Category = d.Title, d.Description, d.Category
	e.Venue, e.Address = d.Venue, d.Address
	e.StartsAt, e.EndsAt, e.ImageURL = d.StartsAt, d.EndsAt, d.ImageURL
}

func (e *Event) ApplyDetails(d Details) error {
	if e.Status == StatusCancelled {
		return fmt.Errorf("%w: cancelled events cannot be edited", ErrInvalidTransition)
	}
	e.setDetails(d)
	return nil
}

func (e *Event) Publish(now time.Time) error {
	if e.Status != StatusDraft {
		return fmt.Errorf("%w: cannot publish an event that is %s", ErrInvalidTransition, e.Status)
	}
	if !e.EndsAt.After(now) {
		return ErrEventEnded
	}
	e.Status = StatusPublished
	e.PublishedAt = &now
	return nil
}

func (e *Event) Cancel(now time.Time) error {
	if e.Status == StatusCancelled {
		return fmt.Errorf("%w: event is already cancelled", ErrInvalidTransition)
	}
	e.Status = StatusCancelled
	e.CancelledAt = &now
	return nil
}

// IsPublic reports whether the event was ever published. Cancelled events stay
// visible so attendees who already booked can still see what happened.
func (e *Event) IsPublic() bool {
	return e.PublishedAt != nil
}
