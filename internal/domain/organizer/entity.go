package organizer

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Profile is the part of an organizer the owner is allowed to edit.
type Profile struct {
	Name         string
	Description  *string
	ContactEmail *string
	ContactPhone *string
}

type Organizer struct {
	ID              uuid.UUID
	OwnerUserID     uuid.UUID
	Name            string
	Description     *string
	ContactEmail    *string
	ContactPhone    *string
	Status          Status
	ApprovedBy      *uuid.UUID
	ApprovedAt      *time.Time
	RejectionReason *string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// New creates an organizer waiting for admin approval.
func New(ownerUserID uuid.UUID, p Profile) *Organizer {
	return &Organizer{
		OwnerUserID:  ownerUserID,
		Name:         p.Name,
		Description:  p.Description,
		ContactEmail: p.ContactEmail,
		ContactPhone: p.ContactPhone,
		Status:       StatusPending,
	}
}

// ApplyProfile replaces the editable fields. Editing a rejected organizer
// resubmits it for review.
func (o *Organizer) ApplyProfile(p Profile) {
	o.Name = p.Name
	o.Description = p.Description
	o.ContactEmail = p.ContactEmail
	o.ContactPhone = p.ContactPhone
	if o.Status == StatusRejected {
		o.Status = StatusPending
		o.RejectionReason = nil
	}
}

func (o *Organizer) Approve(adminID uuid.UUID, now time.Time) error {
	if o.Status != StatusPending {
		return invalid("approve", o.Status)
	}
	o.Status = StatusApproved
	o.ApprovedBy = &adminID
	o.ApprovedAt = &now
	o.RejectionReason = nil
	return nil
}

func (o *Organizer) Reject(reason string, now time.Time) error {
	if o.Status != StatusPending {
		return invalid("reject", o.Status)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ErrReasonRequired
	}
	o.Status = StatusRejected
	o.RejectionReason = &reason
	o.ApprovedBy = nil
	o.ApprovedAt = nil
	return nil
}

func (o *Organizer) Suspend() error {
	if o.Status != StatusApproved {
		return invalid("suspend", o.Status)
	}
	o.Status = StatusSuspended
	return nil
}

func (o *Organizer) Reinstate() error {
	if o.Status != StatusSuspended {
		return invalid("reinstate", o.Status)
	}
	o.Status = StatusApproved
	return nil
}

// CanPublishEvents is the rule the Events module will rely on.
func (o *Organizer) CanPublishEvents() bool {
	return o.Status == StatusApproved
}

func invalid(action string, from Status) error {
	return fmt.Errorf("%w: cannot %s an organizer that is %s", ErrInvalidTransition, action, from)
}
