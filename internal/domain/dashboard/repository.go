package dashboard

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Reader is implemented by the GORM repository. All methods are read-only.
type Reader interface {
	AdminStats(ctx context.Context) (*Admin, error)
	OrganizerStats(ctx context.Context, organizerID uuid.UUID) (*Organizer, error)
	AttendeeStats(ctx context.Context, userID uuid.UUID) (*Attendee, error)
	POSStats(ctx context.Context, staffID uuid.UUID, dayStart time.Time) (*POS, error)
	ScannerStats(ctx context.Context, staffID uuid.UUID, dayStart time.Time) (*Scanner, error)
}
