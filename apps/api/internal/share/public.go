package share

// The public share routes (specs/api.md §2.8): server-rendered HTML under
// /share/*, outside /api/v1. Everything here is unauthenticated by design;
// the only gate is the share token, its expiry and the optional password.
// Unknown, expired and unpublished tokens, pages outside the published
// subtree and files it does not use all answer the same 404 page.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/render"
	"github.com/flungster/thicket/apps/api/internal/setting"
)

// unlockCookieLifetime is the share-password cookie's life (API§2.8: 12 h).
const unlockCookieLifetime = 12 * time.Hour

// Public serves the /share/* routes.
type Public struct {
	pool     *pgxpool.Pool
	files    *file.Service
	settings *setting.Service
	limiter  *UnlockLimiter
	// now issues and checks cookie expiries; injectable for tests.
	now func() time.Time

	tplPage   *template.Template
	tplUnlock *template.Template
	tplMsg    *template.Template
}

// NewPublic builds the public share handler.
func NewPublic(pool *pgxpool.Pool, files *file.Service, settings *setting.Service) *Public {
	return &Public{
		pool:      pool,
		files:     files,
		settings:  settings,
		limiter:   NewUnlockLimiter(),
		now:       time.Now,
		tplPage:   template.Must(template.New("page").Funcs(tplFuncs).Parse(pageTemplate)),
		tplUnlock: template.Must(template.New("unlock").Funcs(tplFuncs).Parse(unlockTemplate)),
		tplMsg:    template.Must(template.New("msg").Funcs(tplFuncs).Parse(messageTemplate)),
	}
}

// Handler returns the chi router for the /share mount.
func (p *Public) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(shareCacheControl)
	r.NotFound(p.serveMessage404)
	r.Get("/{token}", p.servePage)
	r.Get("/{token}/p/{pageId}", p.servePage)
	r.Post("/{token}/unlock", p.serveUnlock)
	r.Get("/{token}/files/{fileId}/{filename}", p.serveFile)
	return r
}

// tplFuncs injects the stylesheets unescaped: template.CSS marks them as
// already-safe CSS text.
var tplFuncs = template.FuncMap{
	"shareCSS":  func() template.CSS { return template.CSS(shareCSS) },
	"chromaCSS": func() template.CSS { return template.CSS(render.ChromaCSS()) },
}

// shareCacheControl: every share response is private and briefly cacheable
// (API§2.8).
func shareCacheControl(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, max-age=60")
		next.ServeHTTP(w, r)
	})
}

// pageView feeds the page template.
type pageView struct {
	Title   string
	Content template.HTML
	Tree    []treeEntry
	// Rows is the plain row list of a published collection (COL§10): the
	// first 1,000 child pages as links, no columns or values. Empty for
	// ordinary pages.
	Rows []treeEntry
	Base string
}

// treeEntry is one page of the subpage tree; Depth counts nesting from the
// published page, so a grandchild sits one level below its parent.
type treeEntry struct {
	Depth int
	Href  string
	Title string
}

// buildTree lists the whole subtree below pageID, depth-first: a published
// page shows every live descendant, not only its own children (R5-F19).
// seen stops a parent cycle from recursing forever.
func buildTree(ctx context.Context, q *db.Queries, spaceID, pageID uuid.UUID, base string, depth int, seen map[uuid.UUID]bool) ([]treeEntry, error) {
	if len(seen) >= 1000 { // same bound as ListChildren's cap
		return nil, nil
	}

	rows, err := q.ListChildren(ctx, db.ListChildrenParams{
		SpaceID:  pgutil.UUID(spaceID),
		ParentID: pgutil.UUID(pageID),
	})

	if err != nil {
		return nil, fmt.Errorf("list children of %s: %w", pageID, err)
	}

	out := make([]treeEntry, 0, len(rows))

	for _, row := range rows {
		id := pgutil.FromUUID(row.ID)

		if seen[id] {
			continue // already listed higher up the tree
		}

		seen[id] = true

		kids, err := buildTree(ctx, q, spaceID, id, base, depth+1, seen)
		if err != nil {
			return nil, err
		}

		out = append(out, treeEntry{Depth: depth, Href: base + "/p/" + id.String(), Title: row.Title})
		out = append(out, kids...)
	}

	return out, nil
}

