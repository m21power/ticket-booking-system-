package repositories

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"gorm.io/gorm"

	bkdomain "ticket-booking-system/internal/domain/booking"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ bkdomain.InventoryRepository = (*InventoryRepository)(nil)

type InventoryRepository struct {
	db *gorm.DB
}

func NewInventoryRepository(db *gorm.DB) *InventoryRepository {
	return &InventoryRepository{db: db}
}

func (r *InventoryRepository) GetTypes(ctx context.Context, ids []uuid.UUID) ([]bkdomain.TicketTypeInfo, error) {
	var ms []models.TicketType
	if err := postgres.DBFromContext(ctx, r.db).Where("id IN ?", ids).Find(&ms).Error; err != nil {
		return nil, err
	}
	out := make([]bkdomain.TicketTypeInfo, 0, len(ms))
	for _, m := range ms {
		out = append(out, bkdomain.TicketTypeInfo{
			ID: m.ID, EventID: m.EventID, Name: m.Name, Price: m.Price,
			MaxPerPurchase: m.MaxPerPurchase, IsActive: m.IsActive,
			SaleStartsAt: m.SaleStartsAt, SaleEndsAt: m.SaleEndsAt,
		})
	}
	return out, nil
}

// Reserve claims stock with ONE conditional UPDATE per line. The availability
// check and the claim are a single atomic step, so there is no read-then-write
// gap and no SELECT ... FOR UPDATE is needed. If a later line fails, the
// surrounding transaction rolls back the earlier lines.
func (r *InventoryRepository) Reserve(ctx context.Context, items []bkdomain.ReserveItem) error {
	db := postgres.DBFromContext(ctx, r.db)
	for _, it := range sortedCopy(items) {
		if it.Quantity < 1 {
			return bkdomain.ErrInvalidQuantity
		}
		res := db.Exec(`
			UPDATE ticket_types
			   SET reserved_quantity = reserved_quantity + ?, updated_at = NOW()
			 WHERE id = ?
			   AND is_active = TRUE
			   AND total_quantity - sold_quantity - reserved_quantity >= ?`,
			it.Quantity, it.TicketTypeID, it.Quantity)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return bkdomain.ErrInsufficientStock
		}
	}
	return nil
}

func (r *InventoryRepository) Release(ctx context.Context, items []bkdomain.ReserveItem) error {
	db := postgres.DBFromContext(ctx, r.db)
	for _, it := range sortedCopy(items) {
		res := db.Exec(`
			UPDATE ticket_types
			   SET reserved_quantity = reserved_quantity - ?, updated_at = NOW()
			 WHERE id = ? AND reserved_quantity >= ?`,
			it.Quantity, it.TicketTypeID, it.Quantity)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("release: inconsistent reserved stock for ticket type %s", it.TicketTypeID)
		}
	}
	return nil
}

func (r *InventoryRepository) Commit(ctx context.Context, items []bkdomain.ReserveItem) error {
	db := postgres.DBFromContext(ctx, r.db)
	for _, it := range sortedCopy(items) {
		res := db.Exec(`
			UPDATE ticket_types
			   SET reserved_quantity = reserved_quantity - ?,
			       sold_quantity     = sold_quantity + ?,
			       updated_at        = NOW()
			 WHERE id = ? AND reserved_quantity >= ?`,
			it.Quantity, it.Quantity, it.TicketTypeID, it.Quantity)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return fmt.Errorf("commit: inconsistent reserved stock for ticket type %s", it.TicketTypeID)
		}
	}
	return nil
}

// sortedCopy always locks rows in the same order, so two bookings that share
// ticket types cannot deadlock. It copies so the caller's slice is untouched.
func sortedCopy(items []bkdomain.ReserveItem) []bkdomain.ReserveItem {
	out := make([]bkdomain.ReserveItem, len(items))
	copy(out, items)
	sort.Slice(out, func(i, j int) bool {
		return out[i].TicketTypeID.String() < out[j].TicketTypeID.String()
	})
	return out
}
