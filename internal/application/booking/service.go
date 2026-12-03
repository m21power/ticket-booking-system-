package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	bkdomain "ticket-booking-system/internal/domain/booking"
	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	"ticket-booking-system/internal/domain/user"
)

var ErrValidation = errors.New("validation failed")

const (
	ReservationTTL  = 15 * time.Minute
	maxLines        = 20
	maxKeyLen       = 100
	defaultCurrency = "ETB"
)

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// Narrow read interfaces. The existing repositories already satisfy them.
type EventReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error)
}

type UserReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*user.User, error)
}

type OrganizerReader interface {
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error)
}

type Service struct {
	bookings  bkdomain.Repository
	inventory bkdomain.InventoryRepository
	events    EventReader
	users     UserReader
	orgs      OrganizerReader
	tx        TxManager
	now       func() time.Time
}

func NewService(
	bookings bkdomain.Repository,
	inventory bkdomain.InventoryRepository,
	events EventReader,
	users UserReader,
	orgs OrganizerReader,
	tx TxManager,
) *Service {
	return &Service{
		bookings: bookings, inventory: inventory, events: events,
		users: users, orgs: orgs, tx: tx, now: time.Now,
	}
}

// ---------- create ----------

func (s *Service) Create(ctx context.Context, attendeeID uuid.UUID, in CreateInput) (*bkdomain.Booking, error) {
	if in.EventID == uuid.Nil {
		return nil, fmt.Errorf("%w: event_id is required", ErrValidation)
	}
	lines, err := validateLines(in.Items)
	if err != nil {
		return nil, err
	}
	key, err := normalizeKey(in.IdempotencyKey)
	if err != nil {
		return nil, err
	}

	// Replay: same attendee + same key returns the original booking.
	if key != nil {
		b, err := s.bookings.GetByIdempotencyKey(ctx, attendeeID, *key)
		if err == nil {
			return b, nil
		}
		if !errors.Is(err, bkdomain.ErrNotFound) {
			return nil, err
		}
	}

	u, err := s.users.GetByID(ctx, attendeeID)
	if err != nil {
		return nil, err
	}
	ev, err := s.events.GetByID(ctx, in.EventID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if ev.Status != evdomain.StatusPublished || !ev.EndsAt.After(now) {
		return nil, bkdomain.ErrEventNotOnSale
	}

	var created *bkdomain.Booking
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		b, err := s.build(ctx, ev, u, lines, key, now)
		if err != nil {
			return err
		}
		// Insert first: a duplicate idempotency key fails here, before we
		// touch any stock rows.
		if err := s.bookings.Create(ctx, b); err != nil {
			return err
		}
		if err := s.inventory.Reserve(ctx, b.ReserveItems()); err != nil {
			return err
		}
		created = b
		return nil
	})
	if err != nil {
		// A concurrent request with the same key won the race. Its booking
		// is the answer; our transaction (and any reservation) rolled back.
		if errors.Is(err, bkdomain.ErrDuplicateRequest) && key != nil {
			return s.bookings.GetByIdempotencyKey(ctx, attendeeID, *key)
		}
		return nil, err
	}
	return created, nil
}

func (s *Service) build(
	ctx context.Context, ev *evdomain.Event, u *user.User,
	lines []ItemInput, key *string, now time.Time,
) (*bkdomain.Booking, error) {
	ids := make([]uuid.UUID, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.TicketTypeID)
	}
	types, err := s.inventory.GetTypes(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]bkdomain.TicketTypeInfo, len(types))
	for _, t := range types {
		byID[t.ID] = t
	}

	items := make([]bkdomain.Item, 0, len(lines))
	subtotal := decimal.Zero
	for _, l := range lines {
		t, ok := byID[l.TicketTypeID]
		if !ok || t.EventID != ev.ID {
			return nil, bkdomain.ErrTicketNotFound
		}
		if !t.OnSale(now) {
			return nil, bkdomain.ErrTicketNotOnSale
		}
		if l.Quantity > t.MaxPerPurchase {
			return nil, fmt.Errorf("%w: at most %d tickets of %q per purchase",
				bkdomain.ErrInvalidQuantity, t.MaxPerPurchase, t.Name)
		}
		line := t.Price.Mul(decimal.NewFromInt(int64(l.Quantity)))
		subtotal = subtotal.Add(line)
		items = append(items, bkdomain.Item{
			TicketTypeID: t.ID, Quantity: l.Quantity, UnitPrice: t.Price, Subtotal: line,
		})
	}

	expires := now.Add(ReservationTTL)
	attendee := u.ID
	return &bkdomain.Booking{
		Reference:            bkdomain.NewReference(),
		AttendeeID:           &attendee,
		EventID:              ev.ID,
		Channel:              bkdomain.ChannelOnline,
		CustomerName:         u.FullName,
		CustomerPhone:        u.Phone,
		CustomerEmail:        u.Email,
		Status:               bkdomain.StatusPending,
		Subtotal:             subtotal,
		Total:                subtotal,
		Currency:             defaultCurrency,
		ReservationExpiresAt: &expires,
		IdempotencyKey:       key,
		Items:                items,
	}, nil
}

// ---------- reading ----------

func (s *Service) Get(ctx context.Context, actor Actor, id uuid.UUID) (*bkdomain.Booking, error) {
	b, err := s.bookings.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.canAccess(ctx, actor, b)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, bkdomain.ErrNotFound // hide existence
	}
	return b, nil
}

