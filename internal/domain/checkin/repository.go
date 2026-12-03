package checkin

import (
	"context"
	"time"

	"github.com/google/uuid"
)

type Repository interface {
	// FindTicketByHash fails with ErrTicketNotFound when no ticket has this QR hash.
	FindTicketByHash(ctx context.Context, hash string) (*TicketInfo, error)

	// Redeem flips ACTIVE -> USED in one conditional UPDATE and, if it won,
	// inserts the redemption row. It reports whether this caller won. Only the
	// winner may record a SUCCESS attempt. Call it inside a transaction.
	Redeem(ctx context.Context, ticketID, scannerStaffID uuid.UUID, at time.Time) (bool, error)

	// RecordAttempt stores one scan, successful or rejected.
	RecordAttempt(ctx context.Context, a *Attempt) error
}
