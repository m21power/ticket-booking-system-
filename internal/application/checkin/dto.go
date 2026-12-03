package checkin

import (
	"time"

	"github.com/google/uuid"

	ckdomain "ticket-booking-system/internal/domain/checkin"
	"ticket-booking-system/internal/domain/user"
)

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

// Result is the outcome of one scan. A rejected scan is a normal result
// (Valid false), not an error, because the scan itself is recorded either way.
type Result struct {
	Valid     bool
	Reason    ckdomain.Reason // set when Valid is false
	Ticket    *ckdomain.TicketInfo
	ScannedAt time.Time
}
