package pos

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	bkdomain "ticket-booking-system/internal/domain/booking"
	evdomain "ticket-booking-system/internal/domain/event"
	fndomain "ticket-booking-system/internal/domain/finance"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	pmdomain "ticket-booking-system/internal/domain/payment"
	sfdomain "ticket-booking-system/internal/domain/staff"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

var (
	ErrValidation    = errors.New("validation failed")
	ErrNotAuthorized = errors.New("you are not allowed to record sales for this event")
)

const (
	maxLines          = 20
	maxKeyLen         = 100
	maxNameLen        = 150
	maxPhoneLen       = 30
	maxEmailLen       = 255
	walkInName        = "Walk-in customer"
	defaultCurrency   = "ETB"
	replayTicketLimit = 1000
)

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// Narrow interfaces. The existing repositories already satisfy them.
type BookingStore interface {
	Create(ctx context.Context, b *bkdomain.Booking) error
	GetByStaffIdempotencyKey(ctx context.Context, staffID uuid.UUID, key string) (*bkdomain.Booking, error)
	List(ctx context.Context, f bkdomain.ListFilter) ([]*bkdomain.Booking, int64, error)
}

type Inventory interface {
	GetTypes(ctx context.Context, ids []uuid.UUID) ([]bkdomain.TicketTypeInfo, error)
	Reserve(ctx context.Context, items []bkdomain.ReserveItem) error
	Commit(ctx context.Context, items []bkdomain.ReserveItem) error
}

type PaymentStore interface {
	Create(ctx context.Context, p *pmdomain.Payment) error
	GetByIdempotencyKey(ctx context.Context, bookingID uuid.UUID, key string) (*pmdomain.Payment, error)
}

type TicketStore interface {
	CreateMany(ctx context.Context, ts []*tkdomain.Ticket) error
	List(ctx context.Context, f tkdomain.Filter) ([]*tkdomain.Ticket, int64, error)
}

type StaffReader interface {
	GetByUserID(ctx context.Context, userID uuid.UUID) (*sfdomain.Staff, error)
	ListAssigned(ctx context.Context, eventID uuid.UUID) ([]*sfdomain.Staff, error)
}

type EventReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error)
}

type OrganizerReader interface {
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error)
	GetByID(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error)
}

type Service struct {
	sales     SaleRecorder
	bookings  BookingStore
	inventory Inventory
	payments  PaymentStore
	tickets   TicketStore
	staff     StaffReader
	events    EventReader
	orgs      OrganizerReader
	qr        tkdomain.QRCodec
	tx        TxManager
	now       func() time.Time
}

func NewService(
	bookings BookingStore,
	inventory Inventory,
	payments PaymentStore,
	tickets TicketStore,
	staff StaffReader,
	events EventReader,
	orgs OrganizerReader,
	qr tkdomain.QRCodec,
	tx TxManager,
	sales SaleRecorder,
) *Service {
	return &Service{
		bookings: bookings, inventory: inventory, payments: payments, tickets: tickets,
		staff: staff, events: events, orgs: orgs, qr: qr, tx: tx, now: time.Now, sales: sales,
	}
}

// ---------- sell ----------

