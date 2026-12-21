// Package api implements the generated OpenAPI server interface
// (packages/api-schema/openapi.yaml). Handlers decode via the generated
// types and never hand-parse JSON (specs/api.md §1.1); business logic lives
// in internal/auth, internal/setup and the other domain packages.
package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/page"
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
	Page          *page.Service
	// File serves attachments (specs/api.md §2.5).
	File *file.Service
	// SetupGate reports whether setup has run; authenticated endpoints
	// answer 503 SETUP_REQUIRED until it has (specs/api.md §1.2).
	SetupGate *SetupGate
}

// Server implements openapi.ServerInterface.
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
	return openapi.HandlerFromMux(s, r)
}

// --- setup (#2.2) ---

// GetSetup GET /setup.
func (s *Server) GetSetup(w http.ResponseWriter, r *http.Request) {
	required, err := s.deps.Setup.Required(r.Context())
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.SetupStatus{Required: required})
}

// PostSetup POST /setup: creates the admin, sets workspace.name, generates
// secrets and logs the caller in. 409 SETUP_COMPLETE once any user exists.
func (s *Server) PostSetup(w http.ResponseWriter, r *http.Request) {
	var req openapi.PostSetupJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	fields := map[string]string{}
	if req.WorkspaceName == "" || utf8.RuneCountInString(req.WorkspaceName) > 100 {
		fields["workspaceName"] = "must be 1-100 characters"
	}
	if req.DisplayName == "" || utf8.RuneCountInString(req.DisplayName) > 100 {
		fields["displayName"] = "must be 1-100 characters"
	}
	if utf8.RuneCountInString(req.Password) < auth.MinPasswordLength || utf8.RuneCountInString(req.Password) > auth.MaxPasswordLength {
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
	var req openapi.PostLoginJSONRequestBody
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
	httpx.WriteJSON(w, status, toAPIUser(user))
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
	httpx.WriteJSON(w, http.StatusOK, toAPIUser(u))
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
	var req openapi.PatchMeJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if req.DisplayName == "" || utf8.RuneCountInString(req.DisplayName) > 100 {
		httpx.WriteValidationFailed(w, map[string]string{"displayName": "must be 1-100 characters"})
		return
	}
	updated, err := s.deps.Auth.SetDisplayName(r.Context(), u.ID, req.DisplayName)
	if err != nil {
		httpx.WriteInternal(w)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAPIUser(updated))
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
	var req openapi.PostMePasswordJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	if utf8.RuneCountInString(req.NewPassword) < auth.MinPasswordLength || utf8.RuneCountInString(req.NewPassword) > auth.MaxPasswordLength {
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
	items := make([]openapi.Space, 0, len(spaces))
	for _, sp := range spaces {
		items = append(items, toAPISpace(sp))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.SpaceList{Items: items})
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
	var req openapi.PostSpacesJSONRequestBody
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
	httpx.WriteJSON(w, http.StatusCreated, toAPISpace(sp))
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
	httpx.WriteJSON(w, http.StatusOK, toAPISpace(sp))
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
	var req openapi.PatchSpaceJSONRequestBody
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
	httpx.WriteJSON(w, http.StatusOK, toAPISpace(sp))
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
func spaceCreateFromRequest(req openapi.SpaceCreateRequest) (space.CreateInput, map[string]string) {
	fields := map[string]string{}
	in := space.CreateInput{}
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 100 {
		fields["name"] = "must be 1-100 characters"
	} else {
		in.Name = req.Name
	}
	if req.Description != nil && utf8.RuneCountInString(*req.Description) > 1000 {
		fields["description"] = "must be at most 1000 characters"
	} else if req.Description != nil {
		in.Description = *req.Description
	}
	if req.Icon != nil && utf8.RuneCountInString(*req.Icon) > 32 {
		fields["icon"] = "must be at most 32 characters"
	} else if req.Icon != nil {
		in.Icon = *req.Icon
	}
	if req.Slug != nil {
		in.Slug = *req.Slug
	}
	return in, fields
}

// spacePatchFromRequest validates a patch body; an empty patch is invalid.
func spacePatchFromRequest(req openapi.SpacePatchRequest) (space.UpdateInput, map[string]string) {
	fields := map[string]string{}
	in := space.UpdateInput{}
	if req.Name == nil && req.Slug == nil && req.Icon == nil && req.Description == nil && req.Visibility == nil {
		fields["body"] = "at least one field is required"
		return in, fields
	}
	if req.Name != nil {
		if *req.Name == "" || utf8.RuneCountInString(*req.Name) > 100 {
			fields["name"] = "must be 1-100 characters"
		} else {
			in.Name = req.Name
		}
	}
	if req.Slug != nil {
		in.Slug = req.Slug
	}
	if req.Icon != nil {
		if utf8.RuneCountInString(*req.Icon) > 32 {
			fields["icon"] = "must be at most 32 characters"
		} else {
			in.Icon = req.Icon
		}
	}
	if req.Description != nil {
		if utf8.RuneCountInString(*req.Description) > 1000 {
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
// with details.field, malformed slugs 400 (specs/api.md §1.2, §1.6, §2.3).
func writeSpaceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, space.ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, space.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"You are not allowed to change this space.", nil)
	case errors.Is(err, space.ErrSlugTaken):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict,
			"That slug is already in use.", map[string]any{"field": "slug"})
	case errors.Is(err, space.ErrInvalidSlug):
		httpx.WriteValidationFailed(w, map[string]string{
			"slug": "must match ^[a-z0-9][a-z0-9-]{0,62}$",
		})
	default:
		httpx.WriteInternal(w)
	}
}

func toAPISpace(sp space.Space) openapi.Space {
	return openapi.Space{
		Id:          openapi_types.UUID(sp.ID),
		Slug:        sp.Slug,
		Name:        sp.Name,
		Description: sp.Description,
		Icon:        sp.Icon,
		Visibility:  openapi.SpaceVisibility(sp.Visibility),
		MyRole:      openapi.SpaceMyRole(sp.MyRole),
		CreatedAt:   sp.CreatedAt.UTC(),
		UpdatedAt:   sp.UpdatedAt.UTC(),
	}
}

// --- pages (#2.4) ---

// PostPages POST /pages: creates a page among its siblings.
func (s *Server) PostPages(w http.ResponseWriter, r *http.Request) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var req openapi.PostPagesJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := pageCreateFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	p, err := s.deps.Page.Create(r.Context(), u, in)
	if err != nil {
		writePageError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, toAPIPage(p))
}

// GetPage GET /pages/{pageId}: the page with breadcrumbs and ETag.
func (s *Server) GetPage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	pageID := uuidOf(pageId)
	p, err := s.deps.Page.Get(r.Context(), u, pageID)
	if err != nil {
		writePageError(w, err)
		return
	}
	// Best-effort view tracking for GET /me/recent (specs/api.md §2.4);
	// a failed upsert must not break reading the page.
	_ = s.deps.Page.RecordView(r.Context(), u, pageID)
	writeETag(w, p.Version)
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// GetMeRecent GET /me/recent: recently viewed pages, newest view first.
func (s *Server) GetMeRecent(w http.ResponseWriter, r *http.Request, params openapi.GetMeRecentParams) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	limit := 20
	if params.Limit != nil {
		limit = *params.Limit
	}
	pages, err := s.deps.Page.Recent(r.Context(), u, limit)
	if err != nil {
		writePageError(w, err)
		return
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, toAPIPageSummary(p))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.PageSummaryList{Items: items})
}