// unlockView feeds the unlock form.
type unlockView struct {
	Action string
	Error  string
}

type messageView struct {
	Title   string
	Message string
}

// liveShare loads the share named by {token} and applies the gate every
// /share route shares (API§2.8, R5-F24): an unknown or expired token serves
// the 404 page, database trouble is served and logged as a 500. It reports
// false once the response is written, so callers just return.
func (p *Public) liveShare(ctx context.Context, q *db.Queries, w http.ResponseWriter, r *http.Request) (db.Share, bool) {
	shareRow, err := q.GetLiveShareByToken(ctx, chi.URLParam(r, "token"))
	if errors.Is(err, pgx.ErrNoRows) {
		p.serveMessage404(w, r)
		return db.Share{}, false
	}
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get live share row: %w", err))
		return db.Share{}, false
	}
	if shareRow.ExpiresAt.Valid && !shareRow.ExpiresAt.Time.After(p.now()) {
		p.serveMessage404(w, r) // expired shares serve nothing (API§2.8)
		return db.Share{}, false
	}
	return shareRow, true
}

// servePage renders GET /share/{token} and GET /share/{token}/p/{pageId}.
func (p *Public) servePage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := db.New(p.pool)
	token := chi.URLParam(r, "token")

	shareRow, ok := p.liveShare(ctx, q, w, r)
	if !ok {
		return
	}

	root, err := q.GetPage(ctx, shareRow.PageID)
	if errors.Is(err, pgx.ErrNoRows) {
		// The published page is trashed: the link is dark until it is
		// restored (API§2.8).
		p.serveMessage404(w, r)
		return
	}
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get published page %s: %w", shareRow.PageID.String(), err))
		return
	}
	if _, err := q.GetSpace(ctx, root.SpaceID); err != nil {
		p.serveMessage404(w, r) // a deleted space serves nothing
		return
	}

	// The subtree is the whole visible world (API§2.8).
	ids, err := q.PageSubtreeIDs(ctx, root.ID)
	if err != nil {
		p.serveError(w, r, fmt.Errorf("list subtree of %s: %w", root.ID.String(), err))
		return
	}
	subtree := make(map[uuid.UUID]bool, len(ids))
	pgIDs := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		subtree[pgutil.FromUUID(id)] = true
		pgIDs = append(pgIDs, id)
	}

	pageID := root.ID
	if raw := chi.URLParam(r, "pageId"); raw != "" {
		u, err := uuid.Parse(raw)
		if err != nil || !subtree[u] {
			p.serveMessage404(w, r)
			return
		}
		pageID = pgutil.UUID(u)
	}
	page, err := q.GetPage(ctx, pageID)
	if errors.Is(err, pgx.ErrNoRows) || !subtree[pgutil.FromUUID(pageID)] {
		p.serveMessage404(w, r)
		return
	}
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get subtree page %s: %w", pageID.String(), err))
		return
	}

	if shareRow.PasswordHash.Valid {
		pepper, err := p.settings.GetString(ctx, setting.SecretSessionPepper)
		if err != nil {
			p.serveError(w, r, fmt.Errorf("get session pepper: %w", err))
			return
		}
		if !p.unlockCookieValid(r, shareRow, pepper) {
			p.renderUnlock(w, r, token, "", http.StatusOK)
			return
		}
	}

	base := "/share/" + token
	opts := render.Options{
		ShareBase: base,
		// One embed budget per request: each target renders once and the
		// page caps at 100 embeds / 5 MiB of embedded output (R5-F14;
		// markdown.md §3.2, per the Q-028 answer).
		Budget:  render.NewEmbedBudget(),
		Visible: func(_ context.Context, id uuid.UUID) bool { return subtree[id] },
		ResolveTitle: func(ctx context.Context, title string) (uuid.UUID, bool) {
			row, err := q.GetSubtreePageByTitle(ctx, db.GetSubtreePageByTitleParams{
				Lower:   title,
				PageIds: pgIDs,
			})
			if err != nil {
				return uuid.Nil, false
			}
			return pgutil.FromUUID(row), true
		},
	}
	// The embed callback renders the target with the same options; the
	// render package stops the recursion at one level (markdown.md §3.2).
	opts.EmbedBody = func(ctx context.Context, id uuid.UUID, _ int) (string, bool) {
		row, err := q.GetPage(ctx, pgutil.UUID(id))
		if err != nil {
			return "", false
		}
		out, err := render.HTML(ctx, row.ContentMd, opts)
		if err != nil {
			return "", false
		}
		return string(out), true
	}

	content, err := render.HTML(ctx, page.ContentMd, opts)
	if err != nil {
		p.serveError(w, r, fmt.Errorf("render page %s: %w", pgutil.FromUUID(page.ID).String(), err))
		return
	}

	view := pageView{Title: page.Title, Content: content, Base: base}

	// A published collection lists its rows plainly (COL§10): links to the
	// first 1,000 child pages, no columns or values.
	if page.IsCollection.Bool {
		childRows, err := q.ListChildren(ctx, db.ListChildrenParams{
			SpaceID:  page.SpaceID,
			ParentID: page.ID,
		})
		if err != nil {
			p.serveError(w, r, fmt.Errorf("list rows of collection %s: %w", page.ID.String(), err))
			return
		}
		for i, row := range childRows {
			if i >= 1000 {
				break
			}
			view.Rows = append(view.Rows, treeEntry{
				Href:  base + "/p/" + pgutil.FromUUID(row.ID).String(),
				Title: row.Title,
			})
		}
	}

	// The tree lists every live page below the one being viewed, so a
	// grandchild appears on its parent's page too (R5-F19). A collection
	// already lists its rows above; they are not repeated here (COL§10).
	if !page.IsCollection.Bool {
		tree, err := buildTree(ctx, q, pgutil.FromUUID(page.SpaceID),
			pgutil.FromUUID(page.ID), base, 0, map[uuid.UUID]bool{})

		if err != nil {
			p.serveError(w, r, fmt.Errorf("build subpage tree of %s: %w", pgutil.FromUUID(page.ID).String(), err))
			return
		}

		view.Tree = tree
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := p.tplPage.Execute(w, view); err != nil {
		p.logWriteFailure(r, "write share page response", err) // headers are out; the connection breaks
	}
}

