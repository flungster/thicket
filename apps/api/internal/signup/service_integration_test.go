//go:build integration

package signup_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/invite"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/signup"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

const testPassword = "correct horse battery staple"

// newService gives each test a migrated database and a signup service.
func newService(t *testing.T) (*signup.Service, *db.Queries, context.Context) {
	t.Helper()

	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)

	return signup.New(pool, setting.New(db.New(pool))), db.New(pool), ctx
}

// seedUser creates a live member and returns its email, username and ID.
func seedUser(t *testing.T, ctx context.Context, q *db.Queries, name string) (string, string, uuid.UUID) {
	t.Helper()

	suffix := uuid.NewString()[:8]

	row, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:       name + "-" + suffix + "@example.com",
		Username:    name,
		DisplayName: "Taken",
		PasswordHash: pgtype.Text{
			String: "$argon2id$v=19$m=19456,t=2,p=1$ZG91c2FsdGRvZG91c2FsdA$00",
			Valid:  true,
		},
		RoleKey: ref.UserRoleMember,
	})
	if err != nil {
		t.Fatalf("create user %s: %v", name, err)
	}

	return row.Email.(string), row.Username.(string), uuid.UUID(row.ID.Bytes)
}

// A bad invite must give 403 even when the email or username is taken:
// otherwise signup probes leak which addresses exist (R5-F16).
func TestBadInviteMasksTakenFields(t *testing.T) {
	t.Parallel()

	svc, q, ctx := newService(t)

	for _, mode := range []ref.SignupMode{ref.SignupModeInviteOnly, ref.SignupModeOpen} {
		settings := setting.New(q)

		if err := settings.Set(ctx, setting.AuthSignupMode, string(mode)); err != nil {
			t.Fatalf("set %s to %s: %v", setting.AuthSignupMode, mode, err)
		}

		suffix := uuid.NewString()[:8]
		email, username, _ := seedUser(t, ctx, q, "ann"+suffix)

		in := signup.Input{
			Invite:      "not-a-valid-token", // unknown token, no expiry to fall back on
			Email:       email,               // taken before the fix this answered 409
			Username:    "new" + suffix,      // fresh username
			DisplayName: "Newbie",
			Password:    testPassword,
		}

		if _, err := svc.Run(ctx, in); !errors.Is(err, signup.ErrInvalidInvite) {
			t.Errorf("bad invite with taken email = %v, want ErrInvalidInvite", err)
		}

		in.Email = "fresh-" + suffix + "@example.com"
		in.Username = username // taken before the fix this answered 409

		if _, err := svc.Run(ctx, in); !errors.Is(err, signup.ErrInvalidInvite) {
			t.Errorf("bad invite with taken username = %v, want ErrInvalidInvite", err)
		}

		in.Email = email // both taken before the fix this answered 409

		if _, err := svc.Run(ctx, in); !errors.Is(err, signup.ErrInvalidInvite) {
			t.Errorf("bad invite with both taken = %v, want ErrInvalidInvite", err)
		}
	}
}

// A valid invite is consumed by the first signup; a second attempt with the
// same token behaves like an unknown one.
func TestValidInviteConsumedOnce(t *testing.T) {
	t.Parallel()

	svc, q, ctx := newService(t)

	settings := setting.New(q)
	if err := settings.Set(ctx, setting.AuthSignupMode, string(ref.SignupModeOpen)); err != nil {
		t.Fatalf("set %s to OPEN: %v", setting.AuthSignupMode, err)
	}

	token := invite.TokenString([]byte("0123456789abcdef0123456789abcdef"))

	hash, err := invite.HashToken(token)
	if err != nil {
		t.Fatalf("hash invite token: %v", err)
	}

	_, _, rootID := seedUser(t, ctx, q, "root")

	if _, err := q.CreateInvite(ctx, db.CreateInviteParams{
		TokenHash: hash,
		RoleKey:   ref.UserRoleAdmin,
		Email:     nil, // usable by anyone until used or expired
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
		CreatedBy: pgutil.UUID(rootID),
	}); err != nil {
		t.Fatalf("create invite: %v", err)
	}

	suffix := uuid.NewString()[:8]

	in := signup.Input{
		Invite:      token,
		Email:       "carol-" + suffix + "@example.com",
		Username:    "carol" + suffix,
		DisplayName: "Carol",
		Password:    testPassword,
	}

	user, err := svc.Run(ctx, in)
	if err != nil {
		t.Fatalf("signup with a valid invite: %v", err)
	}

	if user.Role != ref.UserRoleAdmin {
		t.Errorf("role from invite = %s, want %s", user.Role, ref.UserRoleAdmin)
	}

	in.Email = "dave-" + suffix + "@example.com"
	in.Username = "dave" + suffix

	if _, err := svc.Run(ctx, in); !errors.Is(err, signup.ErrInvalidInvite) {
		t.Errorf("signup with a used invite = %v, want ErrInvalidInvite", err)
	}

	in.Email = "erin-" + suffix + "@example.com" // fresh fields, used invite
	if _, err := svc.Run(ctx, in); !errors.Is(err, signup.ErrInvalidInvite) {
		t.Errorf("signup with a used invite again = %v, want ErrInvalidInvite", err)
	}
}