// PutPage PUT /pages/{pageId}: versioned write under If-Match.
func (s *Server) PutPage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID, params openapi.PutPageParams) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if params.IfMatch != nil && *params.IfMatch != "" {
		var bad bool
		ifVersion, bad = parseIfMatch(w, *params.IfMatch)
		if bad {
			return
		}
	}
	var req openapi.PutPageJSONRequestBody
	if err := decodeJSON(w, r, &req); err != nil {
		return
	}
	in, fields := pageUpdateFromRequest(req)
	if len(fields) > 0 {
		httpx.WriteValidationFailed(w, fields)
		return
	}
	p, err := s.deps.Page.Update(r.Context(), u, uuidOf(pageId), ifVersion, in)
	if err != nil {
		writePageError(w, err)
		return
	}
	writeETag(w, p.Version)
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// DeletePage DELETE /pages/{pageId}: soft-deletes the page and its subtree.
func (s *Server) DeletePage(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	if err := s.deps.Page.Delete(r.Context(), u, uuidOf(pageId)); err != nil {
		writePageError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PostPageMove POST /pages/{pageId}/move: reparents/repositions a page.
// parentId is decoded manually so JSON null (move to root) stays distinct
// from an omitted field (keep the current parent).
func (s *Server) PostPageMove(w http.ResponseWriter, r *http.Request, pageId openapi_types.UUID) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	// ParentID is a RawMessage, not a pointer: encoding/json sets a pointer
	// field to nil for JSON null, which would erase the root-move signal.
	var raw struct {
		ParentID json.RawMessage     `json:"parentId"`
		BeforeID *openapi_types.UUID `json:"beforeId,omitempty"`
		AfterID  *openapi_types.UUID `json:"afterId,omitempty"`
		SpaceID  *openapi_types.UUID `json:"spaceId,omitempty"`
	}
	if err := decodeJSON(w, r, &raw); err != nil {
		return
	}
	if raw.ParentID == nil && raw.BeforeID == nil && raw.AfterID == nil && raw.SpaceID == nil {
		httpx.WriteValidationFailed(w, map[string]string{"body": "at least one field is required"})
		return
	}
	in := page.MoveInput{}
	if raw.ParentID != nil {
		if string(raw.ParentID) != "null" {
			var id openapi_types.UUID
			if err := json.Unmarshal(raw.ParentID, &id); err != nil {
				httpx.WriteValidationFailed(w, map[string]string{"parentId": "must be a uuid or null"})
				return
			}
			parent := uuidOf(id)
			in.ParentID = &parent
		}
		in.Reparent = true
	}
	if raw.BeforeID != nil {
		before := uuidOf(*raw.BeforeID)
		in.BeforeID = &before
	}
	if raw.AfterID != nil {
		after := uuidOf(*raw.AfterID)
		in.AfterID = &after
	}
	if raw.SpaceID != nil {
		spaceID := uuidOf(*raw.SpaceID)
		in.SpaceID = &spaceID
	}
	p, err := s.deps.Page.Move(r.Context(), u, uuidOf(pageId), in)
	if err != nil {
		writePageError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, toAPIPage(p))
}

// GetSpaceTree GET /spaces/{spaceId}/tree: direct children ordered by position.
func (s *Server) GetSpaceTree(w http.ResponseWriter, r *http.Request, spaceId openapi_types.UUID, params openapi.GetSpaceTreeParams) {
	if !s.guardSetup(w, r) {
		return
	}
	u, ok := s.user(w, r)
	if !ok {
		return
	}
	var parentID *uuid.UUID
	if params.ParentId != nil {
		p := uuidOf(*params.ParentId)
		parentID = &p
	}
	pages, err := s.deps.Page.ListChildren(r.Context(), u, uuidOf(spaceId), parentID)
	if err != nil {
		writePageError(w, err)
		return
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, toAPIPageSummary(p))
	}
	httpx.WriteJSON(w, http.StatusOK, openapi.PageSummaryList{Items: items})
}

