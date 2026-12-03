package organizer

import (
	"context"

	"github.com/google/uuid"
)

type ListFilter struct {
	Status *Status
	Limit  int
	Offset int
}

type Repository interface {
	Create(ctx context.Context, o *Organizer) error
	GetByID(ctx context.Context, id uuid.UUID) (*Organizer, error)
	// GetByIDForUpdate locks the row until the surrounding transaction ends.
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*Organizer, error)
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*Organizer, error)
	Update(ctx context.Context, o *Organizer) error
	List(ctx context.Context, f ListFilter) ([]*Organizer, int64, error)
}
