package api

import (
	"context"
	"net/http"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// access says who may call an operation.
type access int

const (
	signedIn    access = iota // the default: setup has run and the caller is signed in
	public                    // anyone, once setup has run
	beforeSetup               // anyone, even before setup has run
)

// operationAccess lists every operation that is not signedIn, by its generated
// name. An operation missing here needs a session, so forgetting one closes it.
// It must agree with the operations without `security` in openapi.yaml.
var operationAccess = map[string]access{
	"GetSetup":      beforeSetup,
	"PostSetup":     beforeSetup,
	"PostLogin":     beforeSetup, // without users it answers 401 like any wrong login
	"GetSignupInfo": public,
	"PostSignup":    public,
	// The maintenance flag is public and stays reachable during a restore
	// (API§2.11 step 2), so it must not wait for a session or the gate.
	"GetMaintenance": beforeSetup,
}

// checkAccess answers 503 SETUP_REQUIRED or 401 UNAUTHENTICATED before a handler
// runs (specs/api.md §1.2, §1.5), and stores the caller for auth.Caller.
func checkAccess(authn *auth.Authenticator, gate *httpx.SetupGate) openapi.StrictMiddlewareFunc {
	return func(next openapi.StrictHandlerFunc, operation string) openapi.StrictHandlerFunc {
		need := operationAccess[operation]
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			if need != beforeSetup && !gate.Done() {
				return nil, httpx.ErrSetupRequired
			}
			if need == signedIn {
				u, err := authn.User(r)
				if err != nil {
					return nil, httpx.ErrUnauthenticated
				}
				ctx = auth.WithUser(ctx, u)
			}
			return next(ctx, w, r, request)
		}
	}
}
