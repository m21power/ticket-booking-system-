package finance

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	evdomain "ticket-booking-system/internal/domain/event"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
)

var (
	ErrValidation           = errors.New("validation failed")
	ErrNotAuthorized        = errors.New("not allowed")
	ErrOrganizerNotApproved = errors.New("organizer account is not approved")
)

const (
	maxKeyLen   = 100
	maxNameLen  = 150
	maxNotesLen = 1000
)

var (
	amountPattern  = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)
	accountPattern = regexp.MustCompile(`^[A-Z0-9]{6,34}$`)
)

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type EventReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error)
}

type OrganizerReader interface {
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error)
	GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error)
}

type AccountCipher interface {
	Encrypt(plain string) (string, error)
}

type Service struct {
	ledger   fndomain.LedgerRepository
	accounts fndomain.AccountRepository
	payouts  fndomain.PayoutRepository
	events   EventReader
	orgs     OrganizerReader
	cipher   AccountCipher
	tx       TxManager
	now      func() time.Time
}

func NewService(
	ledger fndomain.LedgerRepository,
	accounts fndomain.AccountRepository,
	payouts fndomain.PayoutRepository,
	events EventReader,
	orgs OrganizerReader,
	cipher AccountCipher,
	tx TxManager,
) *Service {
	return &Service{
		ledger: ledger, accounts: accounts, payouts: payouts,
		events: events, orgs: orgs, cipher: cipher, tx: tx, now: time.Now,
	}
}

// RecordSale writes the sale record and its ledger entry.
// It MUST be called inside the transaction that confirms the sale.
func (s *Service) RecordSale(ctx context.Context, in fndomain.ConfirmedSale) error {
	ev, err := s.events.GetByID(ctx, in.EventID)
	if err != nil {
		return err
	}
	pct, err := s.ledger.ActiveFeePercentage(ctx, s.now())
	if errors.Is(err, fndomain.ErrFeeNotSet) {
		pct = fndomain.DefaultFeePercentage
	} else if err != nil {
		return err
	}
	rec := fndomain.NewSaleRecord(in.BookingID, ev.OrganizerID, in.Gross, pct, in.Currency)
	if err := s.ledger.CreateSale(ctx, rec); err != nil {
		return err
	}
	entry := rec.LedgerEntry(in.Collector)
	if entry == nil {
		return nil
	}
	return s.ledger.AppendEntry(ctx, entry)
}

func (s *Service) Balance(ctx context.Context, actor Actor) (fndomain.Balance, error) {
	org, err := s.mine(ctx, actor)
	if err != nil {
		return fndomain.Balance{}, err
	}
	return s.ledger.Balance(ctx, org.ID, fndomain.Currency)
}

func (s *Service) CreateAccount(ctx context.Context, actor Actor, in AccountInput) (*fndomain.PayoutAccount, error) {
	org, err := s.mine(ctx, actor)
	if err != nil {
		return nil, err
	}
	name, bank := strings.TrimSpace(in.AccountName), strings.TrimSpace(in.BankName)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return nil, fmt.Errorf("%w: account_name is required (max %d)", ErrValidation, maxNameLen)
	}
	if bank == "" || utf8.RuneCountInString(bank) > maxNameLen {
		return nil, fmt.Errorf("%w: bank_name is required (max %d)", ErrValidation, maxNameLen)
	}
	number := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(in.AccountNumber))
	if !accountPattern.MatchString(number) {
		return nil, fmt.Errorf("%w: account_number must be 6-34 letters or digits", ErrValidation)
	}
	encrypted, err := s.cipher.Encrypt(number)
	if err != nil {
		return nil, err
	}
	a := &fndomain.PayoutAccount{
		OrganizerID: org.ID, AccountName: name, BankName: bank,
		AccountNumberEncrypted: encrypted, Last4: number[len(number)-4:],
		IsDefault: in.IsDefault, Active: true,
	}
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if _, err := s.orgs.GetByIDForUpdate(ctx, org.ID); err != nil {
			return err
		}
		_, total, err := s.accounts.ListAccounts(ctx, org.ID, 1, 0)
		if err != nil {
			return err
		}
		if total == 0 {
			a.IsDefault = true
		}
		if a.IsDefault {
			if err := s.accounts.ClearDefaultAccount(ctx, org.ID); err != nil {
				return err
			}
		}
		return s.accounts.CreateAccount(ctx, a)
	})
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Service) ListAccounts(ctx context.Context, actor Actor, q PageQuery) (*Page[*fndomain.PayoutAccount], error) {
	org, err := s.mine(ctx, actor)
	if err != nil {
		return nil, err
	}
	q = q.normalize()
	items, total, err := s.accounts.ListAccounts(ctx, org.ID, q.PageSize, q.offset())
	if err != nil {
		return nil, err
	}
	return &Page[*fndomain.PayoutAccount]{Items: items, Page: q.Page, PageSize: q.PageSize, Total: total}, nil
}

