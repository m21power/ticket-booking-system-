package repositories

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ tkdomain.Repository = (*TicketTypeRepository)(nil)

type TicketTypeRepository struct {
	db *gorm.DB
}

func NewTicketTypeRepository(db *gorm.DB) *TicketTypeRepository {
	return &TicketTypeRepository{db: db}
}

func (r *TicketTypeRepository) Create(ctx context.Context, t *tkdomain.TicketType) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	m := ticketTypeToModel(t)
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(m).Error; err != nil {
		return err
	}
	t.CreatedAt, t.UpdatedAt = m.CreatedAt, m.UpdatedAt
	return nil
}

func (r *TicketTypeRepository) ListByEvent(ctx context.Context, eventID uuid.UUID) ([]*tkdomain.TicketType, error) {
	var ms []models.TicketType
	if err := postgres.DBFromContext(ctx, r.db).
		Where("event_id = ?", eventID).Order("created_at, id").Find(&ms).Error; err != nil {
		return nil, err
	}
	out := make([]*tkdomain.TicketType, 0, len(ms))
	for i := range ms {
		out = append(out, ticketTypeToDomain(&ms[i]))
	}
	return out, nil
}

func (r *TicketTypeRepository) CountActiveByEvent(ctx context.Context, eventID uuid.UUID) (int64, error) {
	var n int64
	err := postgres.DBFromContext(ctx, r.db).Model(&models.TicketType{}).
		Where("event_id = ? AND is_active = ?", eventID, true).Count(&n).Error
	return n, err
}

func ticketTypeToModel(t *tkdomain.TicketType) *models.TicketType {
	return &models.TicketType{
		ID: t.ID, EventID: t.EventID, Name: t.Name, Description: t.Description, Price: t.Price,
		TotalQuantity: t.TotalQuantity, SoldQuantity: t.SoldQuantity, ReservedQuantity: t.ReservedQuantity,
		SaleStartsAt: t.SaleStartsAt, SaleEndsAt: t.SaleEndsAt,
		MaxPerPurchase: t.MaxPerPurchase, IsActive: t.IsActive,
	}
}

func ticketTypeToDomain(m *models.TicketType) *tkdomain.TicketType {
	return &tkdomain.TicketType{
		ID: m.ID, EventID: m.EventID, Name: m.Name, Description: m.Description, Price: m.Price,
		TotalQuantity: m.TotalQuantity, SoldQuantity: m.SoldQuantity, ReservedQuantity: m.ReservedQuantity,
		SaleStartsAt: m.SaleStartsAt, SaleEndsAt: m.SaleEndsAt,
		MaxPerPurchase: m.MaxPerPurchase, IsActive: m.IsActive,
		CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