// Sell records a cash sale at the till. In ONE transaction it creates a
// CONFIRMED POS booking, takes the stock (reserve then commit), records a
// CASH payment as SUCCESS and issues the tickets. Any failure rolls it all back.
func (s *Service) Sell(ctx context.Context, actor Actor, in SellInput) (*Sale, error) {
	if actor.Role != user.RolePOS {
		return nil, ErrNotAuthorized
	}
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
	cust, err := normalizeCustomer(in)
	if err != nil {
		return nil, err
	}

	st, err := s.staff.GetByUserID(ctx, actor.UserID)
	if errors.Is(err, sfdomain.ErrNotFound) {
		return nil, ErrNotAuthorized
	}
	if err != nil {
		return nil, err
	}
	if st.Type != sfdomain.TypePOS {
		return nil, sfdomain.ErrWrongStaffType
	}
	if !st.Active {
		return nil, fmt.Errorf("%w: your staff account is inactive", ErrNotAuthorized)
	}

	// A suspended or unapproved organizer's staff cannot sell.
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

	// Replay: same staff member + same key returns the original sale.
	if key != nil {
		sale, err := s.replay(ctx, st.ID, *key)
		if err != nil {
			return nil, err
		}
		if sale != nil {
			return sale, nil
		}
	}

	ev, err := s.events.GetByID(ctx, in.EventID)
	if err != nil {
		return nil, err
	}
	if ev.OrganizerID != st.OrganizerID {
		return nil, ErrNotAuthorized
	}
	if err := s.checkAssigned(ctx, ev.ID, st.ID); err != nil {
		return nil, err
	}
	now := s.now()
	if ev.Status != evdomain.StatusPublished || !ev.EndsAt.After(now) {
		return nil, bkdomain.ErrEventNotOnSale
	}

	var sale *Sale
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		b, err := s.build(ctx, ev, st.ID, lines, cust, key, now)
		if err != nil {
			return err
		}
		// Insert first: a duplicate idempotency key fails here, before stock moves.
		if err := s.bookings.Create(ctx, b); err != nil {
			return err
		}
		items := b.ReserveItems()
		if err := s.inventory.Reserve(ctx, items); err != nil {
			return err
		}
		if err := s.inventory.Commit(ctx, items); err != nil {
			return err
		}

		txRef := "CASH-" + uuid.NewString()
		paidAt := now
		p := &pmdomain.Payment{
			BookingID: b.ID, Reference: pmdomain.NewReference(),
			Method: pmdomain.MethodCash, Status: pmdomain.StatusSuccess,
			Amount: b.Total, Currency: b.Currency, IdempotencyKey: key,
			TransactionReference: &txRef, PaidAt: &paidAt,
		}
		if err := s.payments.Create(ctx, p); err != nil {
			return err
		}

		if err := s.sales.RecordSale(ctx, fndomain.ConfirmedSale{
			BookingID: b.ID, EventID: b.EventID, Gross: b.Total, Currency: b.Currency,
			Collector: fndomain.CollectedByOrganizer,
		}); err != nil {
			return err
		}

		views, err := s.issueTickets(ctx, b, now)
		if err != nil {
			return err
		}
		sale = &Sale{Booking: b, Payment: p, Tickets: views}
		return nil
	})
	if err != nil {
		// A concurrent request with the same key won the race. Its sale is the
		// answer; our transaction (and any stock change) rolled back.
		if errors.Is(err, bkdomain.ErrDuplicateRequest) && key != nil {
			if w, e := s.replay(ctx, st.ID, *key); e == nil && w != nil {
				return w, nil
			}
		}
		return nil, err
	}
	return sale, nil
}

func (s *Service) checkAssigned(ctx context.Context, eventID, staffID uuid.UUID) error {
	list, err := s.staff.ListAssigned(ctx, eventID)
	if err != nil {
		return err
	}
	for _, a := range list {
		if a.ID == staffID {
			return nil
		}
	}
	return fmt.Errorf("%w: you are not assigned to this event", ErrNotAuthorized)
}

func (s *Service) build(
	ctx context.Context, ev *evdomain.Event, staffID uuid.UUID,
	lines []ItemInput, c customer, key *string, now time.Time,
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

	sid, confirmed := staffID, now
	return &bkdomain.Booking{
		Reference:     bkdomain.NewReference(),
		EventID:       ev.ID,
		Channel:       bkdomain.ChannelPOS,
		SoldByStaffID: &sid,
		CustomerName:  c.name, CustomerPhone: c.phone, CustomerEmail: c.email,
		Status:   bkdomain.StatusConfirmed,
		Subtotal: subtotal, Total: subtotal, Currency: defaultCurrency,
		IdempotencyKey: key,
		ConfirmedAt:    &confirmed,
		Items:          items,
	}, nil
}