// serveUnlock handles POST /share/{token}/unlock (API§2.8): the form
// password is checked against the share's hash; success sets the HMAC
// cookie and redirects to the share root.
func (p *Public) serveUnlock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := db.New(p.pool)
	token := chi.URLParam(r, "token")

	shareRow, ok := p.liveShare(ctx, q, w, r)
	if !ok {
		return
	}
	if !shareRow.PasswordHash.Valid {
		// The password was removed while the form was open.
		http.Redirect(w, r, "/share/"+token, http.StatusSeeOther)
		return
	}
	if !p.limiter.Allow(httpx.ClientIP(r), shareRow.ID.String()) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_ = p.tplMsg.Execute(w, messageView{
			Title:   "Too many attempts",
			Message: "Too many unlock attempts. Try again in a minute.",
		})
		return
	}

	if err := r.ParseForm(); err != nil {
		p.renderUnlock(w, r, token, "That was not a form submission.", http.StatusBadRequest)
		return
	}
	password := r.PostFormValue("password")
	if !auth.VerifyPassword(shareRow.PasswordHash.String, password) {
		p.renderUnlock(w, r, token, "Incorrect password.", http.StatusUnauthorized)
		return
	}

	pepper, err := p.settings.GetString(ctx, setting.SecretSessionPepper)
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get session pepper: %w", err))
		return
	}
	p.issueUnlockCookie(w, r, shareRow, pepper)
	http.Redirect(w, r, "/share/"+token, http.StatusSeeOther)
}