// RequestPayout reserves funds. The organizer row lock serializes requests,
// so two of them cannot spend the same balance.
func (s *Service) RequestPayout(ctx context.Context, actor Actor, in PayoutInput) (*fndomain.Payout, error) {
	org, err := s.mine(ctx, actor)
	if err != nil {
		return nil, err
	}
	if in.AccountID == uuid.Nil {
		return nil, fmt.Errorf("%w: payout_account_id is required", ErrValidation)
	}
	amount, err := parseAmount(in.Amount)
	if err != nil {
		return nil, err
	}
	var key *string
	if k := strings.TrimSpace(in.IdempotencyKey); k != "" {
		if len(k) > maxKeyLen {
			return nil, fmt.Errorf("%w: Idempotency-Key is too long (max %d)", ErrValidation, maxKeyLen)
		}
		key = &k
	}

	var out *fndomain.Payout
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		locked, err := s.orgs.GetByIDForUpdate(ctx, org.ID)
		if err != nil {
			return err
		}
		if key != nil {
			prev, err := s.payouts.GetPayoutByKey(ctx, org.ID, *key)
			if err == nil {
				if prev.AccountID != in.AccountID || !prev.Amount.Equal(amount) {
					return fndomain.ErrKeyReused
				}
				out = prev
				return nil
			}
			if !errors.Is(err, fndomain.ErrPayoutNotFound) {
				return err
			}
		}
		if locked.Status != orgdomain.StatusApproved {
			return ErrOrganizerNotApproved
		}
		account, err := s.accounts.GetAccount(ctx, org.ID, in.AccountID)
		if err != nil {
			return err
		}
		if !account.Active {
			return fndomain.ErrAccountNotFound
		}
		bal, err := s.ledger.Balance(ctx, org.ID, fndomain.Currency)
		if err != nil {
			return err
		}
		if amount.GreaterThan(bal.Available()) {
			return fndomain.ErrInsufficientFunds
		}
		p := &fndomain.Payout{
			OrganizerID: org.ID, AccountID: account.ID, Amount: amount,
			Currency: fndomain.Currency, Status: fndomain.PayoutPending,
			IdempotencyKey: key, RequestedAt: s.now(), Account: account,
		}
		if err := s.payouts.CreatePayout(ctx, p); err != nil {
			return err
		}
		out = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) ListMyPayouts(ctx context.Context, actor Actor, q PayoutQuery) (*Page[*fndomain.Payout], error) {
	org, err := s.mine(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.list(ctx, &org.ID, q)
}

func (s *Service) ListAllPayouts(ctx context.Context, actor Actor, q PayoutQuery) (*Page[*fndomain.Payout], error) {
	if actor.Role != user.RoleAdmin {
		return nil, ErrNotAuthorized
	}
	return s.list(ctx, nil, q)
}

// Approve debits the ledger exactly once. The bank transfer is simulated.
func (s *Service) Approve(ctx context.Context, actor Actor, id uuid.UUID, notes string) (*fndomain.Payout, error) {
	review, err := s.review(actor, fndomain.PayoutApproved, notes)
	if err != nil {
		return nil, err
	}
	return s.resolve(ctx, id, review, func(ctx context.Context, p *fndomain.Payout, org *orgdomain.Organizer) error {
		if org.Status != orgdomain.StatusApproved {
			return ErrOrganizerNotApproved
		}
		bal, err := s.ledger.Balance(ctx, p.OrganizerID, p.Currency)
		if err != nil {
			return err
		}
		if p.Amount.GreaterThan(bal.Ledger) {
			return fndomain.ErrInsufficientFunds
		}
		payoutID := p.ID
		if err := s.ledger.AppendEntry(ctx, &fndomain.LedgerEntry{
			OrganizerID: p.OrganizerID, PayoutRequestID: &payoutID,
			Type: fndomain.EntryPayoutDebit, Amount: p.Amount, Currency: p.Currency,
			Description: "Payout to organizer", IdempotencyKey: "payout-debit:" + p.ID.String(),
		}); err != nil {
			return err
		}
		return s.payouts.CreatePayoutTransaction(ctx, &fndomain.PayoutTransaction{
			PayoutRequestID: p.ID, Reference: "PAYOUT-" + uuid.NewString(),
			Amount: p.Amount, ProcessedAt: review.At,
		})
	})
}

// Reject releases the reservation: only PENDING requests reserve funds.
func (s *Service) Reject(ctx context.Context, actor Actor, id uuid.UUID, reason string) (*fndomain.Payout, error) {
	review, err := s.review(actor, fndomain.PayoutRejected, reason)
	if err != nil {
		return nil, err
	}
	if review.Notes == nil {
		return nil, fmt.Errorf("%w: reason is required", ErrValidation)
	}
	return s.resolve(ctx, id, review, nil)
}

func (s *Service) review(actor Actor, to fndomain.PayoutStatus, notes string) (fndomain.Review, error) {
	r := fndomain.Review{To: to, ReviewerID: actor.UserID, At: s.now()}
	if actor.Role != user.RoleAdmin {
		return r, ErrNotAuthorized
	}
	n := strings.TrimSpace(notes)
	if utf8.RuneCountInString(n) > maxNotesLen {
		return r, fmt.Errorf("%w: notes are too long (max %d)", ErrValidation, maxNotesLen)
	}
	if n != "" {
		r.Notes = &n
	}
	return r, nil
}

func (s *Service) resolve(
	ctx context.Context,
	id uuid.UUID,
	review fndomain.Review,
	then func(context.Context, *fndomain.Payout, *orgdomain.Organizer) error,
) (*fndomain.Payout, error) {
	var out *fndomain.Payout
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		p, err := s.payouts.GetPayout(ctx, id)
		if err != nil {
			return err
		}
		org, err := s.orgs.GetByIDForUpdate(ctx, p.OrganizerID)
		if err != nil {
			return err
		}
		won, err := s.payouts.ResolvePayoutIfPending(ctx, id, review)
		if err != nil {
			return err
		}
		if !won {
			return fndomain.ErrNotPending
		}
		if then != nil {
			if err := then(ctx, p, org); err != nil {
				return err
			}
		}
		out, err = s.payouts.GetPayout(ctx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) list(ctx context.Context, orgID *uuid.UUID, q PayoutQuery) (*Page[*fndomain.Payout], error) {
	page := q.PageQuery.normalize()
	f := fndomain.PayoutFilter{OrganizerID: orgID, Limit: page.PageSize, Offset: page.offset()}
	if q.Status != "" {
		st := fndomain.PayoutStatus(strings.ToUpper(q.Status))
		if !st.Valid() {
			return nil, fmt.Errorf("%w: unknown status", ErrValidation)
		}
		f.Status = &st
	}
	items, total, err := s.payouts.ListPayouts(ctx, f)
	if err != nil {
		return nil, err
	}
	return &Page[*fndomain.Payout]{Items: items, Page: page.Page, PageSize: page.PageSize, Total: total}, nil
}

func (s *Service) mine(ctx context.Context, actor Actor) (*orgdomain.Organizer, error) {
	if actor.Role != user.RoleOrganizer {
		return nil, ErrNotAuthorized
	}
	return s.orgs.GetByOwnerID(ctx, actor.UserID)
}

func parseAmount(raw string) (decimal.Decimal, error) {
	invalid := fmt.Errorf("%w: amount must be a positive number with at most 2 decimals", ErrValidation)
	v := strings.TrimSpace(raw)
	if !amountPattern.MatchString(v) {
		return decimal.Zero, invalid
	}
	d, err := decimal.NewFromString(v)
	if err != nil || !d.IsPositive() {
		return decimal.Zero, invalid
	}
	return d, nil
}
