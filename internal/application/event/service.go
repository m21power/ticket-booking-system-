package event

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

var ErrValidation = errors.New("validation failed")

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	events evdomain.Repository
	types  tkdomain.Repository
	orgs   orgdomain.Repository
	tx     TxManager
	now    func() time.Time
}

func NewService(events evdomain.Repository, types tkdomain.Repository, orgs orgdomain.Repository, tx TxManager) *Service {
	return &Service{events: events, types: types, orgs: orgs, tx: tx, now: time.Now}
}

// ---------- organizer actions ----------

func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, in EventInput) (*evdomain.Event, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	d, err := toDetails(in)
	if err != nil {
		return nil, err
	}
	e := evdomain.New(org.ID, d)
	if err := s.events.Create(ctx, e); err != nil {
		return nil, err
	}
	return e, nil
}

func (s *Service) Update(ctx context.Context, ownerID, eventID uuid.UUID, p PatchInput) (*evdomain.Event, error) {
	return s.mutate(ctx, ownerID, eventID, func(e *evdomain.Event, _ *orgdomain.Organizer) error {
		d, err := toDetails(p.applyTo(inputFrom(e)))
		if err != nil {
			return err
		}
		return e.ApplyDetails(d)
	})
}

func (s *Service) Publish(ctx context.Context, ownerID, eventID uuid.UUID) (*evdomain.Event, error) {
	return s.mutate(ctx, ownerID, eventID, func(e *evdomain.Event, org *orgdomain.Organizer) error {
		if !org.CanPublishEvents() {
			return evdomain.ErrOrganizerNotApproved
		}
		n, err := s.types.CountActiveByEvent(ctx, e.ID)
		if err != nil {
			return err
		}
		if n == 0 {
			return evdomain.ErrNoTicketTypes
		}
		return e.Publish(s.now())
	})
}

func (s *Service) Cancel(ctx context.Context, ownerID, eventID uuid.UUID) (*evdomain.Event, error) {
	return s.mutate(ctx, ownerID, eventID, func(e *evdomain.Event, _ *orgdomain.Organizer) error {
		return e.Cancel(s.now())
	})
}