// serveFile serves GET /share/{token}/files/{fileId}/{filename}. A file is
// served only when a live page of the published subtree uses it and its
// owning page is live and in the share's space (API§2.8: "a file that a
// published page uses and whose owning page is in the same space"); the
// filename in the path is cosmetic, the stored one wins.
func (p *Public) serveFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := db.New(p.pool)

	shareRow, ok := p.liveShare(ctx, q, w, r)
	if !ok {
		return
	}
	if shareRow.PasswordHash.Valid {
		pepper, err := p.settings.GetString(ctx, setting.SecretSessionPepper)
		if err != nil {
			p.serveError(w, r, fmt.Errorf("get session pepper: %w", err))
			return
		}
		if !p.unlockCookieValid(r, shareRow, pepper) {
			p.serveMessage404(w, r)
			return
		}
	}

	fileID, err := uuid.Parse(chi.URLParam(r, "fileId"))
	if err != nil {
		p.serveMessage404(w, r)
		return
	}
	attachment, err := p.files.Get(ctx, fileID)
	if err != nil {
		p.serveMessage404(w, r)
		return
	}
	// A file with no owning page cannot be placed in a space (API§2.8).
	if attachment.PageID == nil {
		p.serveMessage404(w, r)
		return
	}

	// The published root and the owning page must both be live, and the
	// owner must sit in the share's space.
	root, err := q.GetPage(ctx, shareRow.PageID)
	if errors.Is(err, pgx.ErrNoRows) {
		p.serveMessage404(w, r) // a trashed root darkens the whole share
		return
	}
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get published page %s: %w", shareRow.PageID.String(), err))
		return
	}
	owner, err := q.GetPage(ctx, pgutil.UUID(*attachment.PageID))
	if errors.Is(err, pgx.ErrNoRows) {
		p.serveMessage404(w, r)
		return
	}
	if err != nil {
		p.serveError(w, r, fmt.Errorf("get owning page %s: %w", attachment.PageID.String(), err))
		return
	}
	if pgutil.FromUUID(owner.SpaceID) != pgutil.FromUUID(root.SpaceID) {
		p.serveMessage404(w, r)
		return
	}

	// And a live page of the published subtree must use the file: ownership
	// alone serves nothing (API§2.8, R5-F09).
	ids, err := q.PageSubtreeIDs(ctx, shareRow.PageID)
	if err != nil {
		p.serveError(w, r, fmt.Errorf("list subtree of %s: %w", shareRow.PageID.String(), err))
		return
	}
	used, err := q.SubtreeUsesFile(ctx, db.SubtreeUsesFileParams{
		PageIds: ids,
		FileID:  pgutil.UUID(fileID),
	})
	if err != nil {
		p.serveError(w, r, fmt.Errorf("check subtree use of %s: %w", fileID, err))
		return
	}
	if !used {
		p.serveMessage404(w, r)
		return
	}

	blob, err := p.files.OpenBlob(ctx, attachment)
	if err != nil {
		p.serveMessage404(w, r)
		return
	}
	defer func() { _ = blob.Close() }()

	// The download headers of specs/api.md §2.5: images render inline,
	// everything else downloads.
	w.Header().Set("Content-Type", attachment.MimeType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(attachment.MimeType, "image/") {
		w.Header().Set("Content-Disposition", "inline")
	} else {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Length", strconv.FormatInt(attachment.SizeBytes, 10))
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, blob); err != nil {
		p.logWriteFailure(r, "copy share file response", err) // headers are out; the connection breaks
	}
}

// serveMessage404 is the one 404 page every dark end falls onto.
func (p *Public) serveMessage404(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
	_ = p.tplMsg.Execute(w, messageView{
		Title:   "Not found",
		Message: "This page is not available.",
	})
}

// failureAttrs are the fields every share error log carries. The path is chi's
// route pattern, never r.URL.Path: the token sits in that URL and must not be
// logged (R5-F20). Callers wrap err with operation context only; page content
// never belongs in a message either.
func failureAttrs(r *http.Request, err error) []any {
	return []any{
		"request_id", httpx.RequestIDFrom(r.Context()),
		"method", r.Method,
		"path", chi.RouteContext(r.Context()).RoutePattern(),
		"error", err,
	}
}

// serveError is the 500 for database trouble; it logs with the request id and
// answers without naming anything (R5-F20).
func (p *Public) serveError(w http.ResponseWriter, r *http.Request, err error) {
	slog.ErrorContext(r.Context(), "share request failed", failureAttrs(r, err)...)
	w.WriteHeader(http.StatusInternalServerError)
	_ = p.tplMsg.Execute(w, messageView{
		Title:   "Error",
		Message: "Something went wrong.",
	})
}

