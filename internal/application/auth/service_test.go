package auth

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"ticket-booking-system/internal/domain/user"
)

// ---------- fakes ----------

type fakeUsers struct{ byID map[uuid.UUID]*user.User }

func (f *fakeUsers) Create(_ context.Context, u *user.User) error {
	for _, e := range f.byID {
		if *e.Phone == *u.Phone {
			return user.ErrAlreadyExists
		}
	}
	u.ID = uuid.New()
	cp := *u
	f.byID[u.ID] = &cp
	return nil
}
func (f *fakeUsers) GetByID(_ context.Context, id uuid.UUID) (*user.User, error) {
	if u, ok := f.byID[id]; ok {
		cp := *u
		return &cp, nil
	}
	return nil, user.ErrNotFound
}
func (f *fakeUsers) GetByPhone(_ context.Context, phone string) (*user.User, error) {
	for _, u := range f.byID {
		if *u.Phone == phone {
			cp := *u
			return &cp, nil
		}
	}
	return nil, user.ErrNotFound
}

type fakeTokens struct {
	byID map[uuid.UUID]*user.RefreshToken
}

func (f *fakeTokens) Create(_ context.Context, t *user.RefreshToken) error {
	t.ID = uuid.New()
	cp := *t
	f.byID[t.ID] = &cp
	return nil
}
func (f *fakeTokens) GetByHash(_ context.Context, h string) (*user.RefreshToken, error) {
	for _, t := range f.byID {
		if t.TokenHash == h {
			cp := *t
			return &cp, nil
		}
	}
	return nil, user.ErrRefreshTokenNotFound
}
func (f *fakeTokens) Revoke(_ context.Context, id uuid.UUID) error {
	t := f.byID[id]
	if t.RevokedAt != nil {
		return user.ErrRefreshTokenAlreadyRevoked
	}
	now := time.Now()
	t.RevokedAt = &now
	return nil
}
func (f *fakeTokens) RevokeAllForUser(_ context.Context, uid uuid.UUID) error {
	now := time.Now()
	for _, t := range f.byID {
		if t.UserID == uid && t.RevokedAt == nil {
			t.RevokedAt = &now
		}
	}
	return nil
}

type fakeHasher struct{}

func (fakeHasher) Hash(p string) (string, error) { return "hashed:" + p, nil }
func (fakeHasher) Compare(h, p string) bool      { return h == "hashed:"+p }

type fakeAccess struct{}

func (fakeAccess) Generate(id uuid.UUID, _ user.Role) (string, time.Time, error) {
	return "access-" + id.String(), time.Now().Add(15 * time.Minute), nil
}

type fakeGen struct{ n int }

func (g *fakeGen) Generate() (string, error) { g.n++; return fmt.Sprintf("raw-%d", g.n), nil }
func (g *fakeGen) Hash(raw string) string    { return "hash-" + raw }

type fakeTx struct{}

