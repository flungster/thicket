package share

// Share handlers (specs/api.md §2.8): publish, the page's share, update and
// unpublish. They implement the generated strict-server interface
// (specs/api.md §1.1); service errors are mapped to *httpx.StatusError here
// and only here (standards §5).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for /shares.
type Handlers struct {
	Service *Service
	Authn   *auth.Authenticator
	// Gate reports whether setup has run; these endpoints answer
	// 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	Gate *httpx.SetupGate
	// BaseURL is THICKET_BASE_URL; when empty the link is derived from
	// the request (specs/configuration.md §1.1).
	BaseURL string
}

// NewHandlers builds the share handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate, baseURL string) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate, BaseURL: baseURL}
}

// ListShares GET /shares?pageId=: the page's own share, so zero or one.
func (h *Handlers) ListShares(ctx context.Context, request openapi.ListSharesRequestObject) (openapi.ListSharesResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	caller, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	shares, err := h.Service.ListForPage(ctx, caller, uuid.UUID(request.Params.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.Share, 0, len(shares))
	for _, sh := range shares {
		items = append(items, toAPIShare(sh, h.shareURL(ctx, sh.Token)))
	}
	return openapi.ListShares200JSONResponse(openapi.ShareList{Items: items}), nil
}

// PostShare POST /shares: publishes the page and all its subpages.
func (h *Handlers) PostShare(ctx context.Context, request openapi.PostShareRequestObject) (openapi.PostShareResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	caller, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	body := *request.Body
	in := CreateInput{PageID: uuid.UUID(body.PageId)}
	if body.Password != nil {
		in.Password = body.Password
	}
	if body.ExpiresAt != nil {
		in.ExpiresAt = body.ExpiresAt
	}
	created, err := h.Service.Create(ctx, caller, in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostShare201JSONResponse(
		toAPIShare(created, h.shareURL(ctx, created.Token))), nil
}

// PatchShare PATCH /shares/{shareId}: changes the password or expiry; a
// JSON null removes the value, an omitted field leaves it. The link does
// not change.
func (h *Handlers) PatchShare(ctx context.Context, request openapi.PatchShareRequestObject) (openapi.PatchShareResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	caller, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	in, bad := decodeUpdate(*request.Body)
	if bad != nil {
		return nil, bad
	}
	updated, err := h.Service.Update(ctx, caller, uuid.UUID(request.ShareId), in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PatchShare200JSONResponse(
		toAPIShare(updated, h.shareURL(ctx, updated.Token))), nil
}

// DeleteShare DELETE /shares/{shareId}: unpublishes the share.
func (h *Handlers) DeleteShare(ctx context.Context, request openapi.DeleteShareRequestObject) (openapi.DeleteShareResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	caller, err := h.Authn.User(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, httpx.ErrUnauthenticated
	}
	if err := h.Service.Unpublish(ctx, caller, uuid.UUID(request.ShareId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteShare204Response{}, nil
}

// decodeUpdate turns the raw JSON fields into an UpdateInput. A field is
// "present" when the request carries it at all; null clears it. A malformed
// value is a 400 with field details.
func decodeUpdate(body openapi.ShareUpdateRequest) (UpdateInput, error) {
	invalid := validation.Errors{}
	var in UpdateInput

	if len(body.Password) > 0 {
		if string(body.Password) == "null" {
			in.ClearPassword = true
		} else {
			var pw string
			if err := json.Unmarshal(body.Password, &pw); err != nil {
				invalid["password"] = "must be a string or null"
			} else {
				in.Password = &pw
			}
		}
	}
	if len(body.ExpiresAt) > 0 {
		if string(body.ExpiresAt) == "null" {
			in.ClearExpiry = true
		} else {
			var at time.Time
			if err := json.Unmarshal(body.ExpiresAt, &at); err != nil {
				invalid["expiresAt"] = "must be a timestamp or null"
			} else {
				in.ExpiresAt = &at
			}
		}
	}
	if err := invalid.Err(); err != nil {
		return UpdateInput{}, err
	}
	return in, nil
}

// shareURL builds the share link: the configured base URL
// (THICKET_BASE_URL) or, when unset, the request's own scheme and host
// through trusted proxies (specs/configuration.md §1.1). The token is
// base64url, so it needs no escaping.
func (h *Handlers) shareURL(ctx context.Context, token string) string {
	base := strings.TrimRight(h.BaseURL, "/")
	if base == "" {
		r := httpx.RequestFrom(ctx)
		scheme := "http"
		if auth.RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context())) {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return base + "/share/" + token
}

func toAPIShare(sh Share, url string) openapi.Share {
	api := openapi.Share{
		Id:          openapi_types.UUID(sh.ID),
		PageId:      openapi_types.UUID(sh.PageID),
		Url:         url,
		HasPassword: sh.PasswordHash != nil,
	}
	if sh.ExpiresAt != nil {
		at := sh.ExpiresAt.UTC()
		api.ExpiresAt = &at
	}
	return api
}

// mapError maps service errors onto the envelope (specs/api.md §1.2).
func mapError(err error) error {
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrForbidden):
		return &httpx.StatusError{
			Status:  http.StatusForbidden,
			Code:    httpx.CodeForbidden,
			Message: "You cannot manage the share for this page.",
		}
	case errors.Is(err, ErrAlreadyShared):
		return &httpx.StatusError{
			Status:  http.StatusConflict,
			Code:    httpx.CodeConflict,
			Message: "This page is already published.",
		}
	default:
		return err
	}
}
