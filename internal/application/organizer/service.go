package organizer

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	orgdomain "ticket-booking-system/internal/domain/organizer"
)

var ErrValidation = errors.New("validation failed")

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo orgdomain.Repository
	tx   TxManager
	now  func() time.Time
}

func NewService(repo orgdomain.Repository, tx TxManager) *Service {
	return &Service{repo: repo, tx: tx, now: time.Now}
}

var phoneRe = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

// ---------- organizer self-service ----------

func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, in ProfileInput) (*orgdomain.Organizer, error) {
	p, err := toProfile(in)
	if err != nil {
		return nil, err
	}
	o := orgdomain.New(ownerID, p)
	// A second profile for the same owner hits the unique index -> ErrAlreadyExists.
	if err := s.repo.Create(ctx, o); err != nil {
		return nil, err
	}
	return o, nil
}

func (s *Service) GetMine(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error) {
	return s.repo.GetByOwnerID(ctx, ownerID)
}

func (s *Service) UpdateMine(ctx context.Context, ownerID uuid.UUID, in ProfileInput) (*orgdomain.Organizer, error) {
	p, err := toProfile(in)
	if err != nil {
		return nil, err
	}
	mine, err := s.repo.GetByOwnerID(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	// Lock the row so an admin decision happening right now is not overwritten.
	return s.transition(ctx, mine.ID, func(o *orgdomain.Organizer) error {
		o.ApplyProfile(p)
		return nil
	})
}

// ---------- admin ----------

func (s *Service) Get(ctx context.Context, id uuid.UUID) (*orgdomain.Organizer, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *Service) List(ctx context.Context, in ListInput) (*ListResult, error) {
	f := orgdomain.ListFilter{}
	if st := strings.ToUpper(strings.TrimSpace(in.Status)); st != "" {
		status := orgdomain.Status(st)
		if !status.Valid() {
			return nil, fmt.Errorf("%w: status must be PENDING, APPROVED, REJECTED or SUSPENDED", ErrValidation)
		}
		f.Status = &status
	}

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
	f.Limit, f.Offset = size, (page-1)*size

	items, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, err
	}
	return &ListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

// adminID is accepted by every admin action so the audit log can record it later.

func (s *Service) Approve(ctx context.Context, id, adminID uuid.UUID) (*orgdomain.Organizer, error) {
	return s.transition(ctx, id, func(o *orgdomain.Organizer) error { return o.Approve(adminID, s.now()) })
}

func (s *Service) Reject(ctx context.Context, id, adminID uuid.UUID, reason string) (*orgdomain.Organizer, error) {
	return s.transition(ctx, id, func(o *orgdomain.Organizer) error { return o.Reject(reason, s.now()) })
}

func (s *Service) Suspend(ctx context.Context, id, adminID uuid.UUID) (*orgdomain.Organizer, error) {
	return s.transition(ctx, id, func(o *orgdomain.Organizer) error { return o.Suspend() })
}

func (s *Service) Reinstate(ctx context.Context, id, adminID uuid.UUID) (*orgdomain.Organizer, error) {
	return s.transition(ctx, id, func(o *orgdomain.Organizer) error { return o.Reinstate() })
}

// transition locks the row, applies the change and saves, all in one transaction.
func (s *Service) transition(ctx context.Context, id uuid.UUID, change func(*orgdomain.Organizer) error) (*orgdomain.Organizer, error) {
	var out *orgdomain.Organizer
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		o, err := s.repo.GetByIDForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if err := change(o); err != nil {
			return err
		}
		if err := s.repo.Update(ctx, o); err != nil {
			return err
		}
		out = o
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---------- validation ----------

func toProfile(in ProfileInput) (orgdomain.Profile, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 200 {
		return orgdomain.Profile{}, fmt.Errorf("%w: name is required (max 200 characters)", ErrValidation)
	}

	desc := strings.TrimSpace(in.Description)
	if len(desc) > 2000 {
		return orgdomain.Profile{}, fmt.Errorf("%w: description is too long (max 2000 characters)", ErrValidation)
	}

	email := strings.TrimSpace(in.ContactEmail)
	if email != "" {
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 255 {
			return orgdomain.Profile{}, fmt.Errorf("%w: contact email is not valid", ErrValidation)
		}
	}

	phone := strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(in.ContactPhone))
	if phone != "" && !phoneRe.MatchString(phone) {
		return orgdomain.Profile{}, fmt.Errorf("%w: contact phone must be 9-15 digits, optionally starting with +", ErrValidation)
	}

	return orgdomain.Profile{
		Name:         name,
		Description:  strPtr(desc),
		ContactEmail: strPtr(email),
		ContactPhone: strPtr(phone),
	}, nil
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
