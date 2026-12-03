package checkin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	bkdomain "ticket-booking-system/internal/domain/booking"
	ckdomain "ticket-booking-system/internal/domain/checkin"
	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

var (
	ErrValidation    = errors.New("validation failed")
	ErrNotAuthorized = errors.New("you are not allowed to validate tickets")
)

const maxTokenLen = 200

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// Narrow interfaces. The existing repositories already satisfy them.
type StaffReader interface {
	GetByUserID(ctx context.Context, userID uuid.UUID) (*sfdomain.Staff, error)
	ListAssigned(ctx context.Context, eventID uuid.UUID) ([]*sfdomain.Staff, error)
}

type EventReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error)
}

type OrganizerReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error)
}

type Service struct {
	repo   ckdomain.Repository
	staff  StaffReader
	events EventReader
	orgs   OrganizerReader
	qr     tkdomain.QRCodec
	tx     TxManager
	now    func() time.Time
}

func NewService(
	repo ckdomain.Repository,
	staff StaffReader,
	events EventReader,
	orgs OrganizerReader,
	qr tkdomain.QRCodec,
	tx TxManager,
) *Service {
	return &Service{repo: repo, staff: staff, events: events, orgs: orgs, qr: qr, tx: tx, now: time.Now}
}

// Validate checks a scanned QR token and, if the ticket is good, redeems it.
//
// Authorization problems (not a scanner, inactive, organizer suspended) are
// errors and are not recorded. Every other outcome, accepted or rejected, is
// recorded as a check-in attempt and returned as a Result.
func (s *Service) Validate(ctx context.Context, actor Actor, rawToken string) (*Result, error) {
	if actor.Role != user.RoleScanner {
		return nil, ErrNotAuthorized
	}
	token := strings.TrimSpace(rawToken)
	if token == "" {
		return nil, fmt.Errorf("%w: qr_token is required", ErrValidation)
	}
	if len(token) > maxTokenLen {
		return nil, fmt.Errorf("%w: qr_token is too long", ErrValidation)
	}

	st, err := s.authorize(ctx, actor.UserID)
	if err != nil {
		return nil, err
	}

	now := s.now()
	hash := s.qr.Hash(token)

	info, err := s.repo.FindTicketByHash(ctx, hash)
	if errors.Is(err, ckdomain.ErrTicketNotFound) {
		return s.reject(ctx, st.ID, nil, hash, ckdomain.ReasonInvalidToken, now)
	}
	if err != nil {
		return nil, err
	}

	ev, err := s.events.GetByID(ctx, info.EventID)
	if err != nil {
		return nil, err
	}
	// A ticket of another organizer looks the same as an unknown token,
	// so a scanner learns nothing about other organizers' tickets.
	if ev.OrganizerID != st.OrganizerID {
		return s.reject(ctx, st.ID, nil, hash, ckdomain.ReasonInvalidToken, now)
	}

	assigned, err := s.isAssigned(ctx, ev.ID, st.ID)
	if err != nil {
		return nil, err
	}

	var reason ckdomain.Reason
	switch {
	case !assigned:
		reason = ckdomain.ReasonNotAssigned
	case ev.Status == evdomain.StatusCancelled:
		reason = ckdomain.ReasonEventCancelled
	case !ev.EndsAt.After(now):
		reason = ckdomain.ReasonEventEnded
	case info.BookingStatus != bkdomain.StatusConfirmed:
		reason = ckdomain.ReasonNotConfirmed
	case info.Status == tkdomain.StatusUsed:
		reason = ckdomain.ReasonAlreadyUsed
	case info.Status == tkdomain.StatusCancelled:
		reason = ckdomain.ReasonTicketCanceled
	}
	if reason != "" {
		return s.reject(ctx, st.ID, info, hash, reason, now)
	}

	redeemed := false
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		won, err := s.repo.Redeem(ctx, info.ID, st.ID, now)
		if err != nil {
			return err
		}
		if !won {
			return nil // another scanner got there first; nothing changed
		}
		redeemed = true
		id := info.ID
		return s.repo.RecordAttempt(ctx, &ckdomain.Attempt{
			TicketID: &id, ScannerStaffID: st.ID, Status: ckdomain.StatusSuccess,
			TokenHash: hash, ScannedAt: now,
		})
	})
	if err != nil {
		return nil, err
	}

	if !redeemed {
		// Lost the race. Re-read the ticket to give the accurate reason.
		cur, err := s.repo.FindTicketByHash(ctx, hash)
		if err != nil {
			return nil, err
		}
		why := ckdomain.ReasonAlreadyUsed
		if cur.Status == tkdomain.StatusCancelled {
			why = ckdomain.ReasonTicketCanceled
		}
		return s.reject(ctx, st.ID, cur, hash, why, now)
	}

	info.Status = tkdomain.StatusUsed
	info.UsedAt = &now
	return &Result{Valid: true, Ticket: info, ScannedAt: now}, nil
}

// authorize returns the scanner's staff row, or an error if this user may not scan.
func (s *Service) authorize(ctx context.Context, userID uuid.UUID) (*sfdomain.Staff, error) {
	st, err := s.staff.GetByUserID(ctx, userID)
	if errors.Is(err, sfdomain.ErrNotFound) {
		return nil, ErrNotAuthorized
	}
	if err != nil {
		return nil, err
	}
	if st.Type != sfdomain.TypeScanner {
		return nil, ckdomain.ErrNotScanner
	}
	if !st.Active {
		return nil, fmt.Errorf("%w: your staff account is inactive", ErrNotAuthorized)
	}
	org, err := s.orgs.GetByID(ctx, st.OrganizerID)
	if errors.Is(err, orgdomain.ErrNotFound) {
		return nil, ErrNotAuthorized
	}
	if err != nil {
		return nil, err
	}
	if org.Status != orgdomain.StatusApproved {
		return nil, fmt.Errorf("%w: your organizer account is not approved", ErrNotAuthorized)
	}
	return st, nil
}

func (s *Service) isAssigned(ctx context.Context, eventID, staffID uuid.UUID) (bool, error) {
	list, err := s.staff.ListAssigned(ctx, eventID)
	if err != nil {
		return false, err
	}
	for _, a := range list {
		if a.ID == staffID && a.Type == sfdomain.TypeScanner {
			return true, nil
		}
	}
	return false, nil
}

// reject records the failed scan and returns it as a normal result.
// The attempt is saved outside any transaction, so it is never rolled back.
func (s *Service) reject(
	ctx context.Context, staffID uuid.UUID, info *ckdomain.TicketInfo,
	hash string, reason ckdomain.Reason, now time.Time,
) (*Result, error) {
	a := &ckdomain.Attempt{
		ScannerStaffID: staffID, Status: ckdomain.StatusRejected,
		TokenHash: hash, Reason: reason, ScannedAt: now,
	}
	if info != nil {
		id := info.ID
		a.TicketID = &id
	}
	if err := s.repo.RecordAttempt(ctx, a); err != nil {
		return nil, err
	}
	return &Result{Valid: false, Reason: reason, Ticket: info, ScannedAt: now}, nil
}
