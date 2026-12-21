// Package api implements the generated OpenAPI server interface
// (packages/api-schema/openapi.yaml). Handlers decode via the generated
// types and never hand-parse JSON (specs/api.md §1.1); business logic lives
// in internal/auth, internal/setup and the other domain packages.
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setup"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// Deps are the collaborators the API server needs.
type Deps struct {
	Auth          *auth.Service
	Authenticator *auth.Authenticator
	Limiter       *auth.LoginLimiter
	Setup         *setup.Service
	Space         *space.Service
	// SetupGate reports whether setup has run; authenticated endpoints
	// answer 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	SetupGate *SetupGate
}

// Server implements ServerInterface.
type Server struct {
	deps Deps
}

// NewServer returns the API server with its collaborators.
func NewServer(deps Deps) *Server { return &Server{deps: deps} }

// Handler returns the strict-server chi handler for mounting under /api/v1.
// The router carries the JSON error envelope for unmatched paths.
func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { httpx.WriteNotFound(w) })
	return HandlerFromMux(s, r)
}

// --- setup (#2.2) ---

// GetSetup GET /setup.
func (s *Server) GetSetup(w http.ResponseWriter, r *http.Request) {
	required, err := s.deps.Setup.Required(r.Context())
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	writeJSON(w, http.StatusOK, SetupStatus{Required: required})
}

// PostSetup POST /setup: creates the admin, sets workspace.name, generates
// secrets and logs the caller in. 409 SETUP_COMPLETE once any user exists.
func (s *Server) PostSetup(w http.ResponseWriter, r *http.Request) {
	var req PostSetupJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	fields := map[string]string{}
	if req.WorkspaceName == "" || len(req.WorkspaceName) > 100 {
		fields["workspaceName"] = "must be 1-100 characters"
	}
	if req.DisplayName == "" || len(req.DisplayName) > 100 {
		fields["displayName"] = "must be 1-100 characters"
	}
	if len(req.Password) < auth.MinPasswordLength || len(req.Password) > auth.MaxPasswordLength {
		fields["password"] = "must be 10-256 characters"
	}
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}

	id, err := s.deps.Setup.Run(r.Context(), setup.Input{
		WorkspaceName: req.WorkspaceName,
		Email:         string(req.Email),
		Username:      req.Username,
		DisplayName:   req.DisplayName,
		Password:      req.Password,
	})
	if err != nil {
		switch {
		case errors.Is(err, setup.ErrComplete):
			httpx.WriteError(w, http.StatusConflict, httpx.CodeSetupComplete,
				"Setup has already been completed.", nil)
		case errors.Is(err, auth.ErrInvalidCredentials):
			httpx.WriteValidationFailed(w, map[string]string{"password": "must be 10-256 characters"})
		default:
			httpx.WriteInternal(w)
		}
		return
	}

	user, err := s.deps.Auth.GetUser(r.Context(), id)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	if s.deps.SetupGate != nil {
		s.deps.SetupGate.MarkDone()
	}
	s.login(w, r, user, http.StatusCreated)
}

// --- auth (#2.2) ---

// PostLogin POST /auth/login. Rate limited per IP and identifier; the same
// 401 covers unknown user, wrong password and disabled user.
func (s *Server) PostLogin(w http.ResponseWriter, r *http.Request) {
	var req PostLoginJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.Login == "" || req.Password == "" {
		httpx.WriteValidationFailed(w, map[string]string{"login": "required", "password": "required"})
		return
	}
	if !s.deps.Limiter.AllowLogin(httpx.ClientIP(r), req.Login) {
		writeRateLimited(w)
		return
	}
	user, err := s.deps.Auth.Login(r.Context(), req.Login, req.Password)
	if err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated,
				"Email or password is incorrect.", nil)
			return
		}
		httpx.WriteInternal(w)
		return
	}
	s.login(w, r, user, http.StatusOK)
}

// login mints a session, sets the cookie and returns the user with status.
func (s *Server) login(w http.ResponseWriter, r *http.Request, user auth.User, status int) {
	token, sess, err := s.deps.Auth.CreateSession(r.Context(), user.ID, r.UserAgent(), httpx.ClientAddr(r))
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	auth.SetSessionCookie(w, token, sess.ExpiresAt, auth.SecureCookies(r))
	writeJSON(w, status, toAPIUser(user))
}

