package staff

import (
	"time"

	"github.com/google/uuid"

	"ticket-booking-system/internal/domain/user"
)

type Type string

const (
	TypePOS     Type = "POS"
	TypeScanner Type = "SCANNER"
)

func (t Type) Valid() bool { return t == TypePOS || t == TypeScanner }

// Role is the login role a staff member of this type gets.
func (t Type) Role() user.Role {
	if t == TypeScanner {
		return user.RoleScanner
	}
	return user.RolePOS
}

// Staff is an organizer_staff row. FullName and Phone come from the joined user.
type Staff struct {
	ID          uuid.UUID
	OrganizerID uuid.UUID
	UserID      uuid.UUID
	Type        Type
	Active      bool
	CreatedBy   uuid.UUID
	FullName    string
	Phone       *string
	CreatedAt   time.Time
}
