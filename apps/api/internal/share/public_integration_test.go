//go:build integration

package share_test

// The public share routes (M4-T04, specs/api.md §2.8): server-rendered
// pages through the real httpx router, so the middleware stack (including
// the token-redacting access log) is the production one. The scope of a
// share is its page subtree: nothing outside leaks through links, embeds,
// subpage URLs or attachments.

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/file"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/setting"
	"github.com/flungster/thicket/apps/api/internal/share"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

type pharness struct {
	srv    *httptest.Server
	pool   *pgxpool.Pool
	q      *db.Queries
	files  *file.Service
	shares *share.Service
	owner  auth.User

	spaceID uuid.UUID
}

func newPHarness(t *testing.T) *pharness {
	t.Helper()
	ctx := context.Background()
	handle := testdb.Setup(ctx, t)
	pool := handle.NewDB(ctx, t)

	q := db.New(pool)
	settings := setting.New(q)
	if err := settings.EnsureSecrets(ctx); err != nil {
		t.Fatalf("ensure secrets: %v", err)
	}

	hash, err := auth.HashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	user, err := q.CreateUser(ctx, db.CreateUserParams{
		Email: "owner@example.com", Username: "owner", DisplayName: "Zaphod Beeblebrox",
		PasswordHash: pgutil.Text(hash), RoleKey: ref.UserRoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	owner := auth.User{ID: uuid.MustParse(user.ID.String()), Role: ref.UserRoleAdmin}

	space, err := q.CreateSpace(ctx, db.CreateSpaceParams{
		Slug: pgutil.Text("notes"), Name: "Notes",
		VisibilityKey: ref.SpaceVisibilityPrivate,
		CreatedBy:     pgutil.UUID(owner.ID), UpdatedBy: pgutil.UUID(owner.ID),
	})
	if err != nil {
		t.Fatal(err)
	}

	blobs, err := file.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// The full router, as production builds it: global middleware plus the
	// /share mount. The API mount is nil because these routes never touch
	// /api/v1.
	public := share.NewPublic(pool, file.New(pool, blobs, 1<<20), settings)
	srv := httptest.NewServer(httpx.NewRouter(httpx.Deps{
		Log:    slog.New(slog.DiscardHandler),
		Readyz: func() bool { return true },
		Share:  public.Handler(),
	}))
	t.Cleanup(srv.Close)

	return &pharness{
		srv: srv, pool: pool, q: q,
		files:  file.New(pool, blobs, 1<<20),
		shares: share.New(pool),
		owner:  owner, spaceID: uuid.MustParse(space.ID.String()),
	}
}

// createPage inserts a live page directly and returns its id; an empty
// parentID makes a top-level page.
func (h *pharness) createPage(t *testing.T, title, parentID, content string) uuid.UUID {
	t.Helper()
	var parent pgtype.UUID
	if parentID != "" {
		parent = pgutil.UUID(uuid.MustParse(parentID))
	}
	row, err := h.q.CreatePage(context.Background(), db.CreatePageParams{
		SpaceID:    pgutil.UUID(h.spaceID),
		ParentID:   parent,
		Position:   fmt.Sprintf("page-%d", time.Now().UnixNano()),
		Title:      title,
		Properties: []byte("{}"),
		ContentMd:  content,
		CreatedBy:  pgutil.UUID(h.owner.ID),
		UpdatedBy:  pgutil.UUID(h.owner.ID),
	})
	if err != nil {
		t.Fatalf("create page %q: %v", title, err)
	}
	return uuid.MustParse(row.ID.String())
}

// publishShare publishes a page and returns its token.
func (h *pharness) publishShare(t *testing.T, pageID uuid.UUID, password *string) share.Share {
	t.Helper()
	sh, err := h.shares.Create(context.Background(), h.owner, share.CreateInput{
		PageID: pageID, Password: password,
	})
	if err != nil {
		t.Fatalf("publish: %v", err)
	}
	return sh
}

func (h *pharness) get(t *testing.T, path string, cookies ...*http.Cookie) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

func (h *pharness) postUnlock(t *testing.T, token, password string) (*http.Response, string) {
	t.Helper()
	form := url.Values{"password": {password}}
	req, err := http.NewRequest(http.MethodPost, h.srv.URL+"/share/"+token+"/unlock",
		strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// No redirect following: the 303 and its cookie are the assertions.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(body)
}

// uploadAttachment stores a file on a page and returns its id.
func (h *pharness) uploadAttachment(t *testing.T, pageID uuid.UUID, name, content string) uuid.UUID {
	t.Helper()
	att, err := h.files.Upload(context.Background(), h.owner, pageID, name,
		bytes.NewReader([]byte(content)))
	if err != nil {
		t.Fatalf("upload %s: %v", name, err)
	}
	return att.ID
}

func contains(t *testing.T, what, s, fragment string) {
	t.Helper()
	if !strings.Contains(s, fragment) {
		t.Errorf("%s missing %q in:\n%s", what, fragment, s)
	}
}

func absent(t *testing.T, what, s, fragment string) {
	t.Helper()
	if strings.Contains(s, fragment) {
		t.Errorf("%s must not contain %q in:\n%s", what, fragment, s)
	}
}

func TestPublicSharePageRender(t *testing.T) {
	h := newPHarness(t)

	root := h.createPage(t, "Guide", "", "Intro with **bold** text.")
	child := h.createPage(t, "Child page", root.String(), "Child **body**.\n\n## Inner\n\nText.")
	grand := h.createPage(t, "Grand page", child.String(), "Deep text.")
	sibling := h.createPage(t, "Top Secret Sibling", "", "Hidden things.")
	// The root body is set last so it can reference the other ids.
	if _, err := h.q.UpdatePageContent(context.Background(), db.UpdatePageContentParams{
		ID:         pgutil.UUID(root),
		Title:      "Guide",
		Properties: []byte("{}"),
		ContentMd: strings.Join([]string{
			"Intro with **bold** text.",
			"",
			"[[Child page]] and [[Grand page]].",
			"[[Top Secret Sibling|" + sibling.String() + "]]",
			"[[Unresolved thing]]",
			"[[Child page|alias-name|" + child.String() + "]]",
		}, "\n"),
		UpdatedBy: pgutil.UUID(h.owner.ID),
		Version:   1,
	}); err != nil {
		t.Fatal(err)
	}

	sh := h.publishShare(t, root, nil)
	token := sh.Token

	resp, body := h.get(t, "/share/"+token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content-type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "private, max-age=60" {
		t.Errorf("cache-control = %q", cc)
	}
	contains(t, "page", body, `<meta name="robots" content="noindex">`)
	contains(t, "title", body, "<h1")
	contains(t, "title text", body, "Guide")
	contains(t, "rendered body", body, "<strong>bold</strong>")
	contains(t, "child link", body, `/share/`+token+`/p/`+child.String())
	contains(t, "child link text", body, "Child page")
	// The subpage tree shows the root's children.
	contains(t, "tree", body, "Subpages")

	// Out-of-subtree links render as their text: no href, no id.
	if strings.Contains(body, sibling.String()) {
		t.Errorf("sibling id leaked:\n%s", body)
	}
	contains(t, "sibling text", body, "Top Secret Sibling")
	// Unresolved links are marked, never linked.
	contains(t, "missing link", body, `<span class="wikilink-missing">Unresolved thing</span>`)

	// No authors, no ancestors above the published page.
	absent(t, "author", body, "Zaphod")
	absent(t, "author email", body, "owner@example.com")

	// A subpage renders through its own route, with its children listed.
	resp2, body2 := h.get(t, "/share/"+token+"/p/"+child.String())
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("subpage status = %d:\n%s", resp2.StatusCode, body2)
	}
	contains(t, "subpage body", body2, "<strong>body</strong>")
	contains(t, "subpage tree", body2, "Grand page")
	contains(t, "subpage tree link", body2, "/p/"+grand.String())
}

func TestPublicCollectionShowsRowsOnly(t *testing.T) {
	h := newPHarness(t)

	col := h.createPage(t, "Tasks", "", "Collection body **text**.")
	if _, err := h.pool.Exec(context.Background(),
		`UPDATE pages SET is_collection = true WHERE id = $1`, pgutil.UUID(col)); err != nil {
		t.Fatal(err)
	}
	rowOne := h.createPage(t, "Ship the thing", col.String(), "Row body.")
	h.createPage(t, "Second row", col.String(), "More.")
	// The body carries a view embed too: it renders as the placeholder, and
	// the fence never reaches the page (COL§10, markdown.md §3.5).
	if _, err := h.q.UpdatePageContent(context.Background(), db.UpdatePageContentParams{
		ID:         pgutil.UUID(col),
		Title:      "Tasks",
		Properties: []byte("{}"),
		ContentMd: strings.Join([]string{
			"Collection body **text**.",
			"",
			"```thicket-view",
			"collection: " + col.String(),
			"view: 0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d5f",
			"```",
		}, "\n"),
		UpdatedBy: pgutil.UUID(h.owner.ID),
		Version:   1,
	}); err != nil {
		t.Fatal(err)
	}

	sh := h.publishShare(t, col, nil)
	resp, out := h.get(t, "/share/"+sh.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, out)
	}

	// Title, body and the plain row list.
	contains(t, "title", out, "Tasks")
	contains(t, "body", out, "<strong>text</strong>")
	contains(t, "rows heading", out, "Rows")
	contains(t, "row link", out, "/share/"+sh.Token+"/p/"+rowOne.String())
	contains(t, "row title", out, "Ship the thing")
	contains(t, "second row", out, "Second row")

	// No columns, no values, no view data: just links — and the rows are not
	// listed a second time in a subpage tree (COL§10).
	absent(t, "subpages tree", out, ">Subpages<")
	// No columns, no values, no view data: just links.
	absent(t, "table", out, "<table")
	absent(t, "fence", out, "thicket-view")
	absent(t, "view id", out, "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d5f")
	contains(t, "embed placeholder", out, "Embedded content is not available.")
}

func TestPublicShareXSS(t *testing.T) {
	h := newPHarness(t)
	body := strings.Join([]string{
		`<script>alert(1)</script>`,
		``,
		`<svg onload="alert(1)"><circle/></svg>`,
		``,
		`<img src=x onerror=alert(1)>`,
		``,
		`[click](javascript:alert(1))`,
		``,
		`<iframe src="https://evil.example"></iframe>`,
		``,
		`<details>`,
		`<summary>Toggle</summary>`,
		``,
		`Safe **content**.`,
		``,
		`</details>`,
	}, "\n")
	page := h.createPage(t, "XSS", "", body)
	sh := h.publishShare(t, page, nil)

	resp, out := h.get(t, "/share/"+sh.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d:\n%s", resp.StatusCode, out)
	}
	for _, forbidden := range []string{"<script", "<svg", "<circle", "<iframe", "javascript:"} {
		absent(t, "xss", out, forbidden)
	}
	// The raw HTML that is not a toggle renders as escaped text.
	contains(t, "escaped script", out, "&lt;script&gt;")
	contains(t, "escaped svg", out, "&lt;svg")
	contains(t, "escaped img", out, "&lt;img")
	// The toggle survives (markdown.md §3.4).
	contains(t, "details", out, "<details>")
	contains(t, "summary", out, "<summary>Toggle</summary>")
	contains(t, "safe content", out, "<strong>content</strong>")
}

func TestPublicShareScopeEscapes(t *testing.T) {
	h := newPHarness(t)

	child := h.createPage(t, "Child", "", "Inside.")
	other := h.createPage(t, "Outside page", "", "Outside body text.")
	root := h.createPage(t, "Root", "", "Root body.")
	_ = child

	sh := h.publishShare(t, root, nil)
	token := sh.Token

	// A page outside the subtree 404s on its own route.
	resp, body := h.get(t, "/share/"+token+"/p/"+other.String())
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("outside page status = %d", resp.StatusCode)
	}
	absent(t, "outside page", body, "Outside body text")

	// An unknown page id gives the very same 404 page as an unknown token.
	_, unknownPage := h.get(t, "/share/"+token+"/p/"+uuid.New().String())
	_, unknownToken := h.get(t, "/share/"+uuid.New().String())
	if unknownPage != unknownToken {
		t.Errorf("unknown page and unknown token 404 bodies differ:\n%s\n---\n%s", unknownPage, unknownToken)
	}
	if resp.StatusCode == http.StatusOK {
		t.Fatal("sanity")
	}

	// A trashed published page goes dark (API§2.8).
	trashed := h.createPage(t, "Doomed", "", "Doomed body.")
	trashedShare := h.publishShare(t, trashed, nil)
	if err := h.q.SoftDeletePages(context.Background(), db.SoftDeletePagesParams{
		Column1:   []pgtype.UUID{pgutil.UUID(trashed)},
		DeletedAt: pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	resp2, body2 := h.get(t, "/share/"+trashedShare.Token)
	if resp2.StatusCode != http.StatusNotFound {
		t.Errorf("trashed root status = %d", resp2.StatusCode)
	}
	absent(t, "trashed", body2, "Doomed body")
}

// An embed is scoped like every other reference (M4 review, API§2.8): an
// out-of-subtree embed renders the placeholder through the real EmbedBody
// wiring and leaks neither the target's title nor its body, while an
// in-subtree embed renders its target's body.
func TestPublicShareEmbedScopeEscape(t *testing.T) {
	h := newPHarness(t)

	root := h.createPage(t, "Root", "", "")
	child := h.createPage(t, "Child", root.String(), "Child body text.")
	outside := h.createPage(t, "Outside page", "", "Outside body text.")
	if _, err := h.q.UpdatePageBody(context.Background(), db.UpdatePageBodyParams{
		ID:        pgutil.UUID(root),
		ContentMd: "Root body. ![[Child|" + child.String() + "]] ![[Outside page|" + outside.String() + "]] ![[Nowhere]]",
		Version:   1,
	}); err != nil {
		t.Fatalf("set root body: %v", err)
	}

	sh := h.publishShare(t, root, nil)
	resp, body := h.get(t, "/share/"+sh.Token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("share status = %d:\n%s", resp.StatusCode, body)
	}

	// The EmbedBody wiring is live: the in-subtree target's body rendered.
	contains(t, "in-subtree embed", body, "Child body text.")

	// The out-of-subtree embed is a placeholder that names nothing.
	if !strings.Contains(body, "embed-placeholder") {
		t.Errorf("out-of-subtree embed must render a placeholder:\n%s", body)
	}
	absent(t, "out-of-subtree embed", body, "Outside body text.")
	absent(t, "out-of-subtree embed", body, "Outside page")
}

// The share file route follows the spec wording (API§2.8): served is "a
// file that a published page uses and whose owning page is in the same
// space". Ownership alone is not enough, and neither is a reference from
// another space (R5-F09).
func TestPublicShareFiles(t *testing.T) {
	h := newPHarness(t)

	root := h.createPage(t, "Root", "", "Root body.")
	child := h.createPage(t, "Child", root.String(), "Child body.")
	cousin := h.createPage(t, "Cousin", "", "Cousin body.") // same space, outside the subtree

	insideID := h.uploadAttachment(t, child, "inside.png", "PNGDATA")
	cousinID := h.uploadAttachment(t, cousin, "cousin.pdf", "PDFDATA")

	// A page in another space owns a file of its own.
	otherSpace, err := h.q.CreateSpace(context.Background(), db.CreateSpaceParams{
		Slug: pgutil.Text("other"), Name: "Other",
		VisibilityKey: ref.SpaceVisibilityPrivate,
		CreatedBy:     pgutil.UUID(h.owner.ID), UpdatedBy: pgutil.UUID(h.owner.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	otherPage, err := h.q.CreatePage(context.Background(), db.CreatePageParams{
		SpaceID:    otherSpace.ID,
		Position:   "page-other",
		Title:      "Other page",
		Properties: []byte("{}"),
		ContentMd:  "Other body.",
		CreatedBy:  pgutil.UUID(h.owner.ID),
		UpdatedBy:  pgutil.UUID(h.owner.ID),
	})
	if err != nil {
		t.Fatal(err)
	}
	otherID := h.uploadAttachment(t, pgutil.FromUUID(otherPage.ID), "other.png", "OTHERDATA")

	sh := h.publishShare(t, root, nil)
	base := "/share/" + sh.Token

	// A file no published content uses is not served, even though a subtree
	// page owns it.
	resp, body := h.get(t, base+"/files/"+insideID.String()+"/inside.png")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unused file status = %d, want 404:\n%s", resp.StatusCode, body)
	}
	absent(t, "unused file", body, "PNGDATA")

	// Once a subtree page uses it, the bytes serve: images inline.
	h.setBody(t, child, "Child body.",
		"![inside](/api/v1/files/"+insideID.String()+"/inside.png)")
	resp, body = h.get(t, base+"/files/"+insideID.String()+"/inside.png")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("used file status = %d:\n%s", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Errorf("content-type = %q", ct)
	}
	if disp := resp.Header.Get("Content-Disposition"); disp != "inline" {
		t.Errorf("disposition = %q", disp)
	}
	if body != "PNGDATA" {
		t.Errorf("body = %q", body)
	}

	// A file owned outside the subtree serves when a published page uses it
	// and the owner is in the same space; non-images download.
	h.setBody(t, root, "Root body.",
		"[cousin](/api/v1/files/"+cousinID.String()+"/cousin.pdf)")
	resp2, body2 := h.get(t, base+"/files/"+cousinID.String()+"/cousin.pdf")
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("cross-page file status = %d:\n%s", resp2.StatusCode, body2)
	}
	if disp := resp2.Header.Get("Content-Disposition"); disp != "attachment" {
		t.Errorf("disposition = %q", disp)
	}
	if body2 != "PDFDATA" {
		t.Errorf("body = %q", body2)
	}

	// A file owned in another space does not serve, even when a published
	// page uses it.
	h.setBody(t, root, "Root body.",
		"[cousin](/api/v1/files/"+cousinID.String()+"/cousin.pdf)\n\n"+
			"![other](/api/v1/files/"+otherID.String()+"/other.png)")
	resp3, body3 := h.get(t, base+"/files/"+otherID.String()+"/other.png")
	if resp3.StatusCode != http.StatusNotFound {
		t.Errorf("other-space file status = %d, want 404:\n%s", resp3.StatusCode, body3)
	}
	absent(t, "other-space file", body3, "OTHERDATA")

	// An unknown file id 404s too.
	resp4, _ := h.get(t, base+"/files/"+uuid.New().String()+"/x.png")
	if resp4.StatusCode != http.StatusNotFound {
		t.Errorf("unknown file status = %d", resp4.StatusCode)
	}
}

// setBody rewrites a page's content so the test can make a page "use" a file.
func (h *pharness) setBody(t *testing.T, pageID uuid.UUID, title, content string) {
	t.Helper()
	if _, err := h.q.UpdatePageContent(context.Background(), db.UpdatePageContentParams{
		ID:         pgutil.UUID(pageID),
		Title:      title,
		Properties: []byte("{}"),
		ContentMd:  content,
		UpdatedBy:  pgutil.UUID(h.owner.ID),
		Version:    1,
	}); err != nil {
		t.Fatalf("set body of %s: %v", pageID, err)
	}
}

func TestPublicShareUnlock(t *testing.T) {
	h := newPHarness(t)
	page := h.createPage(t, "Locked", "", "Secret **contents**.")
	password := "correct horse battery"
	sh := h.publishShare(t, page, &password)
	token := sh.Token

	// Without the cookie: the unlock form, nothing else.
	resp, body := h.get(t, "/share/"+token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("locked status = %d", resp.StatusCode)
	}
	absent(t, "locked", body, "Secret")
	contains(t, "form", body, `<form method="post" action="/share/`+token+`/unlock"`)
	contains(t, "noindex", body, "noindex")

	// Wrong password: 401 and the form again.
	resp2, body2 := h.postUnlock(t, token, "wrong password")
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d:\n%s", resp2.StatusCode, body2)
	}
	contains(t, "error", body2, "Incorrect password.")

	// Right password: a redirect and the cookie of API§2.8.
	resp3, _ := h.postUnlock(t, token, password)
	if resp3.StatusCode != http.StatusSeeOther {
		t.Fatalf("unlock status = %d", resp3.StatusCode)
	}
	if loc := resp3.Header.Get("Location"); loc != "/share/"+token {
		t.Errorf("location = %q", loc)
	}
	cookies := resp3.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v", cookies)
	}
	c := cookies[0]
	if c.Name != "thicket_share_"+sh.ID.String() {
		t.Errorf("cookie name = %q", c.Name)
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie flags: %+v", c)
	}
	if c.Path != "/share/"+token {
		t.Errorf("cookie path = %q", c.Path)
	}
	if int(c.MaxAge) != int((12 * time.Hour).Seconds()) {
		t.Errorf("cookie max-age = %d", c.MaxAge)
	}

	// With the cookie the page shows.
	resp4, body4 := h.get(t, "/share/"+token, c)
	if resp4.StatusCode != http.StatusOK {
		t.Fatalf("unlocked status = %d", resp4.StatusCode)
	}
	contains(t, "contents", body4, "<strong>contents</strong>")

	// Changing the share password invalidates the cookie (API§2.8).
	newPassword := "not your password"
	if _, err := h.shares.Update(context.Background(), h.owner, sh.ID,
		share.UpdateInput{Password: &newPassword}); err != nil {
		t.Fatal(err)
	}
	_, body5 := h.get(t, "/share/"+token, c)
	absent(t, "stale cookie", body5, "Secret")
	contains(t, "form again", body5, "Password required")

	// The new password works.
	resp6, _ := h.postUnlock(t, token, newPassword)
	fresh := resp6.Cookies()
	if len(fresh) != 1 {
		t.Fatalf("fresh cookies = %v", fresh)
	}
	_, body7 := h.get(t, "/share/"+token, fresh[0])
	contains(t, "new cookie", body7, "Secret")
}

func TestPublicShareUnlockRateLimit(t *testing.T) {
	h := newPHarness(t)
	page := h.createPage(t, "Rate", "", "Limited.")
	password := "correct horse battery"
	sh := h.publishShare(t, page, &password)

	// API§1.5: 5/min per IP per share.
	for i := range 5 {
		resp, _ := h.postUnlock(t, sh.Token, "wrong")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status = %d", i+1, resp.StatusCode)
		}
	}
	resp, body := h.postUnlock(t, sh.Token, password)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("6th attempt status = %d:\n%s", resp.StatusCode, body)
	}
	if ra := resp.Header.Get("Retry-After"); ra != "60" {
		t.Errorf("retry-after = %q", ra)
	}
}

