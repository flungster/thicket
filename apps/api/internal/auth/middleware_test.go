package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

func TestCallerAndAdmin(t *testing.T) {
	anonymous := context.Background()
	member := WithUser(anonymous, User{Username: "ann", Role: ref.UserRoleMember})
	admin := WithUser(anonymous, User{Username: "root", Role: ref.UserRoleAdmin})
	for _, tc := range []struct {
		name string
		get  func(context.Context) (User, error)
		ctx  context.Context
		user string
		err  error
	}{
		{"caller, anonymous", Caller, anonymous, "", httpx.ErrUnauthenticated},
		{"caller, member", Caller, member, "ann", nil},
		{"admin, anonymous", Admin, anonymous, "", httpx.ErrUnauthenticated},
		{"admin, member", Admin, member, "", httpx.ErrAdminsOnly},
		{"admin, admin", Admin, admin, "root", nil},
	} {
		if u, err := tc.get(tc.ctx); u.Username != tc.user || !errors.Is(err, tc.err) {
			t.Errorf("%s: %q, %v; want %q, %v", tc.name, u.Username, err, tc.user, tc.err)
		}
	}
}
