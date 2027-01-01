package page

// Page handlers (specs/api.md §2.4). They implement the generated
// strict-server interface (specs/api.md §1.1, M2-T00); service errors are
// mapped to *httpx.StatusError here and only here (standards §5).

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/frontmatter"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
	"github.com/flungster/thicket/apps/api/internal/validation"
)

// Handlers implements the OpenAPI strict-server methods for /pages, the
// space tree (which lists pages) and GET /me/recent.
type Handlers struct {
	Service *Service
}

// NewHandlers builds the page handlers.
func NewHandlers(service *Service) *Handlers {
	return &Handlers{Service: service}
}

// PostPages POST /pages: creates a page among its siblings.
func (h *Handlers) PostPages(ctx context.Context, request openapi.PostPagesRequestObject) (openapi.PostPagesResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.Service.Create(ctx, u, createFromRequest(*request.Body))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostPages201JSONResponse(toAPIPage(p)), nil
}

// GetPage GET /pages/{pageId}: the page with breadcrumbs and ETag.
func (h *Handlers) GetPage(ctx context.Context, request openapi.GetPageRequestObject) (openapi.GetPageResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	pageID := uuidOf(request.PageId)
	p, err := h.Service.Get(ctx, u, pageID)
	if err != nil {
		return nil, mapError(err)
	}
	// Best-effort view tracking for GET /me/recent (specs/api.md §2.4);
	// a failed upsert must not break reading the page.
	_ = h.Service.RecordView(ctx, u, pageID)
	return openapi.GetPage200JSONResponse{
		Body:    toAPIPage(p),
		Headers: openapi.GetPage200ResponseHeaders{ETag: httpx.ETag(p.Version)},
	}, nil
}

// GetMeRecent GET /me/recent: recently viewed pages, newest view first.
func (h *Handlers) GetMeRecent(ctx context.Context, request openapi.GetMeRecentRequestObject) (openapi.GetMeRecentResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 20
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	pages, err := h.Service.Recent(ctx, u, limit)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, ToAPISummary(p))
	}
	return openapi.GetMeRecent200JSONResponse(openapi.PageSummaryList{Items: items}), nil
}

// PutPage PUT /pages/{pageId}: versioned write under If-Match.
func (h *Handlers) PutPage(ctx context.Context, request openapi.PutPageRequestObject) (openapi.PutPageResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if request.Params.IfMatch != nil && *request.Params.IfMatch != "" {
		ifVersion, err = httpx.ParseIfMatch(*request.Params.IfMatch)
		if err != nil {
			return nil, err
		}
	}
	req := *request.Body
	if req.Title == nil && req.Icon == nil && req.FrontmatterRaw == nil && req.ContentMd == nil {
		return nil, httpx.ValidationError(map[string]string{"body": "at least one field is required"})
	}
	// Omitted text fields keep their value. Reading first is safe: a write
	// in between moves the version on and Update answers 409.
	id := uuidOf(request.PageId)
	current, err := h.Service.Get(ctx, u, id)
	if err != nil {
		return nil, mapError(err)
	}
	p, err := h.Service.Update(ctx, u, id, ifVersion, updateFromRequest(req, current))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PutPage200JSONResponse{
		Body:    toAPIPage(p),
		Headers: openapi.PutPage200ResponseHeaders{ETag: httpx.ETag(p.Version)},
	}, nil
}