func (s *Service) issueTickets(ctx context.Context, b *bkdomain.Booking, now time.Time) ([]TicketView, error) {
	var (
		ts    []*tkdomain.Ticket
		views []TicketView
	)
	for _, it := range b.Items {
		for i := 0; i < it.Quantity; i++ {
			id := uuid.New()
			token := s.qr.Token(id)
			t := &tkdomain.Ticket{
				ID: id, BookingItemID: it.ID, BookingID: b.ID, EventID: b.EventID,
				TicketTypeID: it.TicketTypeID, Number: tkdomain.NewNumber(),
				QRTokenHash: s.qr.Hash(token), Status: tkdomain.StatusActive, IssuedAt: now,
			}
			ts = append(ts, t)
			views = append(views, TicketView{Ticket: t, QRToken: token})
		}
	}
	if err := s.tickets.CreateMany(ctx, ts); err != nil {
		return nil, err
	}
	return views, nil
}

// replay rebuilds the original sale for a repeated request. It returns
// (nil, nil) when no sale exists for this staff member and key.
func (s *Service) replay(ctx context.Context, staffID uuid.UUID, key string) (*Sale, error) {
	b, err := s.bookings.GetByStaffIdempotencyKey(ctx, staffID, key)
	if errors.Is(err, bkdomain.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p, err := s.payments.GetByIdempotencyKey(ctx, b.ID, key)
	if err != nil {
		return nil, err
	}
	ts, _, err := s.tickets.List(ctx, tkdomain.Filter{BookingID: &b.ID, Limit: replayTicketLimit})
	if err != nil {
		return nil, err
	}
	views := make([]TicketView, 0, len(ts))
	for _, t := range ts {
		views = append(views, TicketView{Ticket: t, QRToken: s.qr.Token(t.ID)})
	}
	return &Sale{Booking: b, Payment: p, Tickets: views}, nil
}

// ---------- list ----------

// List returns POS sales the actor may see:
// POS staff = own sales, organizer = POS sales of own events, admin = all.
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

	channel := bkdomain.ChannelPOS
	f := bkdomain.ListFilter{Channel: &channel, EventID: in.EventID, Limit: size, Offset: (page - 1) * size}

	empty := &ListResult{Items: []*bkdomain.Booking{}, Page: page, PageSize: size}
	switch actor.Role {
	case user.RoleAdmin:
		// no extra filter
	case user.RolePOS:
		st, err := s.staff.GetByUserID(ctx, actor.UserID)
		if errors.Is(err, sfdomain.ErrNotFound) {
			return empty, nil
		}
		if err != nil {
			return nil, err
		}
		id := st.ID
		f.SoldByStaffID = &id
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

// ---------- validation helpers ----------

type customer struct {
	name  string
	phone *string
	email *string
}

func normalizeCustomer(in SellInput) (customer, error) {
	name := strings.TrimSpace(in.CustomerName)
	if name == "" {
		name = walkInName
	}
	if utf8.RuneCountInString(name) > maxNameLen {
		return customer{}, fmt.Errorf("%w: customer_name is too long (max %d)", ErrValidation, maxNameLen)
	}
	c := customer{name: name}

	if p := strings.TrimSpace(in.CustomerPhone); p != "" {
		if utf8.RuneCountInString(p) > maxPhoneLen {
			return customer{}, fmt.Errorf("%w: customer_phone is too long (max %d)", ErrValidation, maxPhoneLen)
		}
		c.phone = &p
	}
	if e := strings.TrimSpace(in.CustomerEmail); e != "" {
		if utf8.RuneCountInString(e) > maxEmailLen || !strings.Contains(e, "@") {
			return customer{}, fmt.Errorf("%w: customer_email is not valid", ErrValidation)
		}
		c.email = &e
	}
	return c, nil
}

func validateLines(in []ItemInput) ([]ItemInput, error) {
	if len(in) == 0 {
		return nil, fmt.Errorf("%w: items are required", ErrValidation)
	}
	if len(in) > maxLines {
		return nil, fmt.Errorf("%w: at most %d ticket types per sale", ErrValidation, maxLines)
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
