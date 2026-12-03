package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	fndomain "ticket-booking-system/internal/domain/finance"
	"ticket-booking-system/internal/infrastructure/persistence/models"
	"ticket-booking-system/internal/infrastructure/persistence/postgres"
)

type FinanceRepository struct {
	db *gorm.DB
}

func NewFinanceRepository(db *gorm.DB) *FinanceRepository {
	return &FinanceRepository{db: db}
}

var (
	_ fndomain.LedgerRepository  = (*FinanceRepository)(nil)
	_ fndomain.AccountRepository = (*FinanceRepository)(nil)
	_ fndomain.PayoutRepository  = (*FinanceRepository)(nil)
)

func (r *FinanceRepository) conn(ctx context.Context) *gorm.DB {
	return postgres.DBFromContext(ctx, r.db).WithContext(ctx)
}

// insert skips conflicting rows and returns dup, so the transaction stays usable.
func (r *FinanceRepository) insert(ctx context.Context, model any, dup error) error {
	res := r.conn(ctx).Clauses(clause.OnConflict{DoNothing: true}).
		Omit(clause.Associations).Create(model)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return dup
	}
	return nil
}

func (r *FinanceRepository) ActiveFeePercentage(ctx context.Context, at time.Time) (decimal.Decimal, error) {
	var rows []models.PlatformFeeSetting
	err := r.conn(ctx).
		Where("is_active = ? AND effective_from <= ? AND (effective_until IS NULL OR effective_until > ?)", true, at, at).
		Order("effective_from DESC").Limit(1).Find(&rows).Error
	if err != nil {
		return decimal.Zero, err
	}
	if len(rows) == 0 {
		return decimal.Zero, fndomain.ErrFeeNotSet
	}
	return rows[0].FeePercentage, nil
}

func (r *FinanceRepository) CreateSale(ctx context.Context, s *fndomain.SaleRecord) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	m := &models.SaleFinancial{
		ID: s.ID, BookingID: s.BookingID, OrganizerID: s.OrganizerID,
		GrossAmount: s.Gross, PlatformFeePercentage: s.FeePercentage,
		PlatformFeeAmount: s.Fee, OrganizerNetAmount: s.Net, Currency: s.Currency,
	}
	if err := r.insert(ctx, m, fndomain.ErrDuplicateSale); err != nil {
		return err
	}
	s.CreatedAt = m.CreatedAt
	return nil
}

func (r *FinanceRepository) AppendEntry(ctx context.Context, e *fndomain.LedgerEntry) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	desc := e.Description
	m := &models.FinancialTransaction{
		ID: e.ID, OrganizerID: e.OrganizerID, BookingID: e.BookingID,
		PayoutRequestID: e.PayoutRequestID, EntryType: models.FinancialEntryType(e.Type),
		Amount: e.Amount, Currency: e.Currency, Description: &desc,
		IdempotencyKey: e.IdempotencyKey,
	}
	if err := r.insert(ctx, m, fndomain.ErrDuplicateEntry); err != nil {
		return err
	}
	e.CreatedAt = m.CreatedAt
	return nil
}

func (r *FinanceRepository) Balance(ctx context.Context, organizerID uuid.UUID, currency string) (fndomain.Balance, error) {
	b := fndomain.Balance{Currency: currency}
	// One statement, so both numbers come from the same snapshot.
	err := r.conn(ctx).Raw(`SELECT
		(SELECT COALESCE(SUM(CASE WHEN entry_type IN ('SALE_CREDIT','ADJUSTMENT_CREDIT')
			THEN amount ELSE -amount END), 0)
		 FROM financial_transactions WHERE organizer_id = ? AND currency = ?),
		(SELECT COALESCE(SUM(requested_amount), 0)
		 FROM payout_requests WHERE organizer_id = ? AND currency = ? AND status = 'PENDING')`,
		organizerID, currency, organizerID, currency,
	).Row().Scan(&b.Ledger, &b.Reserved)
	return b, err
}

func (r *FinanceRepository) CreateAccount(ctx context.Context, a *fndomain.PayoutAccount) error {
	if a.ID == uuid.Nil {
		a.ID = uuid.New()
	}
	m := &models.PayoutAccount{
		ID: a.ID, OrganizerID: a.OrganizerID, AccountName: a.AccountName, BankName: a.BankName,
		AccountNumberEncrypted: a.AccountNumberEncrypted, Last4: a.Last4,
		IsDefault: a.IsDefault, IsActive: a.Active,
	}
	if err := r.conn(ctx).Omit(clause.Associations).Create(m).Error; err != nil {
		return err
	}
	a.CreatedAt = m.CreatedAt
	return nil
}

func (r *FinanceRepository) GetAccount(ctx context.Context, organizerID, id uuid.UUID) (*fndomain.PayoutAccount, error) {
	var m models.PayoutAccount
	err := r.conn(ctx).Where("id = ? AND organizer_id = ?", id, organizerID).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fndomain.ErrAccountNotFound
	}
	if err != nil {
		return nil, err
	}
	return payoutAccountToDomain(&m), nil
}

func (r *FinanceRepository) ListAccounts(ctx context.Context, organizerID uuid.UUID, limit, offset int) ([]*fndomain.PayoutAccount, int64, error) {
	query := func() *gorm.DB {
		return r.conn(ctx).Model(&models.PayoutAccount{}).Where("organizer_id = ?", organizerID)
	}
	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []models.PayoutAccount
	if err := query().Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*fndomain.PayoutAccount, 0, len(rows))
	for i := range rows {
		out = append(out, payoutAccountToDomain(&rows[i]))
	}
	return out, total, nil
}

