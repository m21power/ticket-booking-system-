package user

type Role string

const (
	RoleAdmin     Role = "ADMIN"
	RoleOrganizer Role = "ORGANIZER"
	RoleAttendee  Role = "ATTENDEE"
	RolePOS       Role = "POS"
	RoleScanner   Role = "SCANNER"
)
