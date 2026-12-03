package ticket

import (
	"context"

	"github.com/google/uuid"
)

type Repository interface {
	Create(ctx context.Context, t *TicketType) error
	ListByEvent(ctx context.Context, eventID uuid.UUID) ([]*TicketType, error)
	CountActiveByEvent(ctx context.Context, eventID uuid.UUID) (int64, error)
}