// PostLogout POST /auth/logout.
func (s *Server) PostLogout(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	if _, ok := s.user(w, r); !ok {
		return
	}
	if sess, err := s.currentSession(r); err == nil {
		_ = s.deps.Auth.Revoke(r.Context(), sess.ID)
	}
	auth.ClearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// GetMe GET /me.
func (s *Server) GetMe(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(u))
}

// PatchMe PATCH /me.
func (s *Server) PatchMe(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PatchMeJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.DisplayName == "" || len(req.DisplayName) > 100 {
		httpx.WriteValidationFailed(w, map[string]string{"displayName": "must be 1-100 characters"})
		return
	}
	updated, err := s.deps.Auth.SetDisplayName(r.Context(), u.ID, req.DisplayName)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	writeJSON(w, http.StatusOK, toAPIUser(updated))
}

// PostMePassword POST /me/password: verifies the current password and
// revokes every other session.
func (s *Server) PostMePassword(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PostMePasswordJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if len(req.NewPassword) < auth.MinPasswordLength || len(req.NewPassword) > auth.MaxPasswordLength {
		httpx.WriteValidationFailed(w, map[string]string{"newPassword": "must be 10-256 characters"})
		return
	}
	if err := s.deps.Auth.ChangePassword(r.Context(), u.ID, req.CurrentPassword, req.NewPassword); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated,
				"Email or password is incorrect.", nil)
			return
		}
		httpx.WriteInternal(w)
		return
	}
	// Keep the current session, revoke all others.
	if token, err := auth.TokenFromRequest(r); err == nil {
		if sess, err := s.deps.Auth.Authenticate(r.Context(), token); err == nil {
			if err := s.deps.Auth.RevokeAllExcept(r.Context(), u.ID, sess.ID); err != nil {
				httpx.WriteInternal(w)
				return
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- spaces (#2.3) ---

// GetSpaces GET /spaces: spaces visible to the caller, ordered by name.
func (s *Server) GetSpaces(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	spaces, err := s.deps.Space.List(r.Context(), u)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	items := make([]Space, 0, len(spaces))
	for _, sp := range spaces {
		items = append(items, toAPISpace(sp))
	}
	writeJSON(w, http.StatusOK, SpaceList{Items: items})
}

// PostSpaces POST /spaces: creates a space; the caller becomes OWNER.
func (s *Server) PostSpaces(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PostSpacesJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := spaceCreateFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	sp, err := s.deps.Space.Create(r.Context(), u, in)
	if err != nil {
		writeSpaceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toAPISpace(sp))
}

// GetSpace GET /spaces/{spaceId}.
func (s *Server) GetSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	sp, err := s.deps.Space.Get(r.Context(), u, uuidOf(spaceId))
	if err != nil {
		writeSpaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISpace(sp))
}

// PatchSpace PATCH /spaces/{spaceId} (owner only).
func (s *Server) PatchSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req PatchSpaceJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := spacePatchFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	sp, err := s.deps.Space.Update(r.Context(), u, uuidOf(spaceId), in)
	if err != nil {
		writeSpaceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toAPISpace(sp))
}

// DeleteSpace DELETE /spaces/{spaceId} (owner only): soft-deletes the space
// and all its pages.
func (s *Server) DeleteSpace(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if err := s.deps.Space.Delete(r.Context(), u, uuidOf(spaceId)); err != nil {
		writeSpaceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// spaceCreateFromRequest validates a create body and maps it to the service
// input; fields collects validation errors.
func spaceCreateFromRequest(req SpaceCreateRequest) (space.CreateInput, map[string]string) {
	fields := map[string]string{}
	in := space.CreateInput{}
	if req.Name == "" || len(req.Name) > 100 {
		fields["name"] = "must be 1-100 characters"
	} else {
		in.Name = req.Name
	}
	if req.Description != nil && len(*req.Description) > 1000 {
		fields["description"] = "must be at most 1000 characters"
	} else if req.Description != nil {
		in.Description = *req.Description
	}
	if req.Icon != nil && len(*req.Icon) > 32 {
		fields["icon"] = "must be at most 32 characters"
	} else if req.Icon != nil {
		in.Icon = *req.Icon
	}
	if req.Slug != nil {
		in.Slug = *req.Slug
	}
	if req.Visibility != nil {
		v := ref.SpaceVisibility(*req.Visibility)
		if !v.Valid() {
			fields["visibility"] = "must be PRIVATE, MEMBERS or PUBLIC"
		}
		in.Visibility = v
	}
	return in, fields
}

// spacePatchFromRequest validates a patch body; an empty patch is invalid.
func spacePatchFromRequest(req SpacePatchRequest) (space.UpdateInput, map[string]string) {
	fields := map[string]string{}
	in := space.UpdateInput{}
	if req.Name == nil && req.Slug == nil && req.Icon == nil && req.Description == nil && req.Visibility == nil {
		fields["body"] = "at least one field is required"
		return in, fields
	}
	if req.Name != nil {
		if *req.Name == "" || len(*req.Name) > 100 {
			fields["name"] = "must be 1-100 characters"
		} else {
			in.Name = req.Name
		}
	}
	if req.Slug != nil {
		in.Slug = req.Slug
	}
	if req.Icon != nil {
		if len(*req.Icon) > 32 {
			fields["icon"] = "must be at most 32 characters"
		} else {
			in.Icon = req.Icon
		}
	}
	if req.Description != nil {
		if len(*req.Description) > 1000 {
			fields["description"] = "must be at most 1000 characters"
		} else {
			in.Description = req.Description
		}
	}
	if req.Visibility != nil {
		v := ref.SpaceVisibility(*req.Visibility)
		if !v.Valid() {
			fields["visibility"] = "must be PRIVATE, MEMBERS or PUBLIC"
		} else {
			in.Visibility = &v
		}
	}
	return in, fields
}

// writeSpaceError maps space service errors to the envelope: invisible
// resources are 404, visible-but-not-editable is 403, slug collisions 409
// (specs/api.md §1.6, §2.3).
func writeSpaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, space.ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, space.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"You are not allowed to change this space.", nil)
	case errors.Is(err, space.ErrSlugTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict,
			"That slug is already in use.", nil)
	default:
		httpx.WriteInternal(w)
	}
}

func toAPISpace(sp space.Space) Space {
	return Space{
		Id:          openapi_types.UUID(sp.ID),
		Slug:        sp.Slug,
		Name:        sp.Name,
		Description: sp.Description,
		Icon:        sp.Icon,
		Visibility:  SpaceVisibility(sp.Visibility),
		MyRole:      SpaceMyRole(sp.MyRole),
		CreatedAt:   sp.CreatedAt.UTC(),
		UpdatedAt:   sp.UpdatedAt.UTC(),
	}
}

func uuidOf(id openapi_types.UUID) uuid.UUID { return uuid.UUID(id) }

// guardSetup answers 503 SETUP_REQUIRED on authenticated endpoints until
// setup has run (specs/api.md §1.2).
func (s *Server) guardSetup(w http.ResponseWriter, r *http.Request) bool {
	if s.deps.SetupGate != nil && !s.deps.SetupGate.Done() {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeSetupRequired,
			"Setup has not been completed yet.", nil)
		return false
	}
	return true
}

