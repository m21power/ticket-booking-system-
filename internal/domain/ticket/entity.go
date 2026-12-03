package ticket

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type TicketType struct {
	ID               uuid.UUID
	EventID          uuid.UUID
	Name             string
	Description      *string
	Price            decimal.Decimal
	TotalQuantity    int
	SoldQuantity     int
	ReservedQuantity int
	SaleStartsAt     *time.Time
	SaleEndsAt       *time.Time
	MaxPerPurchase   int
	IsActive         bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Available is the rule from the database design.
func (t *TicketType) Available() int {
	return t.TotalQuantity - t.SoldQuantity - t.ReservedQuantity
}
