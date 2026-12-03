package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ orgdomain.Repository = (*OrganizerRepository)(nil)

type OrganizerRepository struct {
	db *gorm.DB
}

func NewOrganizerRepository(db *gorm.DB) *OrganizerRepository {
	return &OrganizerRepository{db: db}
}

func (r *OrganizerRepository) Create(ctx context.Context, o *orgdomain.Organizer) error {
	if o.ID == uuid.Nil {
		o.ID = uuid.New()
	}
	m := organizerToModel(o)
	// Omit associations so GORM never tries to insert the empty Owner/Approver structs.
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(m).Error; err != nil {
		if isUniqueViolation(err) {
			return orgdomain.ErrAlreadyExists // owner_user_id is unique
		}
		return err
	}
	o.CreatedAt = m.CreatedAt
	o.UpdatedAt = m.UpdatedAt
	return nil
}

func (r *OrganizerRepository) GetByID(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	return r.first(postgres.DBFromContext(ctx, r.db), "id = ?", id)
}

func (r *OrganizerRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	db := postgres.DBFromContext(ctx, r.db).Clauses(clause.Locking{Strength: "UPDATE"})
	return r.first(db, "id = ?", id)
}

func (r *OrganizerRepository) GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error) {
	return r.first(postgres.DBFromContext(ctx, r.db), "owner_user_id = ?", ownerID)
}

func (r *OrganizerRepository) first(db *gorm.DB, query string, arg any) (*orgdomain.Organizer, error) {
	var m models.Organizer
	if err := db.First(&m, query, arg).Error; err != nil {
		if isNotFound(err) {
			return nil, orgdomain.ErrNotFound
		}
		return nil, err
	}
	return organizerToDomain(&m), nil
}

func (r *OrganizerRepository) Update(ctx context.Context, o *orgdomain.Organizer) error {
	now := time.Now()
	res := postgres.DBFromContext(ctx, r.db).
		Model(&models.Organizer{}).
		Where("id = ?", o.ID).
		Updates(map[string]any{
			"name":             o.Name,
			"description":      o.Description,
			"contact_email":    o.ContactEmail,
			"contact_phone":    o.ContactPhone,
			"status":           string(o.Status),
			"approved_by":      o.ApprovedBy,
			"approved_at":      o.ApprovedAt,
			"rejection_reason": o.RejectionReason,
			"updated_at":       now,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return orgdomain.ErrNotFound
	}
	o.UpdatedAt = now
	return nil
}

func (r *OrganizerRepository) List(ctx context.Context, f orgdomain.ListFilter) ([]*orgdomain.Organizer, int64, error) {
	query := func() *gorm.DB {
		q := postgres.DBFromContext(ctx, r.db).Model(&models.Organizer{})
		if f.Status != nil {
			q = q.Where("status = ?", string(*f.Status))
		}
		return q
	}

	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var ms []models.Organizer
	if err := query().Order("created_at DESC, id").Limit(f.Limit).Offset(f.Offset).Find(&ms).Error; err != nil {
		return nil, 0, err
	}

	out := make([]*orgdomain.Organizer, 0, len(ms))
	for i := range ms {
		out = append(out, organizerToDomain(&ms[i]))
	}
	return out, total, nil
}

// --- mapping ---

func organizerToModel(o *orgdomain.Organizer) *models.Organizer {
	return &models.Organizer{
		ID:              o.ID,
		OwnerUserID:     o.OwnerUserID,
		Name:            o.Name,
		Description:     o.Description,
		ContactEmail:    o.ContactEmail,
		ContactPhone:    o.ContactPhone,
		Status:          models.OrganizerStatus(o.Status),
		ApprovedBy:      o.ApprovedBy,
		ApprovedAt:      o.ApprovedAt,
		RejectionReason: o.RejectionReason,
	}
}

func organizerToDomain(m *models.Organizer) *orgdomain.Organizer {
	return &orgdomain.Organizer{
		ID:              m.ID,
		OwnerUserID:     m.OwnerUserID,
		Name:            m.Name,
		Description:     m.Description,
		ContactEmail:    m.ContactEmail,
		ContactPhone:    m.ContactPhone,
		Status:          orgdomain.Status(m.Status),
		ApprovedBy:      m.ApprovedBy,
		ApprovedAt:      m.ApprovedAt,
		RejectionReason: m.RejectionReason,
		CreatedAt:       m.CreatedAt,
		UpdatedAt:       m.UpdatedAt,
	}
}
