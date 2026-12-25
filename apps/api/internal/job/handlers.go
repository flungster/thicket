package job

// Job handlers (specs/api.md §2.10). GET /jobs/{jobId} is the only job
// endpoint in M5; the system-wide listing arrives with M7. A job is visible
// to its creator and to admins; anyone else gets 404, never 403
// (specs/api.md §1.6).

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
)

// Handlers implements the OpenAPI strict-server methods for /jobs.
type Handlers struct {
	Pool  *pgxpool.Pool
	Authn *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
}

// NewHandlers builds the job handlers.
func NewHandlers(pool *pgxpool.Pool, authn *auth.Authenticator, gate *httpx.SetupGate) *Handlers {
	return &Handlers{Pool: pool, Authn: authn, Gate: gate}
}

// caller runs the setup gate and resolves the signed-in user.
func (h *Handlers) caller(ctx context.Context) (auth.User, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return auth.User{}, err
	}
	u, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return auth.User{}, httpx.ErrUnauthenticated
	}
	return u, nil
}

// GetJob GET /jobs/{jobId}: one job for its creator or an admin.
func (h *Handlers) GetJob(ctx context.Context, request openapi.GetJobRequestObject) (openapi.GetJobResponseObject, error) {
	u, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(request.JobId.String())
	if err != nil {
		return nil, httpx.ErrNotFound
	}
	row, err := db.New(h.Pool).GetJobById(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, httpx.ErrNotFound
		}
		return nil, err
	}
	creator := pgutil.Ptr(row.CreatedBy)
	if creator == nil || *creator != u.ID {
		if u.Role != ref.UserRoleAdmin {
			return nil, httpx.ErrNotFound
		}
	}
	return openapi.GetJob200JSONResponse(toAPIJob(row)), nil
}

// toAPIJob maps a job row onto the wire shape (specs/api.md §2.10).
func toAPIJob(row db.Job) openapi.Job {
	job := openapi.Job{
		Id:        openapi_types.UUID(row.ID.Bytes),
		Kind:      string(row.JobKindKey),
		Status:    string(row.JobStatusKey),
		CreatedAt: row.CreatedAt.Time.UTC(),
	}
	if len(row.Result) > 0 {
		var result map[string]any
		if err := json.Unmarshal(row.Result, &result); err == nil {
			job.Result = &result
		}
	}
	if row.LastError.Valid {
		job.Error = &row.LastError.String
	}
	if row.FinishedAt.Valid {
		finished := row.FinishedAt.Time.UTC()
		job.FinishedAt = &finished
	}
	return job
}
