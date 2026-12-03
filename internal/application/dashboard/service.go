package dashboard

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	dbdomain "ticket-booking-system/internal/domain/dashboard"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/domain/user"
)

var (
	ErrNoProfile = errors.New("no organizer or staff profile for this account")
	ErrRole      = errors.New("unsupported role")
)

const currency = "ETB"

type OrganizerLookup interface {
	GetByOwnerID(ctx context.Context, owner uuid.UUID) (*orgdomain.Organizer, error)
}
type StaffLookup interface {
	GetByUserID(ctx context.Context, userID uuid.UUID) (*sfdomain.Staff, error)
}
type BalanceReader interface {
	Balance(ctx context.Context, organizerID uuid.UUID, currency string) (fndomain.Balance, error)
}

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type Service struct {
	reader   dbdomain.Reader
	balances BalanceReader
	orgs     OrganizerLookup
	staff    StaffLookup
	now      func() time.Time
}

func NewService(r dbdomain.Reader, b BalanceReader, o OrganizerLookup, s StaffLookup) *Service {
	return &Service{reader: r, balances: b, orgs: o, staff: s, now: time.Now}
}

// "Today" means today in Ethiopia (UTC+3).
func (s *Service) dayStart() time.Time {
	eat := time.FixedZone("EAT", 3*3600)
	n := s.now().In(eat)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, eat)
}

func (s *Service) Get(ctx context.Context, a Actor) (*dbdomain.Dashboard, error) {
	out := &dbdomain.Dashboard{Role: string(a.Role)}
	var err error

	switch a.Role {
	case user.RoleAdmin:
		out.Admin, err = s.reader.AdminStats(ctx)

	case user.RoleAttendee:
		out.Attendee, err = s.reader.AttendeeStats(ctx, a.UserID)

	case user.RoleOrganizer:
		org, e := s.orgs.GetByOwnerID(ctx, a.UserID)
		if errors.Is(e, orgdomain.ErrNotFound) {
			return nil, ErrNoProfile
		}
		if e != nil {
			return nil, e
		}
		if out.Organizer, err = s.reader.OrganizerStats(ctx, org.ID); err != nil {
			return nil, err
		}
		bal, e := s.balances.Balance(ctx, org.ID, currency)
		if e != nil {
			return nil, e
		}
		out.Organizer.LedgerBalance = bal.Ledger
		out.Organizer.ReservedForPayouts = bal.Reserved
		out.Organizer.AvailableBalance = bal.Ledger.Sub(bal.Reserved)

	case user.RolePOS, user.RoleScanner:
		st, e := s.staff.GetByUserID(ctx, a.UserID)
		if errors.Is(e, sfdomain.ErrNotFound) {
			return nil, ErrNoProfile
		}
		if e != nil {
			return nil, e
		}
		if a.Role == user.RolePOS {
			out.POS, err = s.reader.POSStats(ctx, st.ID, s.dayStart())
		} else {
			out.Scanner, err = s.reader.ScannerStats(ctx, st.ID, s.dayStart())
		}

	default:
		return nil, ErrRole
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}
