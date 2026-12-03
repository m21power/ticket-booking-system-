package organizer

import orgdomain "ticket-booking-system/internal/domain/organizer"

// ProfileInput uses plain strings; empty optional fields are stored as NULL.
type ProfileInput struct {
	Name         string
	Description  string
	ContactEmail string
	ContactPhone string
}

type ListInput struct {
	Status   string // empty = all
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []*orgdomain.Organizer
	Total    int64
	Page     int
	PageSize int
}