func (r *FinanceRepository) ClearDefaultAccount(ctx context.Context, organizerID uuid.UUID) error {
	return r.conn(ctx).Model(&models.PayoutAccount{}).
		Where("organizer_id = ? AND is_default = ?", organizerID, true).
		Update("is_default", false).Error
}

func (r *FinanceRepository) CreatePayout(ctx context.Context, p *fndomain.Payout) error {
	if p.ID == uuid.Nil {
		p.ID = uuid.New()
	}
	m := &models.PayoutRequest{
		ID: p.ID, OrganizerID: p.OrganizerID, PayoutAccountID: p.AccountID,
		RequestedAmount: p.Amount, Currency: p.Currency,
		Status: models.PayoutStatus(p.Status), IdempotencyKey: p.IdempotencyKey,
		RequestedAt: p.RequestedAt,
	}
	return r.insert(ctx, m, fndomain.ErrDuplicateRequest)
}

func (r *FinanceRepository) GetPayout(ctx context.Context, id uuid.UUID) (*fndomain.Payout, error) {
	return r.firstPayout(ctx, "id = ?", id)
}

func (r *FinanceRepository) GetPayoutByKey(ctx context.Context, organizerID uuid.UUID, key string) (*fndomain.Payout, error) {
	return r.firstPayout(ctx, "organizer_id = ? AND idempotency_key = ?", organizerID, key)
}

func (r *FinanceRepository) firstPayout(ctx context.Context, where string, args ...any) (*fndomain.Payout, error) {
	var m models.PayoutRequest
	err := r.conn(ctx).Preload("PayoutAccount").Preload("Transactions").
		Where(where, args...).First(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fndomain.ErrPayoutNotFound
	}
	if err != nil {
		return nil, err
	}
	return payoutToDomain(&m), nil
}

func (r *FinanceRepository) ListPayouts(ctx context.Context, f fndomain.PayoutFilter) ([]*fndomain.Payout, int64, error) {
	query := func() *gorm.DB {
		q := r.conn(ctx).Model(&models.PayoutRequest{})
		if f.OrganizerID != nil {
			q = q.Where("organizer_id = ?", *f.OrganizerID)
		}
		if f.Status != nil {
			q = q.Where("status = ?", string(*f.Status))
		}
		return q
	}
	var total int64
	if err := query().Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []models.PayoutRequest
	err := query().Preload("PayoutAccount").Preload("Transactions").
		Order("requested_at DESC, id").Limit(f.Limit).Offset(f.Offset).Find(&rows).Error
	if err != nil {
		return nil, 0, err
	}
	out := make([]*fndomain.Payout, 0, len(rows))
	for i := range rows {
		out = append(out, payoutToDomain(&rows[i]))
	}
	return out, total, nil
}

func (r *FinanceRepository) ResolvePayoutIfPending(ctx context.Context, id uuid.UUID, rv fndomain.Review) (bool, error) {
	res := r.conn(ctx).Model(&models.PayoutRequest{}).
		Where("id = ? AND status = ?", id, string(fndomain.PayoutPending)).
		Updates(map[string]any{
			"status":      string(rv.To),
			"reviewed_by": rv.ReviewerID,
			"reviewed_at": rv.At,
			"admin_notes": rv.Notes,
			"updated_at":  rv.At,
		})
	return res.RowsAffected == 1, res.Error
}

func (r *FinanceRepository) CreatePayoutTransaction(ctx context.Context, t *fndomain.PayoutTransaction) error {
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	processed := t.ProcessedAt
	m := &models.PayoutTransaction{
		ID: t.ID, PayoutRequestID: t.PayoutRequestID, TransactionReference: t.Reference,
		Amount: t.Amount, Status: models.PayoutTransactionCompleted, ProcessedAt: &processed,
	}
	return r.insert(ctx, m, fndomain.ErrNotPending)
}

func payoutAccountToDomain(m *models.PayoutAccount) *fndomain.PayoutAccount {
	return &fndomain.PayoutAccount{
		ID: m.ID, OrganizerID: m.OrganizerID, AccountName: m.AccountName, BankName: m.BankName,
		AccountNumberEncrypted: m.AccountNumberEncrypted, Last4: m.Last4,
		IsDefault: m.IsDefault, Active: m.IsActive, CreatedAt: m.CreatedAt,
	}
}

func payoutToDomain(m *models.PayoutRequest) *fndomain.Payout {
	p := &fndomain.Payout{
		ID: m.ID, OrganizerID: m.OrganizerID, AccountID: m.PayoutAccountID,
		Amount: m.RequestedAmount, Currency: m.Currency,
		Status: fndomain.PayoutStatus(m.Status), IdempotencyKey: m.IdempotencyKey,
		RequestedAt: m.RequestedAt, ReviewedBy: m.ReviewedBy, ReviewedAt: m.ReviewedAt,
		AdminNotes: m.AdminNotes,
	}
	if m.PayoutAccount.ID != uuid.Nil {
		p.Account = payoutAccountToDomain(&m.PayoutAccount)
	}
	if len(m.Transactions) > 0 {
		ref := m.Transactions[0].TransactionReference
		p.TransactionReference = &ref
	}
	return p
}