func (fakeTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

// ---------- helpers ----------

func newSvc() (*Service, *fakeUsers, *fakeTokens) {
	u := &fakeUsers{byID: map[uuid.UUID]*user.User{}}
	t := &fakeTokens{byID: map[uuid.UUID]*user.RefreshToken{}}
	s := NewService(u, t, fakeHasher{}, fakeAccess{}, &fakeGen{}, fakeTx{}, 24*time.Hour)
	return s, u, t
}

func validRegister() RegisterInput {
	return RegisterInput{FullName: "Abel Tesfaye", Phone: "+251911000001", Password: "Secret123!"}
}

// ---------- tests ----------

func TestRegister(t *testing.T) {
	ctx := context.Background()

	t.Run("success defaults to attendee and returns tokens", func(t *testing.T) {
		s, users, _ := newSvc()
		res, err := s.Register(ctx, validRegister())
		require.NoError(t, err)
		require.Equal(t, user.RoleAttendee, res.User.Role)
		require.NotEmpty(t, res.Tokens.AccessToken)
		require.NotEmpty(t, res.Tokens.RefreshToken)
		stored, _ := users.GetByID(ctx, res.User.ID)
		require.Equal(t, "hashed:Secret123!", stored.PasswordHash)
	})

	t.Run("organizer role allowed", func(t *testing.T) {
		s, _, _ := newSvc()
		in := validRegister()
		in.Role = user.RoleOrganizer
		res, err := s.Register(ctx, in)
		require.NoError(t, err)
		require.Equal(t, user.RoleOrganizer, res.User.Role)
	})

	t.Run("privileged roles are refused", func(t *testing.T) {
		for _, r := range []user.Role{user.RoleAdmin, user.RolePOS, user.RoleScanner} {
			s, _, _ := newSvc()
			in := validRegister()
			in.Role = r
			_, err := s.Register(ctx, in)
			require.ErrorIs(t, err, ErrValidation, string(r))
		}
	})

	t.Run("duplicate phone", func(t *testing.T) {
		s, _, _ := newSvc()
		_, err := s.Register(ctx, validRegister())
		require.NoError(t, err)
		_, err = s.Register(ctx, validRegister())
		require.ErrorIs(t, err, user.ErrAlreadyExists)
	})

	t.Run("validation", func(t *testing.T) {
		cases := map[string]func(*RegisterInput){
			"empty name":     func(i *RegisterInput) { i.FullName = "  " },
			"bad phone":      func(i *RegisterInput) { i.Phone = "abc" },
			"short password": func(i *RegisterInput) { i.Password = "short" },
			"long password":  func(i *RegisterInput) { i.Password = string(make([]byte, 73)) },
		}
		for name, mutate := range cases {
			s, _, _ := newSvc()
			in := validRegister()
			mutate(&in)
			_, err := s.Register(ctx, in)
			require.ErrorIs(t, err, ErrValidation, name)
		}
	})
}

func TestLogin(t *testing.T) {
	ctx := context.Background()
	s, users, _ := newSvc()
	reg, err := s.Register(ctx, validRegister())
	require.NoError(t, err)

	t.Run("success", func(t *testing.T) {
		res, err := s.Login(ctx, LoginInput{Phone: "+251911000001", Password: "Secret123!"})
		require.NoError(t, err)
		require.Equal(t, reg.User.ID, res.User.ID)
		require.NotEmpty(t, res.Tokens.RefreshToken)
	})

	t.Run("wrong password", func(t *testing.T) {
		_, err := s.Login(ctx, LoginInput{Phone: "+251911000001", Password: "nope"})
		require.ErrorIs(t, err, ErrInvalidCredentials)
	})

	t.Run("unknown phone gives same error as wrong password", func(t *testing.T) {
		_, err := s.Login(ctx, LoginInput{Phone: "+251900000000", Password: "Secret123!"})
		require.ErrorIs(t, err, ErrInvalidCredentials)
	})

	t.Run("disabled account", func(t *testing.T) {
		users.byID[reg.User.ID].Active = false
		_, err := s.Login(ctx, LoginInput{Phone: "+251911000001", Password: "Secret123!"})
		require.ErrorIs(t, err, ErrAccountDisabled)
	})
}

func TestRefresh(t *testing.T) {
	ctx := context.Background()

	t.Run("rotation issues a new token and revokes the old one", func(t *testing.T) {
		s, _, _ := newSvc()
		reg, _ := s.Register(ctx, validRegister())
		r1 := reg.Tokens.RefreshToken

		res, err := s.Refresh(ctx, r1, "", "")
		require.NoError(t, err)
		require.NotEqual(t, r1, res.Tokens.RefreshToken)

		// New token works
		_, err = s.Refresh(ctx, res.Tokens.RefreshToken, "", "")
		require.NoError(t, err)
	})

	t.Run("reusing a rotated token revokes the whole family", func(t *testing.T) {
		s, _, _ := newSvc()
		reg, _ := s.Register(ctx, validRegister())
		r1 := reg.Tokens.RefreshToken

		r2res, err := s.Refresh(ctx, r1, "", "")
		require.NoError(t, err)

		_, err = s.Refresh(ctx, r1, "", "") // replay of old token
		require.ErrorIs(t, err, ErrInvalidRefreshToken)

		// The newer token was revoked too
		_, err = s.Refresh(ctx, r2res.Tokens.RefreshToken, "", "")
		require.ErrorIs(t, err, ErrInvalidRefreshToken)
	})

	t.Run("unknown token", func(t *testing.T) {
		s, _, _ := newSvc()
		_, err := s.Refresh(ctx, "garbage", "", "")
		require.ErrorIs(t, err, ErrInvalidRefreshToken)
	})

	t.Run("expired token", func(t *testing.T) {
		s, _, _ := newSvc()
		reg, _ := s.Register(ctx, validRegister())
		s.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
		_, err := s.Refresh(ctx, reg.Tokens.RefreshToken, "", "")
		require.ErrorIs(t, err, ErrInvalidRefreshToken)
	})

	t.Run("disabled user cannot refresh", func(t *testing.T) {
		s, users, _ := newSvc()
		reg, _ := s.Register(ctx, validRegister())
		users.byID[reg.User.ID].Active = false
		_, err := s.Refresh(ctx, reg.Tokens.RefreshToken, "", "")
		require.ErrorIs(t, err, ErrAccountDisabled)
	})
}

func TestLogout(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc()
	reg, _ := s.Register(ctx, validRegister())

	require.NoError(t, s.Logout(ctx, reg.Tokens.RefreshToken))
	require.NoError(t, s.Logout(ctx, reg.Tokens.RefreshToken), "logout is idempotent")
	require.NoError(t, s.Logout(ctx, "unknown"), "unknown token is not an error")

	_, err := s.Refresh(ctx, reg.Tokens.RefreshToken, "", "")
	require.ErrorIs(t, err, ErrInvalidRefreshToken)
}

func TestMe(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newSvc()
	reg, _ := s.Register(ctx, validRegister())

	u, err := s.Me(ctx, reg.User.ID)
	require.NoError(t, err)
	require.Equal(t, "Abel Tesfaye", u.FullName)

	_, err = s.Me(ctx, uuid.New())
	require.ErrorIs(t, err, user.ErrNotFound)
}