// pageCreateFromRequest validates a create body; fields collects errors.
func pageCreateFromRequest(req openapi.PageCreateRequest) (page.CreateInput, map[string]string) {
	fields := map[string]string{}
	in := page.CreateInput{SpaceID: uuidOf(req.SpaceId)}
	if req.Title != nil {
		if utf8.RuneCountInString(*req.Title) > 500 {
			fields["title"] = "must be at most 500 characters"
		} else {
			in.Title = *req.Title
		}
	}
	if req.ParentId != nil {
		parent := uuidOf(*req.ParentId)
		in.ParentID = &parent
	}
	if req.AfterId != nil {
		after := uuidOf(*req.AfterId)
		in.AfterID = &after
	}
	if req.ContentMd != nil {
		in.ContentMD = *req.ContentMd
	}
	if req.FrontmatterRaw != nil {
		in.FrontmatterRaw = *req.FrontmatterRaw
	}
	return in, fields
}

// pageUpdateFromRequest validates a PUT body.
func pageUpdateFromRequest(req openapi.PageUpdateRequest) (page.UpdateInput, map[string]string) {
	fields := map[string]string{}
	in := page.UpdateInput{}
	if req.Title != nil {
		if utf8.RuneCountInString(*req.Title) > 500 {
			fields["title"] = "must be at most 500 characters"
		} else {
			in.Title = *req.Title
		}
	}
	if req.Icon != nil {
		if utf8.RuneCountInString(*req.Icon) > 32 {
			fields["icon"] = "must be at most 32 characters"
		} else {
			in.Icon = *req.Icon
		}
	}
	if req.FrontmatterRaw != nil {
		in.FrontmatterRaw = *req.FrontmatterRaw
	}
	if req.ContentMd != nil {
		in.ContentMD = *req.ContentMd
	}
	return in, fields
}