func TestPublicShareTokenStates(t *testing.T) {
	h := newPHarness(t)

	// Unknown token.
	_, unknown := h.get(t, "/share/"+strings.Repeat("a", 43))

	// Expired share.
	expiredPage := h.createPage(t, "Expired", "", "Expired body.")
	expired := h.publishShare(t, expiredPage, nil)
	if _, err := h.q.UpdateShare(context.Background(), db.UpdateShareParams{
		ID:        pgutil.UUID(expired.ID),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true},
	}); err != nil {
		t.Fatal(err)
	}
	respExpired, expiredBody := h.get(t, "/share/"+expired.Token)
	if respExpired.StatusCode != http.StatusNotFound {
		t.Errorf("expired status = %d", respExpired.StatusCode)
	}

	// Unpublished share.
	gonePage := h.createPage(t, "Gone", "", "Gone body.")
	gone := h.publishShare(t, gonePage, nil)
	if err := h.shares.Unpublish(context.Background(), h.owner, gone.ID); err != nil {
		t.Fatal(err)
	}
	respGone, goneBody := h.get(t, "/share/"+gone.Token)
	if respGone.StatusCode != http.StatusNotFound {
		t.Errorf("unpublished status = %d", respGone.StatusCode)
	}
	absent(t, "gone", goneBody, "Gone body")

	// The gate is shared by all three routes (R5-F24): unknown and expired
	// tokens 404 on the page, unlock form and file download alike.
	filePath := "/share/%s/files/00000000-0000-7000-8000-000000000000/pic.png"

	respUnknownUnlock, bodyUnknownUnlock := h.postUnlock(t, strings.Repeat("a", 43), "guess")
	if respUnknownUnlock.StatusCode != http.StatusNotFound {
		t.Errorf("unknown unlock status = %d", respUnknownUnlock.StatusCode)
	}
	respUnknownFile, bodyUnknownFile := h.get(t, fmt.Sprintf(filePath, strings.Repeat("a", 43)))
	if respUnknownFile.StatusCode != http.StatusNotFound {
		t.Errorf("unknown file status = %d", respUnknownFile.StatusCode)
	}

	respExpiredUnlock, bodyExpiredUnlock := h.postUnlock(t, expired.Token, "guess")
	if respExpiredUnlock.StatusCode != http.StatusNotFound {
		t.Errorf("expired unlock status = %d", respExpiredUnlock.StatusCode)
	}
	respExpiredFile, bodyExpiredFile := h.get(t, fmt.Sprintf(filePath, expired.Token))
	if respExpiredFile.StatusCode != http.StatusNotFound {
		t.Errorf("expired file status = %d", respExpiredFile.StatusCode)
	}

	// Every dark end is the same 404 page (API§2.8).
	if expiredBody != goneBody || goneBody != unknown {
		t.Errorf("404 bodies differ:\n%q\n%q\n%q", expiredBody, goneBody, unknown)
	}
	if bodyUnknownUnlock != unknown || bodyExpiredUnlock != unknown ||
		bodyUnknownFile != unknown || bodyExpiredFile != unknown {
		t.Errorf("route 404 bodies differ:\nunknown-unlock=%q\nexpired-unlock=%q\nunknown-file=%q\nexpired-file=%q",
			bodyUnknownUnlock, bodyExpiredUnlock, bodyUnknownFile, bodyExpiredFile)
	}
	contains(t, "404 page", unknown, "noindex")
}