// List returns the bookings the actor may see:
// attendee = own, organizer = bookings of own events, admin = all.
func (s *Service) List(ctx context.Context, actor Actor, in ListInput) (*ListResult, error) {
	page, size := in.Page, in.PageSize
	if page < 1 {
		page = 1
	}
	if size < 1 {
		size = 20
	}
	if size > 100 {
		size = 100
	}

	f := bkdomain.ListFilter{EventID: in.EventID, Limit: size, Offset: (page - 1) * size}
	if in.Status != "" {
		st := bkdomain.Status(strings.ToUpper(in.Status))
		if !validStatus(st) {
			return nil, fmt.Errorf("%w: unknown status %q", ErrValidation, in.Status)
		}
		f.Status = &st
	}

	empty := &ListResult{Items: []*bkdomain.Booking{}, Page: page, PageSize: size}
	switch actor.Role {
	case user.RoleAdmin:
		// no extra filter
	case user.RoleAttendee:
		id := actor.UserID
		f.AttendeeID = &id
	case user.RoleOrganizer:
		org, err := s.orgs.GetByOwnerID(ctx, actor.UserID)
		if errors.Is(err, orgdomain.ErrNotFound) {
			return empty, nil
		}
		if err != nil {
			return nil, err
		}
		id := org.ID
		f.OrganizerID = &id
	default:
		return empty, nil
	}

	items, total, err := s.bookings.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return &ListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (s *Service) canAccess(ctx context.Context, a Actor, b *bkdomain.Booking) (bool, error) {
	switch a.Role {
	case user.RoleAdmin:
		return true, nil
	case user.RoleAttendee:
		return b.AttendeeID != nil && *b.AttendeeID == a.UserID, nil
	case user.RoleOrganizer:
		org, err := s.orgs.GetByOwnerID(ctx, a.UserID)
		if errors.Is(err, orgdomain.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		ev, err := s.events.GetByID(ctx, b.EventID)
		if err != nil {
			return false, err
		}
		return ev.OrganizerID == org.ID, nil
	}
	return false, nil
}

// ---------- cancel and expire ----------

// Cancel lets the attendee who owns a PENDING booking release it.
func (s *Service) Cancel(ctx context.Context, actor Actor, id uuid.UUID) (*bkdomain.Booking, error) {
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		b, err := s.bookings.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if b.AttendeeID == nil || *b.AttendeeID != actor.UserID {
			return bkdomain.ErrNotFound // hide existence
		}
		// Only the caller whose UPDATE changes a row may release stock.
		changed, err := s.bookings.UpdateStatusIfPending(ctx, id, bkdomain.StatusCancelled, s.now())
		if err != nil {
			return err
		}
		if !changed {
			return fmt.Errorf("%w: booking is no longer pending", bkdomain.ErrInvalidTransition)
		}
		return s.inventory.Release(ctx, b.ReserveItems())
	})
	if err != nil {
		return nil, err
	}
	return s.bookings.GetByID(ctx, id)
}

// ExpireDue releases PENDING bookings whose reservation time has passed.
// Each booking runs in its own transaction, so one failure never blocks the rest.
// It returns how many bookings were expired.
func (s *Service) ExpireDue(ctx context.Context, batch int) (int, error) {
	now := s.now()
	ids, err := s.bookings.ListExpiredPending(ctx, now, batch)
	if err != nil {
		return 0, err
	}
	var (
		n    int
		errs []error
	)
	for _, id := range ids {
		ok, err := s.expireOne(ctx, id, now)
		if err != nil {
			errs = append(errs, fmt.Errorf("expire %s: %w", id, err))
			continue
		}
		if ok {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (s *Service) expireOne(ctx context.Context, id uuid.UUID, now time.Time) (bool, error) {
	expired := false
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		b, err := s.bookings.GetByID(ctx, id)
		if err != nil {
			return err
		}
		if !b.IsExpired(now) {
			return nil // paid or cancelled since we listed it
		}
		changed, err := s.bookings.UpdateStatusIfPending(ctx, id, bkdomain.StatusExpired, now)
		if err != nil || !changed {
			return err
		}
		if err := s.inventory.Release(ctx, b.ReserveItems()); err != nil {
			return err
		}
		expired = true
		return nil
	})
	return expired, err
}

// ---------- validation helpers ----------

func validateLines(in []ItemInput) ([]ItemInput, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("%w: items are required", ErrValidation)
	}
	if len(in) > maxLines {
		return nil, fmt.Errorf("%w: at most %d ticket types per booking", ErrValidation, maxLines)
	}
	seen := make(map[uuid.UUID]struct{}, len(in))
	for _, l := range in {
		if l.TicketTypeID == uuid.Nil {
			return nil, fmt.Errorf("%w: ticket_type_id is required", ErrValidation)
		}
		if l.Quantity < 1 {
			return nil, fmt.Errorf("%w: quantity must be at least 1", bkdomain.ErrInvalidQuantity)
		}
		if _, dup := seen[l.TicketTypeID]; dup {
			return nil, bkdomain.ErrDuplicateItem
		}
		seen[l.TicketTypeID] = struct{}{}
	}
	return in, nil
}

func normalizeKey(raw string) (*string, error) {
	k := strings.TrimSpace(raw)
	if k == "" {
		return nil, nil
	}
	if len(k) > maxKeyLen {
		return nil, fmt.Errorf("%w: Idempotency-Key is too long (max %d)", ErrValidation, maxKeyLen)
	}
	return &k, nil
}

func validStatus(s bkdomain.Status) bool {
	switch s {
	case bkdomain.StatusPending, bkdomain.StatusConfirmed, bkdomain.StatusFailed,
		bkdomain.StatusCancelled, bkdomain.StatusExpired, bkdomain.StatusRefunded:
		return true
	}
	return false
}