// logWriteFailure records a failure after the response headers are already out;
// it cannot change what reaches the client, but R5-F20 still wants it logged.
func (p *Public) logWriteFailure(r *http.Request, msg string, err error) {
	slog.ErrorContext(r.Context(), msg, failureAttrs(r, err)...)
}

func (p *Public) renderUnlock(w http.ResponseWriter, _ *http.Request, token, errMsg string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = p.tplUnlock.Execute(w, unlockView{Action: "/share/" + token + "/unlock", Error: errMsg})
}

// unlockCookieName is thicket_share_<shareId> (API§2.8).
func unlockCookieName(shareID pgtype.UUID) string {
	return "thicket_share_" + pgutil.FromUUID(shareID).String()
}

// unlockPayload is what the HMAC covers: the share id, the password hash
// and the cookie expiry, so changing the share password invalidates every
// issued cookie (API§2.8).
func unlockPayload(shareID string, passwordHash, expiry string) string {
	return shareID + "|" + passwordHash + "|" + expiry
}

func unlockMAC(pepper string, payload string) []byte {
	mac := hmac.New(sha256.New, []byte(pepper))
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}

// issueUnlockCookie sets the 12 h unlock cookie: HttpOnly, SameSite=Lax,
// Path restricted to the share, Secure as in §1.5.
func (p *Public) issueUnlockCookie(w http.ResponseWriter, r *http.Request, shareRow db.Share, pepper string) {
	expiry := p.now().Add(unlockCookieLifetime)
	expiryStr := strconv.FormatInt(expiry.Unix(), 10)
	payload := unlockPayload(shareRow.ID.String(), shareRow.PasswordHash.String, expiryStr)
	value := expiryStr + "." + hex.EncodeToString(unlockMAC(pepper, payload))
	http.SetCookie(w, &http.Cookie{
		Name:     unlockCookieName(shareRow.ID),
		Value:    value,
		Path:     "/share/" + shareRow.Token,
		Expires:  expiry,
		MaxAge:   int(unlockCookieLifetime.Seconds()),
		HttpOnly: true,
		Secure:   auth.RequestIsHTTPS(r, httpx.FromTrustedProxy(r.Context())),
		SameSite: http.SameSiteLaxMode,
	})
}

// unlockCookieValid checks the cookie against the current share row: the
// expiry must lie in the future and the HMAC must match, so a password
// change or an expired cookie both fail.
func (p *Public) unlockCookieValid(r *http.Request, shareRow db.Share, pepper string) bool {
	c, err := r.Cookie(unlockCookieName(shareRow.ID))
	if err != nil || c.Value == "" {
		return false
	}
	expiryStr, macHex, found := strings.Cut(c.Value, ".")
	if !found {
		return false
	}
	expiryUnix, err := strconv.ParseInt(expiryStr, 10, 64)
	if err != nil {
		return false
	}
	if !time.Unix(expiryUnix, 0).After(p.now()) {
		return false
	}
	want := unlockMAC(pepper, unlockPayload(shareRow.ID.String(), shareRow.PasswordHash.String, expiryStr))
	got, err := hex.DecodeString(macHex)
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(want, got) == 1
}

// pageTemplate is the published-page document: title, body, subpage tree,
// nothing else (API§2.8). The CSS is self-contained; the noindex meta is
// mandatory on every page.
const pageTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{ .Title }}</title>
<style>
{{ shareCSS }}
</style>
<style>
{{ chromaCSS }}
</style>
</head>
<body>
<main class="share-main">
<h1 class="share-title">{{ .Title }}</h1>
<article class="share-body">{{ .Content }}</article>
{{ if .Rows }}
<nav class="share-tree" aria-label="Rows">
<h2>Rows</h2>
<ul>
{{ range .Rows }}<li><a href="{{ .Href }}">{{ .Title }}</a></li>
{{ end }}</ul>
</nav>
{{ end }}
{{ if .Tree }}
<nav class="share-tree" aria-label="Subpages">
<h2>Subpages</h2>
<ul>
{{ range .Tree }}<li style="margin-left:calc({{.Depth}} * 1rem)"><a href="{{ .Href }}">{{ .Title }}</a></li>
{{ end }}</ul>
</nav>
{{ end }}
</main>
</body>
</html>
`

const unlockTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>Password required</title>
<style>
{{ shareCSS }}
</style>
</head>
<body>
<main class="share-main share-narrow">
<h1 class="share-title">Password required</h1>
{{ if .Error }}<p class="share-error">{{ .Error }}</p>{{ end }}
<form method="post" action="{{ .Action }}">
<p><label>Password<br>
<input type="password" name="password" autofocus autocomplete="current-password" required></p>
<p><button type="submit">Unlock</button></p>
</form>
</main>
</body>
</html>
`