// parseIfMatch reads the If-Match ETag: "7" or 7. bad reports whether a
// 400 was already written.
func parseIfMatch(w http.ResponseWriter, header string) (int, bool) {
	v := strings.Trim(strings.TrimSpace(header), `"`)
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		httpx.WriteValidationFailed(w, map[string]string{"If-Match": "must be the ETag version, e.g. \"7\""})
		return 0, true
	}
	return n, false
}

// writeETag sets the ETag header per specs/api.md §1.4: a quoted version.
func writeETag(w http.ResponseWriter, version int) {
	w.Header().Set("ETag", `"`+strconv.Itoa(version)+`"`)
}

// writePageError maps page service errors to the envelope (specs/api.md
// §1.4, §1.6, §2.4).
func writePageError(w http.ResponseWriter, err error) {
	var conflict *page.VersionConflictError
	switch {
	case errors.As(err, &conflict):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeVersionConflict,
			"The page was changed by someone else.",
			map[string]any{"currentVersion": conflict.Current})
	case errors.Is(err, page.ErrNotFound):
		httpx.WriteNotFound(w)
	case errors.Is(err, page.ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden,
			"You are not allowed to change this page.", nil)
	case errors.Is(err, page.ErrVersionMissing):
		httpx.WriteError(w, http.StatusPreconditionRequired, httpx.CodePreconditionRequired,
			"If-Match is required.", nil)
	case errors.Is(err, page.ErrFrontmatterInvalid):
		httpx.WriteValidationFailed(w, map[string]string{"frontmatterRaw": "not valid YAML"})
	case errors.Is(err, page.ErrInvalidMove):
		httpx.WriteValidationFailed(w, map[string]string{"body": "cannot move a page into its own subtree"})
	case errors.Is(err, page.ErrTooManyChildren):
		httpx.WriteValidationFailed(w, map[string]string{"body": "a folder can hold at most 1000 pages"})
	default:
		httpx.WriteInternal(w)
	}
}

func toAPIPage(p page.Page) openapi.Page {
	api := openapi.Page{
		ContentMd:    p.ContentMD,
		CreatedBy:    uuidPtrAPI(p.CreatedBy),
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: false, // collections arrive in M2
		ParentId:     uuidPtrAPI(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
		CreatedAt:    p.CreatedAt.UTC(),
		Version:      p.Version,
		UpdatedBy:    uuidPtrAPI(p.UpdatedBy),
	}
	if p.FrontmatterRaw != "" {
		fm := p.FrontmatterRaw
		api.FrontmatterRaw = &fm
	}
	if p.Properties != nil {
		props := p.Properties
		api.Properties = &props
	}
	if len(p.Breadcrumbs) > 0 {
		crumbs := make([]openapi.Breadcrumb, 0, len(p.Breadcrumbs))
		for _, c := range p.Breadcrumbs {
			crumbs = append(crumbs, openapi.Breadcrumb{
				Id:    openapi_types.UUID(c.ID),
				Title: c.Title,
				Icon:  c.Icon,
			})
		}
		api.Breadcrumbs = &crumbs
	}
	return api
}

func toAPIPageSummary(p page.Page) openapi.PageSummary {
	return openapi.PageSummary{
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: false, // collections arrive in M2
		ParentId:     uuidPtrAPI(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
	}
}

func uuidPtrAPI(u *uuid.UUID) *openapi_types.UUID {
	if u == nil {
		return nil
	}
	id := openapi_types.UUID(*u)
	return &id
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

func toAPIUser(u auth.User) openapi.User {
	return openapi.User{
		Id:          openapi_types.UUID(u.ID),
		Email:       openapi_types.Email(u.Email),
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Role:        openapi.UserRole(u.Role),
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