// GetPageRaw GET /pages/{pageId}/raw: the full page file as Markdown
// (specs/markdown.md §2) with the page version as ETag.
func (h *Handlers) GetPageRaw(ctx context.Context, request openapi.GetPageRawRequestObject) (openapi.GetPageRawResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.Service.Get(ctx, u, uuidOf(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	file := frontmatter.Join(p.FrontmatterRaw, p.ContentMD)
	return openapi.GetPageRaw200TextmarkdownResponse{
		Body:          strings.NewReader(file),
		Headers:       openapi.GetPageRaw200ResponseHeaders{ETag: httpx.ETag(p.Version)},
		ContentLength: int64(len(file)),
	}, nil
}

// PutPageRaw PUT /pages/{pageId}/raw: replaces front-matter and body from the
// full file (specs/markdown.md §2). The title and icon are not part of the
// file and are preserved. Requires If-Match like PUT /pages/{pageId}.
func (h *Handlers) PutPageRaw(ctx context.Context, request openapi.PutPageRawRequestObject) (openapi.PutPageRawResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if request.Params.IfMatch != nil && *request.Params.IfMatch != "" {
		ifVersion, err = httpx.ParseIfMatch(*request.Params.IfMatch)
		if err != nil {
			return nil, err
		}
	}
	id := uuidOf(request.PageId)
	current, err := h.Service.Get(ctx, u, id)
	if err != nil {
		return nil, mapError(err)
	}
	raw, err := readAll(request.Body)
	if err != nil {
		return nil, err
	}
	fm, body := frontmatter.Split(raw)
	p, err := h.Service.Update(ctx, u, id, ifVersion, UpdateInput{
		Title:          current.Title,
		Icon:           derefString(current.Icon),
		FrontmatterRaw: fm,
		ContentMD:      body,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PutPageRaw200JSONResponse{
		Body:    toAPIPage(p),
		Headers: openapi.PutPageRaw200ResponseHeaders{ETag: httpx.ETag(p.Version)},
	}, nil
}

// PatchPageProperties PATCH /pages/{pageId}/properties: patches the
// front-matter keys in place (specs/markdown.md §2.2); requires If-Match
// like PUT /pages/{pageId}.
func (h *Handlers) PatchPageProperties(ctx context.Context, request openapi.PatchPagePropertiesRequestObject) (openapi.PatchPagePropertiesResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if request.Params.IfMatch != nil && *request.Params.IfMatch != "" {
		ifVersion, err = httpx.ParseIfMatch(*request.Params.IfMatch)
		if err != nil {
			return nil, err
		}
	}
	var set map[string]any
	var unset []string
	if request.Body != nil {
		if request.Body.Set != nil {
			set = *request.Body.Set
		}
		if request.Body.Unset != nil {
			unset = *request.Body.Unset
		}
	}
	p, err := h.Service.UpdateProperties(ctx, u, uuidOf(request.PageId), ifVersion, set, unset)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PatchPageProperties200JSONResponse{
		Body:    toAPIPage(p),
		Headers: openapi.PatchPageProperties200ResponseHeaders{ETag: httpx.ETag(p.Version)},
	}, nil
}

// ListPageRevisions GET /pages/{pageId}/revisions: the page's revision
// summaries, newest first (specs/api.md §2.7).
func (h *Handlers) ListPageRevisions(ctx context.Context, request openapi.ListPageRevisionsRequestObject) (openapi.ListPageRevisionsResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0 // 0 = default; the service clamps to the max
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	items, next, err := h.Service.ListRevisions(ctx, u, uuidOf(request.PageId), limit, cursor)
	if err != nil {
		return nil, mapError(err)
	}
	summaries := make([]openapi.RevisionSummary, 0, len(items))
	for _, item := range items {
		summaries = append(summaries, toAPIRevisionSummary(item))
	}
	response := openapi.ListPageRevisions200JSONResponse{
		Items: summaries,
	}
	if next != "" {
		response.NextCursor = &next
	}
	return response, nil
}

// GetPageRevision GET /pages/{pageId}/revisions/{revisionId}: one full revision.
func (h *Handlers) GetPageRevision(ctx context.Context, request openapi.GetPageRevisionRequestObject) (openapi.GetPageRevisionResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	rev, err := h.Service.GetRevision(ctx, u, uuidOf(request.PageId), uuidOf(request.RevisionId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.GetPageRevision200JSONResponse(toAPIRevision(rev)), nil
}

// RestorePageRevision POST .../revisions/{revisionId}/restore: saves the
// revision over the page as a normal save (new version and revision).
func (h *Handlers) RestorePageRevision(ctx context.Context, request openapi.RestorePageRevisionRequestObject) (openapi.RestorePageRevisionResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	ifVersion := 0 // 0 = missing header; the service maps that to 428
	if request.Params.IfMatch != nil && *request.Params.IfMatch != "" {
		ifVersion, err = httpx.ParseIfMatch(*request.Params.IfMatch)
		if err != nil {
			return nil, err
		}
	}
	p, err := h.Service.RestoreRevision(ctx, u, uuidOf(request.PageId), uuidOf(request.RevisionId), ifVersion)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.RestorePageRevision200JSONResponse{
		Body:    toAPIPage(p),
		Headers: openapi.RestorePageRevision200ResponseHeaders{ETag: httpx.ETag(p.Version)},
	}, nil
}

func toAPIRevisionSummary(rev RevisionSummary) openapi.RevisionSummary {
	summary := openapi.RevisionSummary{
		Id:          openapi_types.UUID(rev.ID),
		PageVersion: rev.PageVersion,
		Title:       rev.Title,
		CreatedAt:   rev.CreatedAt,
	}
	if rev.Author != nil {
		summary.Author = &openapi.RevisionAuthor{
			Id:          openapi_types.UUID(rev.Author.ID),
			DisplayName: rev.Author.DisplayName,
		}
	}
	return summary
}

func toAPIRevision(rev Revision) openapi.Revision {
	summary := toAPIRevisionSummary(rev.RevisionSummary)
	return openapi.Revision{
		Author:         summary.Author,
		ContentMd:      rev.ContentMD,
		CreatedAt:      summary.CreatedAt,
		FrontmatterRaw: rev.FrontmatterRaw,
		Id:             summary.Id,
		PageVersion:    summary.PageVersion,
		Title:          summary.Title,
	}
}

// ListTrash GET /trash: deleted top-level pages, newest deletion first
// (specs/api.md §2.7).
func (h *Handlers) ListTrash(ctx context.Context, request openapi.ListTrashRequestObject) (openapi.ListTrashResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0 // 0 = default; the service clamps to the max
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	var spaceID *uuid.UUID
	if request.Params.SpaceId != nil {
		id := uuidOf(*request.Params.SpaceId)
		spaceID = &id
	}
	items, next, err := h.Service.ListTrash(ctx, u, spaceID, limit, cursor)
	if err != nil {
		return nil, mapError(err)
	}
	trashItems := make([]openapi.TrashPage, 0, len(items))
	for _, item := range items {
		trashItems = append(trashItems, openapi.TrashPage{
			Id:        openapi_types.UUID(item.ID),
			Title:     item.Title,
			Icon:      item.Icon,
			SpaceId:   openapi_types.UUID(item.SpaceID),
			SpaceName: item.SpaceName,
			DeletedAt: item.DeletedAt,
		})
	}
	response := openapi.ListTrash200JSONResponse{Items: trashItems}
	if next != "" {
		response.NextCursor = &next
	}
	return response, nil
}

// RestoreTrashPage POST /trash/{pageId}/restore: revives the page and its
// subtree, re-rooting to the space when the old parent is gone.
func (h *Handlers) RestoreTrashPage(ctx context.Context, request openapi.RestoreTrashPageRequestObject) (openapi.RestoreTrashPageResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.Service.RestoreFromTrash(ctx, u, uuidOf(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.RestoreTrashPage200JSONResponse(toAPIPage(p)), nil
}

// PurgeTrashPage DELETE /trash/{pageId}: enqueues an immediate PURGE for the
// page's subtree; the row is the whole response (specs/api.md §2.7).
func (h *Handlers) PurgeTrashPage(ctx context.Context, request openapi.PurgeTrashPageRequestObject) (openapi.PurgeTrashPageResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.PurgeNow(ctx, u, uuidOf(request.PageId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.PurgeTrashPage204Response{}, nil
}

// readAll drains a request body into a string.
func readAll(body io.Reader) (string, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// derefString maps a nullable string to a plain string (NULL is ""), for the
// OpenAPI pointer fields going into UpdateInput.
func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DeletePage DELETE /pages/{pageId}: soft-deletes the page and its subtree.
func (h *Handlers) DeletePage(ctx context.Context, request openapi.DeletePageRequestObject) (openapi.DeletePageResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.Delete(ctx, u, uuidOf(request.PageId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeletePage204Response{}, nil
}

// PostPageMove POST /pages/{pageId}/move: reparents/repositions a page.
// The generated body types parentId as a non-pointer json.RawMessage so
// JSON null (move to the space root) stays distinct from an omitted field
// (keep the current parent); specs/api.md §2.4.
func (h *Handlers) PostPageMove(ctx context.Context, request openapi.PostPageMoveRequestObject) (openapi.PostPageMoveResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	req := request.Body
	in := MoveInput{}
	if len(req.ParentId) > 0 {
		in.Reparent = true
		if string(req.ParentId) != "null" {
			var id openapi_types.UUID
			if err := json.Unmarshal(req.ParentId, &id); err != nil {
				return nil, httpx.ValidationError(map[string]string{"parentId": "must be a uuid or null"})
			}
			parent := uuidOf(id)
			in.ParentID = &parent
		}
	}
	if req.BeforeId != nil {
		before := uuidOf(*req.BeforeId)
		in.BeforeID = &before
	}
	if req.AfterId != nil {
		after := uuidOf(*req.AfterId)
		in.AfterID = &after
	}
	if req.SpaceId != nil {
		spaceID := uuidOf(*req.SpaceId)
		in.SpaceID = &spaceID
	}
	p, err := h.Service.Move(ctx, u, uuidOf(request.PageId), in)
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostPageMove200JSONResponse(toAPIPage(p)), nil
}

// PostPageDuplicate POST /pages/{pageId}/duplicate: copy the page and its
// subtree within its space (specs/api.md §2.4).
func (h *Handlers) PostPageDuplicate(ctx context.Context, request openapi.PostPageDuplicateRequestObject) (openapi.PostPageDuplicateResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := h.Service.Duplicate(ctx, u, uuidOf(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	return openapi.PostPageDuplicate201JSONResponse(toAPIPage(p)), nil
}

// GetSpaceTree GET /spaces/{spaceId}/tree: direct children ordered by position.
func (h *Handlers) GetSpaceTree(ctx context.Context, request openapi.GetSpaceTreeRequestObject) (openapi.GetSpaceTreeResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	var parentID *uuid.UUID
	if request.Params.ParentId != nil {
		p := uuidOf(*request.Params.ParentId)
		parentID = &p
	}
	pages, err := h.Service.ListChildren(ctx, u, uuidOf(request.SpaceId), parentID)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, ToAPISummary(p))
	}
	return openapi.GetSpaceTree200JSONResponse(openapi.PageSummaryList{Items: items}), nil
}

// GetSpaceRecent GET /spaces/{spaceId}/recent: the space's live pages by
// updatedAt desc with a plain-text excerpt each (specs/api.md §2.3, v1.2).
// The excerpt is page content and is never logged.
func (h *Handlers) GetSpaceRecent(ctx context.Context, request openapi.GetSpaceRecentRequestObject) (openapi.GetSpaceRecentResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	items, err := h.Service.SpaceRecent(ctx, u, uuidOf(request.SpaceId), limit)
	if err != nil {
		return nil, mapError(err)
	}
	apiItems := make([]openapi.SpaceRecentItem, 0, len(items))
	for _, item := range items {
		apiItems = append(apiItems, openapi.SpaceRecentItem{
			Page:    ToAPISummary(item.Page),
			Excerpt: item.Excerpt,
		})
	}
	return openapi.GetSpaceRecent200JSONResponse(openapi.SpaceRecentList{Items: apiItems}), nil
}

// GetPageBacklinks GET /pages/{pageId}/backlinks: live sources the caller
// can see, newest first, with a content snippet (API§2.6).
func (h *Handlers) GetPageBacklinks(ctx context.Context, request openapi.GetPageBacklinksRequestObject) (openapi.GetPageBacklinksResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	backlinks, err := h.Service.Backlinks(ctx, u, uuidOf(request.PageId))
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.Backlink, 0, len(backlinks))
	for _, b := range backlinks {
		items = append(items, openapi.Backlink{
			Page:    ToAPISummary(b.Page),
			Snippet: b.Snippet,
		})
	}
	return openapi.GetPageBacklinks200JSONResponse(openapi.BacklinkList{Items: items}), nil
}

// PostPagePresence POST /pages/{pageId}/presence: heartbeat recording the
// caller as active; answers with the other active editors (M3-T08a).
func (h *Handlers) PostPagePresence(ctx context.Context, request openapi.PostPagePresenceRequestObject) (openapi.PostPagePresenceResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	editing := false
	if request.Body != nil {
		editing = request.Body.Editing
	}
	editors, err := h.Service.Heartbeat(ctx, u, uuidOf(request.PageId), editing)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.PresenceEditor, 0, len(editors))
	for _, e := range editors {
		items = append(items, openapi.PresenceEditor{
			Id:          openapi_types.UUID(e.ID),
			DisplayName: e.DisplayName,
			Editing:     e.Editing,
		})
	}
	return openapi.PostPagePresence200JSONResponse(openapi.PresenceBeatResponse{Editors: items}), nil
}

// ListTags GET /tags: tag names with their visible page counts.
func (h *Handlers) ListTags(ctx context.Context, _ openapi.ListTagsRequestObject) (openapi.ListTagsResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	tags, err := h.Service.Tags(ctx, u)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.Tag, 0, len(tags))
	for _, t := range tags {
		items = append(items, openapi.Tag{Name: t.Name, PageCount: t.PageCount})
	}
	return openapi.ListTags200JSONResponse(openapi.TagList{Items: items}), nil
}

// ListTagPages GET /tags/{name}/pages: cursor-paged pages carrying the tag.
func (h *Handlers) ListTagPages(ctx context.Context, request openapi.ListTagPagesRequestObject) (openapi.ListTagPagesResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0
	if request.Params.Limit != nil {
		limit = *request.Params.Limit
	}
	cursor := ""
	if request.Params.Cursor != nil {
		cursor = *request.Params.Cursor
	}
	pages, next, err := h.Service.TagPages(ctx, u, request.Name, limit, cursor)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, ToAPISummary(p))
	}
	resp := openapi.PageCursorList{Items: items}
	if next != "" {
		resp.NextCursor = &next
	}
	return openapi.ListTagPages200JSONResponse(resp), nil
}

// GetMeFavorites GET /me/favorites: the caller's favorites by position.
func (h *Handlers) GetMeFavorites(ctx context.Context, _ openapi.GetMeFavoritesRequestObject) (openapi.GetMeFavoritesResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	pages, err := h.Service.Favorites(ctx, u)
	if err != nil {
		return nil, mapError(err)
	}
	items := make([]openapi.PageSummary, 0, len(pages))
	for _, p := range pages {
		items = append(items, ToAPISummary(p))
	}
	return openapi.GetMeFavorites200JSONResponse(openapi.PageSummaryList{Items: items}), nil
}

// PutMeFavorite PUT /me/favorites/{pageId}: favorite a page (append).
func (h *Handlers) PutMeFavorite(ctx context.Context, request openapi.PutMeFavoriteRequestObject) (openapi.PutMeFavoriteResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.AddFavorite(ctx, u, uuidOf(request.PageId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.PutMeFavorite204Response{}, nil
}

// DeleteMeFavorite DELETE /me/favorites/{pageId}: unfavorite a page.
func (h *Handlers) DeleteMeFavorite(ctx context.Context, request openapi.DeleteMeFavoriteRequestObject) (openapi.DeleteMeFavoriteResponseObject, error) {
	u, err := auth.Caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Service.RemoveFavorite(ctx, u, uuidOf(request.PageId)); err != nil {
		return nil, mapError(err)
	}
	return openapi.DeleteMeFavorite204Response{}, nil
}

// createFromRequest maps a create body to the service input; the service
// validates it.
func createFromRequest(req openapi.PageCreateRequest) CreateInput {
	in := CreateInput{SpaceID: uuidOf(req.SpaceId)}
	if req.Title != nil {
		in.Title = *req.Title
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
	return in
}

// updateFromRequest maps a PUT body to the service input; the service
// validates it.
func updateFromRequest(req openapi.PageUpdateRequest, current Page) UpdateInput {
	in := UpdateInput{Title: current.Title, FrontmatterRaw: current.FrontmatterRaw, ContentMD: current.ContentMD}
	if req.Title != nil {
		in.Title = *req.Title
	}
	// null clears the icon, and the generated type cannot tell it from an
	// omitted one.
	if req.Icon != nil {
		in.Icon = *req.Icon
	}
	if req.FrontmatterRaw != nil {
		in.FrontmatterRaw = *req.FrontmatterRaw
	}
	if req.ContentMd != nil {
		in.ContentMD = *req.ContentMd
	}
	return in
}

// mapError maps page service errors to the envelope (specs/api.md
// §1.4, §1.6, §2.4).
func mapError(err error) error {
	var conflict *VersionConflictError
	var invalid validation.Errors
	switch {
	case errors.As(err, &invalid):
		return httpx.ValidationError(invalid)
	case errors.As(err, &conflict):
		return httpx.VersionConflict("The page was changed by someone else.", conflict.Current)
	case errors.Is(err, ErrPageTrashed):
		return httpx.Conflict("Restore the page from the trash first.")
	case errors.Is(err, ErrNotFound):
		return httpx.ErrNotFound
	case errors.Is(err, ErrForbidden):
		return httpx.Forbidden("You are not allowed to change this page.")
	case errors.Is(err, ErrVersionMissing):
		return httpx.ErrPreconditionRequired
	case errors.Is(err, ErrFrontmatterInvalid):
		return httpx.ValidationError(map[string]string{"frontmatterRaw": "not valid YAML"})
	case errors.Is(err, ErrInvalidMove):
		return httpx.ValidationError(map[string]string{"body": "cannot move a page into its own subtree"})
	case errors.Is(err, ErrInvalidCursor):
		return httpx.ValidationError(map[string]string{"cursor": "not a valid cursor"})
	case errors.Is(err, ErrTooManyChildren):
		return httpx.ValidationError(map[string]string{"body": "a folder can hold at most 1000 pages"})
	default:
		return err
	}
}

func toAPIPage(p Page) openapi.Page {
	api := openapi.Page{
		ContentMd:    p.ContentMD,
		CreatedBy:    apiID(p.CreatedBy),
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: p.IsCollection,
		ParentId:     apiID(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
		CreatedAt:    p.CreatedAt.UTC(),
		Version:      p.Version,
		UpdatedBy:    apiID(p.UpdatedBy),
	}
	if p.FrontmatterRaw != "" {
		fm := p.FrontmatterRaw
		api.FrontmatterRaw = &fm
	}
	if p.Properties != nil {
		props := p.Properties
		api.Properties = &props
	}
	api.Links = make([]openapi.PageLink, 0, len(p.Links))
	for _, l := range p.Links {
		ol := openapi.PageLink{Title: l.Title}
		if l.PageID != nil {
			id := openapi_types.UUID(*l.PageID)
			ol.PageId = &id
		}
		api.Links = append(api.Links, ol)
	}
	if len(p.Breadcrumbs) > 0 {
		crumbs := make([]openapi.Breadcrumb, 0, len(p.Breadcrumbs))
		for _, c := range p.Breadcrumbs {
			crumbs = append(crumbs, openapi.Breadcrumb{
				Id:           openapi_types.UUID(c.ID),
				Title:        c.Title,
				Icon:         c.Icon,
				IsCollection: c.IsCollection,
			})
		}
		api.Breadcrumbs = &crumbs
	}
	return api
}

// ToAPISummary is the single domain-to-API page-summary mapper; search
// search reuses it for its hit rendering.
func ToAPISummary(p Page) openapi.PageSummary {
	return openapi.PageSummary{
		ChildCount:   p.ChildCount,
		HasChildren:  p.HasChildren,
		Icon:         p.Icon,
		Id:           openapi_types.UUID(p.ID),
		IsCollection: p.IsCollection,
		ParentId:     apiID(p.ParentID),
		Position:     &p.Position,
		SpaceId:      openapi_types.UUID(p.SpaceID),
		Title:        p.Title,
		UpdatedAt:    p.UpdatedAt.UTC(),
	}
}

// apiID converts an optional domain UUID to its API form.
func apiID(u *uuid.UUID) *openapi_types.UUID {
	if u == nil {
		return nil
	}
	id := openapi_types.UUID(*u)
	return &id
}

func uuidOf(id openapi_types.UUID) uuid.UUID { return uuid.UUID(id) }
