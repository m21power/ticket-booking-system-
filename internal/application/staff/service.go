package staff

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	evdomain "ticket-booking-system/internal/domain/event"
	orgdomain "ticket-booking-system/internal/domain/organizer"
	sfdomain "ticket-booking-system/internal/domain/staff"
	"ticket-booking-system/internal/domain/user"
)

var ErrValidation = errors.New("validation failed")

var phoneRe = regexp.MustCompile(`^\+?[0-9]{9,15}$`)

type TxManager interface {
	WithinTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

type UserCreator interface {
	Create(ctx context.Context, u *user.User) error
}

type PasswordHasher interface {
	Hash(password string) (string, error)
}

type OrganizerReader interface {
	GetByOwnerID(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error)
}

type EventReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (*evdomain.Event, error)
}

type CreateInput struct {
	FullName  string
	Phone     string
	Password  string
	StaffType string
}

type ListInput struct {
	Page     int
	PageSize int
}

type ListResult struct {
	Items    []*sfdomain.Staff
	Total    int64
	Page     int
	PageSize int
}

type Service struct {
	staff  sfdomain.Repository
	users  UserCreator
	orgs   OrganizerReader
	events EventReader
	hasher PasswordHasher
	tx     TxManager
}

func NewService(
	staff sfdomain.Repository, users UserCreator, orgs OrganizerReader,
	events EventReader, hasher PasswordHasher, tx TxManager,
) *Service {
	return &Service{staff: staff, users: users, orgs: orgs, events: events, hasher: hasher, tx: tx}
}

// Create makes the login account and the staff record together.
func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, in CreateInput) (*sfdomain.Staff, error) {
	name, phone, typ, err := validate(in)
	if err != nil {
		return nil, err
	}
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	if org.Status != orgdomain.StatusApproved {
		return nil, sfdomain.ErrOrganizerNotApproved
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return nil, err
	}

	u := &user.User{ID: uuid.New(), FullName: name, Phone: &phone, PasswordHash: hash, Role: typ.Role(), Active: true}
	st := &sfdomain.Staff{
		OrganizerID: org.ID, UserID: u.ID, Type: typ, Active: true, CreatedBy: ownerID,
		FullName: name, Phone: &phone,
	}
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Create(ctx, u); err != nil { // duplicate phone -> user.ErrAlreadyExists
			return err
		}
		return s.staff.Create(ctx, st)
	})
	if err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Service) List(ctx context.Context, ownerID uuid.UUID, in ListInput) (*ListResult, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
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
	items, total, err := s.staff.ListByOrganizer(ctx, org.ID, size, (page-1)*size)
	if err != nil {
		return nil, err
	}
	return &ListResult{Items: items, Total: total, Page: page, PageSize: size}, nil
}

func (s *Service) SetActive(ctx context.Context, ownerID, staffID uuid.UUID, active bool) (*sfdomain.Staff, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	st, err := s.ownedStaff(ctx, org, staffID)
	if err != nil {
		return nil, err
	}
	if err := s.staff.SetActive(ctx, st.ID, active); err != nil {
		return nil, err
	}
	st.Active = active
	return st, nil
}

// Assign puts the staff member on the event. Repeating it changes nothing.
func (s *Service) Assign(ctx context.Context, ownerID, eventID, staffID uuid.UUID) (*sfdomain.Staff, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	ev, err := s.ownedEvent(ctx, org, eventID)
	if err != nil {
		return nil, err
	}
	if ev.Status == evdomain.StatusCancelled {
		return nil, sfdomain.ErrEventCancelled
	}
	st, err := s.ownedStaff(ctx, org, staffID)
	if err != nil {
		return nil, err
	}
	if !st.Active {
		return nil, sfdomain.ErrStaffInactive
	}
	if err := s.staff.Assign(ctx, ev.ID, st.ID, st.Type); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *Service) Unassign(ctx context.Context, ownerID, eventID, staffID uuid.UUID) error {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return err
	}
	ev, err := s.ownedEvent(ctx, org, eventID)
	if err != nil {
		return err
	}
	st, err := s.ownedStaff(ctx, org, staffID)
	if err != nil {
		return err
	}
	removed, err := s.staff.Unassign(ctx, ev.ID, st.ID, st.Type)
	if err != nil {
		return err
	}
	if !removed {
		return sfdomain.ErrNotAssigned
	}
	return nil
}

func (s *Service) ListAssigned(ctx context.Context, ownerID, eventID uuid.UUID) ([]*sfdomain.Staff, error) {
	org, err := s.myOrganizer(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	ev, err := s.ownedEvent(ctx, org, eventID)
	if err != nil {
		return nil, err
	}
	return s.staff.ListAssigned(ctx, ev.ID)
}

// ---------- helpers ----------

func (s *Service) myOrganizer(ctx context.Context, ownerID uuid.UUID) (*orgdomain.Organizer, error) {
	org, err := s.orgs.GetByOwnerID(ctx, ownerID)
	if errors.Is(err, orgdomain.ErrNotFound) {
		return nil, sfdomain.ErrNoOrganizerProfile
	}
	return org, err
}

func (s *Service) ownedEvent(ctx context.Context, org *orgdomain.Organizer, id uuid.UUID) (*evdomain.Event, error) {
	ev, err := s.events.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if ev.OrganizerID != org.ID {
		return nil, evdomain.ErrForbidden
	}
	return ev, nil
}

// ownedStaff hides other organizers' staff by reporting "not found".
func (s *Service) ownedStaff(ctx context.Context, org *orgdomain.Organizer, id uuid.UUID) (*sfdomain.Staff, error) {
	st, err := s.staff.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if st.OrganizerID != org.ID {
		return nil, sfdomain.ErrNotFound
	}
	return st, nil
}

func validate(in CreateInput) (name, phone string, typ sfdomain.Type, err error) {
	bad := func(msg string) (string, string, sfdomain.Type, error) {
		return "", "", "", fmt.Errorf("%w: %s", ErrValidation, msg)
	}
	name = strings.TrimSpace(in.FullName)
	if name == "" || len(name) > 150 {
		return bad("full_name is required (max 150 characters)")
	}
	phone = strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(in.Phone))
	if !phoneRe.MatchString(phone) {
		return bad("phone must be 9-15 digits, optionally starting with +")
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return bad("password must be 8 to 72 characters")
	}
	typ = sfdomain.Type(strings.ToUpper(strings.TrimSpace(in.StaffType)))
	if !typ.Valid() {
		return bad("staff_type must be POS or SCANNER")
	}
	return name, phone, typ, nil
}
