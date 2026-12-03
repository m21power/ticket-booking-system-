package event

import (
	"context"

	"github.com/google/uuid"
)

type ListFilter struct {
	Limit  int
	Offset int
}

type Repository interface {
	Create(ctx context.Context, e *Event) error
	GetByID(ctx context.Context, id uuid.UUID) (*Event, error)
	// GetByIDForUpdate locks the row until the surrounding transaction ends.
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*Event, error)
	Update(ctx context.Context, e *Event) error
	ListPublished(ctx context.Context, f ListFilter) ([]*Event, int64, error)
}
