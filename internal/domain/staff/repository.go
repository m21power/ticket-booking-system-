package staff

import (
	"context"

	"github.com/google/uuid"
)

type Repository interface {
	Create(ctx context.Context, s *Staff) error
	GetByID(ctx context.Context, id uuid.UUID) (*Staff, error)
	ListByOrganizer(ctx context.Context, organizerID uuid.UUID, limit, offset int) ([]*Staff, int64, error)
	SetActive(ctx context.Context, id uuid.UUID, active bool) error

	// Assign is idempotent. The Type picks the POS or scanner assignment table.
	Assign(ctx context.Context, eventID, staffID uuid.UUID, t Type) error
	// Unassign reports whether an assignment existed.
	Unassign(ctx context.Context, eventID, staffID uuid.UUID, t Type) (bool, error)
	// ListAssigned returns every POS and scanner staff member assigned to the event.
	ListAssigned(ctx context.Context, eventID uuid.UUID) ([]*Staff, error)
}
