package staff

import "errors"

var (
	ErrNotFound             = errors.New("staff member not found")
	ErrNotAssigned          = errors.New("staff member is not assigned to this event")
	ErrNoOrganizerProfile   = errors.New("organizer profile required")
	ErrOrganizerNotApproved = errors.New("organizer not approved")
	ErrStaffInactive        = errors.New("staff member is inactive")
	ErrEventCancelled       = errors.New("event has been cancelled")
	ErrWrongStaffType       = errors.New("staff member is not POS staff")
)