// mutate locks the event, checks ownership, applies change and saves, in one transaction.
func (s *Service) mutate(
	ctx context.Context, ownerID, eventID uuid.UUID,
	change func(*evdomain.Event, *orgdomain.Organizer) error,
) (*evdomain.Event, error) {
	var out *evdomain.Event
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		org, err := s.myOrganizer(ctx, ownerID)
		if err != nil {
			return err
		}
		e, err := s.events.GetByIDForUpdate(ctx, eventID)
		if err != nil {
			return err
		}
		if e.OrganizerID != org.ID {
			return evdomain.ErrForbidden
		}
		if err := change(e, org); err != nil {
			return err
		}
		if err := s.events.Update(ctx, e); err != nil {
			return err
		}
		out = e
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Service) CreateTicketType(ctx context.Context, ownerID, eventID uuid.UUID, in TicketTypeInput) (*tkdomain.TicketType, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	e, err := s.events.GetByID(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if e.OrganizerID != org.ID {
		return nil, evdomain.ErrForbidden
	}
	if e.Status == evdomain.StatusCancelled {
		return nil, fmt.Errorf("%w: cannot add ticket types to a cancelled event", evdomain.ErrInvalidTransition)
	}
	t, err := toTicketType(e.ID, in)
	if err != nil {
		return nil, err
	}
	if err := s.types.Create(ctx, t); err != nil {
		return nil, err
	}
	return t, nil
}

// ---------- reading ----------

func (s *Service) ListPublished(ctx context.Context, in ListInput) (*ListResult, error) {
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
	items, total, err := s.events.ListPublished(ctx, evdomain.ListFilter{Limit: size, Offset: (page - 1) * size})
	if err != nil {
		return nil, err
	}
	return &ListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// Get hides events the actor is not allowed to see by reporting "not found".
func (s *Service) Get(ctx context.Context, actor Actor, id uuid.UUID) (*evdomain.Event, error) {
	e, err := s.events.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	ok, err := s.canView(ctx, actor, e)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, evdomain.ErrNotFound
	}
	return e, nil
}

func (s *Service) ListTicketTypes(ctx context.Context, actor Actor, eventID uuid.UUID) ([]*tkdomain.TicketType, error) {
	if _, err := s.Get(ctx, actor, eventID); err != nil {
		return nil, err
	}
	return s.types.ListByEvent(ctx, eventID)
}

func (s *Service) canView(ctx context.Context, a Actor, e *evdomain.Event) (bool, error) {
	if e.IsPublic() || a.Role == user.RoleAdmin {
		return true, nil
	}
	if a.Role != user.RoleOrganizer {
		return false, nil
	}
	org, err := s.orgs.GetByOwnerID(ctx, a.UserID)
	if errors.Is(err, orgdomain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return org.ID == e.OrganizerID, nil
}

func (s *Service) myOrganizer(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error) {
	org, err := s.orgs.GetByOwnerID(ctx, ownerID)
	if errors.Is(err, orgdomain.ErrNotFound) {
		return nil, evdomain.ErrNoOrganizerProfile
	}
	return org, err
}

// ---------- validation and helpers ----------

func (p PatchInput) applyTo(in EventInput) EventInput {
	if p.Title != nil {
		in.Title = *p.Title
	}
	if p.Description != nil {
		in.Description = *p.Description
	}
	if p.Category != nil {
		in.Category = *p.Category
	}
	if p.Venue != nil {
		in.Venue = *p.Venue
	}
	if p.Address != nil {
		in.Address = *p.Address
	}
	if p.ImageURL != nil {
		in.ImageURL = *p.ImageURL
	}
	if p.StartsAt != nil {
		in.StartsAt = *p.StartsAt
	}
	if p.EndsAt != nil {
		in.EndsAt = *p.EndsAt
	}
	return in
}

func inputFrom(e *evdomain.Event) EventInput {
	return EventInput{
		Title: e.Title, Description: deref(e.Description), Category: deref(e.Category),
		Venue: e.Venue, Address: deref(e.Address), ImageURL: deref(e.ImageURL),
		StartsAt: e.StartsAt, EndsAt: e.EndsAt,
	}
}

func toDetails(in EventInput) (evdomain.Details, error) {
	bad := func(msg string) (evdomain.Details, error) {
		return evdomain.Details{}, fmt.Errorf("%w: %s", ErrValidation, msg)
	}

	title := strings.TrimSpace(in.Title)
	if title == "" || len(title) > 200 {
		return bad("title is required (max 200 characters)")
	}
	venue := strings.TrimSpace(in.Venue)
	if venue == "" || len(venue) > 255 {
		return bad("venue is required (max 255 characters)")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 5000 {
		return bad("description is too long (max 5000 characters)")
	}
	category := strings.TrimSpace(in.Category)
	if len(category) > 100 {
		return bad("category is too long (max 100 characters)")
	}
	address := strings.TrimSpace(in.Address)
	if len(address) > 1000 {
		return bad("address is too long (max 1000 characters)")
	}
	image := strings.TrimSpace(in.ImageURL)
	if image != "" {
		u, err := url.ParseRequestURI(image)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || len(image) > 2048 {
			return bad("image_url must be a valid http or https URL")
		}
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() {
		return bad("starts_at and ends_at are required")
	}
	if !in.EndsAt.After(in.StartsAt) {
		return bad("ends_at must be after starts_at")
	}

	return evdomain.Details{
		Title: title, Description: strPtr(desc), Category: strPtr(category),
		Venue: venue, Address: strPtr(address), ImageURL: strPtr(image),
		StartsAt: in.StartsAt.UTC(), EndsAt: in.EndsAt.UTC(),
	}, nil
}

var maxPrice = decimal.NewFromInt(9_999_999_999)

func toTicketType(eventID uuid.UUID, in TicketTypeInput) (*tkdomain.TicketType, error) {
	bad := func(msg string) (*tkdomain.TicketType, error) {
		return nil, fmt.Errorf("%w: %s", ErrValidation, msg)
	}

	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 120 {
		return bad("name is required (max 120 characters)")
	}
	desc := strings.TrimSpace(in.Description)
	if len(desc) > 2000 {
		return bad("description is too long (max 2000 characters)")
	}
	if in.Price == nil {
		return bad("price is required")
	}
	price := *in.Price
	if price.IsNegative() || !price.Round(2).Equal(price) || price.GreaterThan(maxPrice) {
		return bad("price must be zero or more, with at most 2 decimal places")
	}
	if in.TotalQuantity < 1 || in.TotalQuantity > 1_000_000 {
		return bad("total_quantity must be between 1 and 1,000,000")
	}
	maxPer := in.MaxPerPurchase
	if maxPer == 0 {
		maxPer = 10
	}
	if maxPer < 1 || maxPer > 100 {
		return bad("max_per_purchase must be between 1 and 100")
	}
	if in.SaleStartsAt != nil && in.SaleEndsAt != nil && !in.SaleEndsAt.After(*in.SaleStartsAt) {
		return bad("sale_ends_at must be after sale_starts_at")
	}

	return &tkdomain.TicketType{
		EventID: eventID, Name: name, Description: strPtr(desc), Price: price,
		TotalQuantity: in.TotalQuantity, MaxPerPurchase: maxPer,
		SaleStartsAt: in.SaleStartsAt, SaleEndsAt: in.SaleEndsAt, IsActive: true,
	}, nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
