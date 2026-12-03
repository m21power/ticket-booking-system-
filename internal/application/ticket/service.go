package ticket

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	orgdomain "ticket-booking-system/internal/domain/organizer"
	tkdomain "ticket-booking-system/internal/domain/ticket"
	"ticket-booking-system/internal/domain/user"
)

var ErrValidation = errors.New("validation failed")

type OrganizerReader interface {
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error)
}

type Actor struct {
	UserID uuid.UUID
	Role   user.Role
}

type ListInput struct {
	Page      int
	PageSize  int
	Status    string
	BookingID *uuid.UUID
}

// View is a ticket plus its QR token. The token is set only for the
// attendee who owns the ticket.
type View struct {
	Ticket  *tkdomain.Ticket
	QRToken string
}

type ListResult struct {
	Items    []View
	Total    int64
	Page     int
	PageSize int
}

type Service struct {
	tickets tkdomain.TicketRepository
	orgs    OrganizerReader
	qr      tkdomain.QRCodec
}

func NewService(tickets tkdomain.TicketRepository, orgs OrganizerReader, qr tkdomain.QRCodec) *Service {
	return &Service{tickets: tickets, orgs: orgs, qr: qr}
}

// List returns the tickets the actor may see:
// attendee = own, organizer = tickets of own events, admin = all.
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

	f := tkdomain.Filter{BookingID: in.BookingID, Limit: size, Offset: (page - 1) * size}
	if in.Status != "" {
		st := tkdomain.Status(strings.ToUpper(in.Status))
		switch st {
		case tkdomain.StatusActive, tkdomain.StatusUsed, tkdomain.StatusCancelled:
			f.Status = &st
		default:
			return nil, fmt.Errorf("%w: unknown status %q", ErrValidation, in.Status)
		}
	}

	empty := &ListResult{Items: []View{}, Page: page, PageSize: size}
	switch actor.Role {
	case user.RoleAdmin:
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

	ts, total, err := s.tickets.List(ctx, f)
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(ts))
	for _, t := range ts {
		v := View{Ticket: t}
		if actor.Role == user.RoleAttendee {
			v.QRToken = s.qr.Token(t.ID)
		}
		views = append(views, v)
	}
	return &ListResult{Items: views, Total: total, Page: page, PageSize: size}, nil
}
