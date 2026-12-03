package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

var _ sfdomain.Repository = (*StaffRepository)(nil)

type StaffRepository struct {
	db *gorm.DB
}

func NewStaffRepository(db *gorm.DB) *StaffRepository {
	return &StaffRepository{db: db}
}

const staffSelect = `s.id, s.organizer_id, s.user_id, s.staff_type, s.active, s.created_by,
	s.created_at, u.full_name, u.phone`

type staffRow struct {
	ID          uuid.UUID `gorm:"column:id"`
	OrganizerID uuid.UUID `gorm:"column:organizer_id"`
	UserID      uuid.UUID `gorm:"column:user_id"`
	StaffType   string    `gorm:"column:staff_type"`
	Active      bool      `gorm:"column:active"`
	CreatedBy   uuid.UUID `gorm:"column:created_by"`
	CreatedAt   time.Time `gorm:"column:created_at"`
	FullName    string    `gorm:"column:full_name"`
	Phone       *string   `gorm:"column:phone"`
}

func (x staffRow) toDomain() *sfdomain.Staff {
	return &sfdomain.Staff{
		ID: x.ID, OrganizerID: x.OrganizerID, UserID: x.UserID, Type: sfdomain.Type(x.StaffType),
		Active: x.Active, CreatedBy: x.CreatedBy, FullName: x.FullName, Phone: x.Phone, CreatedAt: x.CreatedAt,
	}
}

func (r *StaffRepository) joined(ctx context.Context) *gorm.DB {
	return postgres.DBFromContext(ctx, r.db).Table("organizer_staff AS s").
		Joins("JOIN users u ON u.id = s.user_id")
}

func (r *StaffRepository) Create(ctx context.Context, s *sfdomain.Staff) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	m := models.OrganizerStaff{
		ID: s.ID, OrganizerID: s.OrganizerID, UserID: s.UserID,
		StaffType: models.StaffType(s.Type), CreatedBy: s.CreatedBy, Active: s.Active,
	}
	if err := postgres.DBFromContext(ctx, r.db).Omit(clause.Associations).Create(&m).Error; err != nil {
		return err
	}
	s.CreatedAt = m.CreatedAt
	return nil
}

func (r *StaffRepository) GetByID(ctx context.Context, id uuid.UUID) (*sfdomain.Staff, error) {
	var rows []staffRow
	err := r.joined(ctx).Select(staffSelect).Where("s.id = ?", id).Limit(1).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, sfdomain.ErrNotFound
	}
	return rows[0].toDomain(), nil
}

func (r *StaffRepository) ListByOrganizer(ctx context.Context, organizerID uuid.UUID, limit, offset int) ([]*sfdomain.Staff, int64, error) {
	var total int64
	if err := postgres.DBFromContext(ctx, r.db).Model(&models.OrganizerStaff{}).
		Where("organizer_id = ?", organizerID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []staffRow
	err := r.joined(ctx).Select(staffSelect).
		Where("s.organizer_id = ?", organizerID).
		Order("s.created_at DESC, s.id").Limit(limit).Offset(offset).Scan(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	return toStaffList(rows), total, nil
}

func (r *StaffRepository) SetActive(ctx context.Context, id uuid.UUID, active bool) error {
	res := postgres.DBFromContext(ctx, r.db).Model(&models.OrganizerStaff{}).
		Where("id = ?", id).
		Updates(map[string]any{"active": active, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return sfdomain.ErrNotFound
	}
	return nil
}

func (r *StaffRepository) Assign(ctx context.Context, eventID, staffID uuid.UUID, t sfdomain.Type) error {
	db := postgres.DBFromContext(ctx, r.db).Clauses(clause.OnConflict{DoNothing: true})
	if t == sfdomain.TypeScanner {
		return db.Create(&models.EventScannerAssignment{
			ID: uuid.New(), EventID: eventID, OrganizerStaffID: staffID}).Error
	}
	return db.Create(&models.EventPOSAssignment{
		ID: uuid.New(), EventID: eventID, OrganizerStaffID: staffID}).Error
}

func (r *StaffRepository) Unassign(ctx context.Context, eventID, staffID uuid.UUID, t sfdomain.Type) (bool, error) {
	db := postgres.DBFromContext(ctx, r.db).Where("event_id = ? AND organizer_staff_id = ?", eventID, staffID)
	var res *gorm.DB
	if t == sfdomain.TypeScanner {
		res = db.Delete(&models.EventScannerAssignment{})
	} else {
		res = db.Delete(&models.EventPOSAssignment{})
	}
	return res.RowsAffected > 0, res.Error
}

func (r *StaffRepository) ListAssigned(ctx context.Context, eventID uuid.UUID) ([]*sfdomain.Staff, error) {
	var rows []staffRow
	err := postgres.DBFromContext(ctx, r.db).Raw(`
		SELECT `+staffSelect+`
		  FROM organizer_staff s
		  JOIN users u ON u.id = s.user_id
		 WHERE s.id IN (
		       SELECT organizer_staff_id FROM event_pos_assignments     WHERE event_id = ?
		       UNION
		       SELECT organizer_staff_id FROM event_scanner_assignments WHERE event_id = ?)
		 ORDER BY s.staff_type, u.full_name, s.id`, eventID, eventID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	return toStaffList(rows), nil
}

func toStaffList(rows []staffRow) []*sfdomain.Staff {
	out := make([]*sfdomain.Staff, 0, len(rows))
	for _, x := range rows {
		out = append(out, x.toDomain())
	}
	return out
}

// GetByUserID finds the staff row of a logged-in user (one row per user).
func (r *StaffRepository) GetByUserID(ctx context.Context, userID uuid.UUID) (*sfdomain.Staff, error) {
	var rows []staffRow
	err := r.joined(ctx).Select(staffSelect).Where("s.user_id = ?", userID).Limit(1).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, sfdomain.ErrNotFound
	}
	return rows[0].toDomain(), nil
}