// user resolves the caller; on failure it has written the response.
func (s *Server) user(w http.ResponseWriter, r *http.Request) (auth.User, bool) {
	u, err := s.deps.Authenticator.User(r)
	if err != nil {
		writeUnauthenticated(w)
		return auth.User{}, false
	}
	return u, true
}

// currentSession resolves the caller's live session, if any.
func (s *Server) currentSession(r *http.Request) (auth.Session, error) {
	token, err := auth.TokenFromRequest(r)
	if err != nil {
		return auth.Session{}, err
	}
	return s.deps.Auth.Authenticate(r.Context(), token)
}

// --- helpers ---

func writeJSON(w http.ResponseWriter, status int, v any) {
	httpx.WriteJSON(w, status, v)
}

func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "Sign in to continue.", nil)
}

func writeRateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	httpx.WriteError(w, http.StatusTooManyRequests, httpx.CodeRateLimited,
		"Too many attempts. Try again later.", nil)
}

// decodeJSON decodes the request body into v or writes 400 VALIDATION_FAILED.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		httpx.WriteValidationFailed(w, map[string]string{"body": "invalid JSON"})
		return errors.New("decode: " + err.Error())
	}
	return nil
}

func toAPIUser(u auth.User) User {
	return User{
		Id:          openapi_types.UUID(u.ID),
		Email:       openapi_types.Email(u.Email),
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        UserRole(u.Role),
		Disabled:    u.Disabled,
		CreatedAt:   u.CreatedAt.UTC(),
		LastLoginAt: ptrUTC(u.LastLoginAt),
	}
}

func ptrUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}
