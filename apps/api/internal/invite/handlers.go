package invite

// Invite handlers (specs/api.md §2.8): admin-only invite create, list and
// revoke. They implement the generated strict-server interface
// (specs/api.md §1.1); service errors are mapped to *httpx.StatusError here
// and only here (standards §5).

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for /invites.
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

// NewHandlers builds the invite handlers.
func NewHandlers(service *Service, authn *auth.Authenticator, gate *httpx.SetupGate, baseURL string) *Handlers {
	return &Handlers{Service: service, Authn: authn, Gate: gate, BaseURL: baseURL}
}

// ListInvites GET /invites: live, unused invites.
func (h *Handlers) ListInvites(ctx context.Context, _ openapi.ListInvitesRequestObject) (openapi.ListInvitesResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	if _, err := h.Authn.AdminUser(httpx.RequestFrom(ctx)); err != nil {
		return nil, err
	}
	invites, err := h.Service.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]openapi.Invite, 0, len(invites))
	for _, inv := range invites {
		items = append(items, toAPIInvite(inv))
	}
	return openapi.ListInvites200JSONResponse(openapi.InviteList{Items: items}), nil
}

// PostInvite POST /invites: creates an invite and returns its link once.
func (h *Handlers) PostInvite(ctx context.Context, request openapi.PostInviteRequestObject) (openapi.PostInviteResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	caller, err := h.Authn.AdminUser(httpx.RequestFrom(ctx))
	if err != nil {
		return nil, err
	}
	body := *request.Body
	in := CreateInput{Role: ref.UserRole(body.Role)}
	if body.Email != nil {
		in.Email = string(*body.Email)
	}
	if body.ExpiresInDays != nil {
		in.ExpiresInDays = *body.ExpiresInDays
	}
	created, err := h.Service.Create(ctx, caller.ID, in)
	if err != nil {
		return nil, mapError(err)
	}
	r := httpx.RequestFrom(ctx)
	return openapi.PostInvite201JSONResponse(openapi.InviteCreated{
		Id:        openapi_types.UUID(created.ID),
		Url:       inviteURL(r, h.BaseURL, created.Token),
		ExpiresAt: created.ExpiresAt.UTC(),
	}), nil
}

// DeleteInvite DELETE /invites/{inviteId}: revokes an invite.
func (h *Handlers) DeleteInvite(ctx context.Context, request openapi.DeleteInviteRequestObject) (openapi.DeleteInviteResponseObject, error) {
	if err := httpx.GuardSetupErr(h.Gate); err != nil {
		return nil, err
	}
	if _, err := h.Authn.AdminUser(httpx.RequestFrom(ctx)); err != nil {
		return nil, err
	}
	if err := h.Service.Revoke(ctx, uuid.UUID(request.InviteId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteInvite204Response{}, nil
}

// inviteURL builds the signup link: the configured base URL
// (THICKET_BASE_URL) or, when unset, the request's own scheme and host
// through trusted proxies (specs/configuration.md §1.1). The token is
// base64url, so it needs no escaping.
func inviteURL(r *http.Request, baseURL, token string) string {
	base := strings.TrimRight(baseURL, "/")
	if base == "" {
		scheme := "http"
		if auth.RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context())) {
			scheme = "https"
		}
		base = scheme + "://" + r.Host
	}
	return base + "/signup?invite=" + token
}

func toAPIInvite(inv Invite) openapi.Invite {
	api := openapi.Invite{
		Id:        openapi_types.UUID(inv.ID),
		Role:      openapi.InviteRole(inv.Role),
		ExpiresAt: inv.ExpiresAt.UTC(),
		CreatedAt: inv.CreatedAt.UTC(),
	}
	if inv.Email != nil {
		api.Email = inv.Email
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
	default:
		return err
	}
}