const messageTemplate = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{ .Title }}</title>
<style>
{{ shareCSS }}
</style>
</head>
<body>
<main class="share-main share-narrow">
<h1 class="share-title">{{ .Title }}</h1>
<p>{{ .Message }}</p>
</main>
</body>
</html>
`

// shareCSS is the page styling: plain, light and dark via
// prefers-color-scheme, plus print. Token colors come from the Chroma
// stylesheet, not from here.
const shareCSS = `:root { color-scheme: light dark; }
body {
	margin: 0;
	font: 16px/1.65 system-ui, -apple-system, "Segoe UI", sans-serif;
	background: #ffffff;
	color: #1f2328;
}
.share-main { max-width: 46rem; margin: 0 auto; padding: 2.5rem 1.25rem 5rem; }
.share-narrow { max-width: 24rem; }
.share-title { font-size: 1.7rem; line-height: 1.3; margin: 0 0 1.25rem; }
.share-body > :first-child { margin-top: 0; }
.share-body img { max-width: 100%; }
.share-body pre { overflow-x: auto; padding: 0.75rem; border-radius: 6px; font-size: 0.875rem; }
.share-body code { font-size: 0.875em; }
.share-body blockquote { margin: 0 0 0 0; padding: 0.25rem 1rem; border-left: 3px solid #d0d7de; }
.share-body table { border-collapse: collapse; }
.share-body th, .share-body td { border: 1px solid #d0d7de; padding: 0.35rem 0.6rem; }
a { color: #0969da; }
a.wikilink { text-decoration: none; border-bottom: 1px solid #0969da66; }
.wikilink-missing { color: #59636e; }
.embed-placeholder {
	display: inline-block; padding: 0.1rem 0.5rem; border-radius: 6px;
	background: #424a5326; color: #59636e; font-size: 0.875rem;
}
.thicket-callout { margin: 0 0 1rem; padding: 0.6rem 0.9rem; border-left: 4px solid #0969da; border-radius: 6px; background: #0969da14; }
.thicket-callout-marker { display: flex; gap: 0.5rem; align-items: baseline; font-weight: 600; }
.thicket-callout-title { font-weight: 600; }
.thicket-callout-body > :last-child { margin-bottom: 0; }
.thicket-callout[data-callout="TIP"], .thicket-callout[data-callout="IMPORTANT"] { border-left-color: #1a7f37; background: #1a7f3714; }
.thicket-callout[data-callout="WARNING"], .thicket-callout[data-callout="CAUTION"] { border-left-color: #9a6700; background: #9a670014; }
.share-tree { margin-top: 2.5rem; padding-top: 1rem; border-top: 1px solid #d0d7de; }
.share-tree h2 { font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.05em; color: #59636e; }
.share-tree ul { margin: 0; padding-left: 1.25rem; }
.share-error { color: #d1242f; }
.share-main pre, .share-main code { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
@media (prefers-color-scheme: dark) {
	body { background: #14161a; color: #e6edf3; }
	a { color: #7ee787; }
	a.wikilink { border-bottom-color: #7ee78766; }
	.share-body blockquote { border-left-color: #424a53; }
	.share-body th, .share-body td { border-color: #424a53; }
	.share-tree { border-top-color: #424a53; }
	.share-tree h2, .wikilink-missing { color: #9198a1; }
	.thicket-callout { background: #388bfd1f; }
	.thicket-callout[data-callout="TIP"], .thicket-callout[data-callout="IMPORTANT"] { background: #3fb9501f; }
	.thicket-callout[data-callout="WARNING"], .thicket-callout[data-callout="CAUTION"] { background: #d299221f; }
}
@media print {
	.share-tree, form { display: none; }
	body { background: #fff; color: #000; }
}
`
