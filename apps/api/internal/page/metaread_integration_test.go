//go:build integration

package page_test

// Backlinks, tags and favorites reads (M2-T09a, specs/api.md §2.6):
// visibility filtering, snippet content, tag counting and pagination,
// favorite ordering and the revive-on-re-add cycle.

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"
)

// secondUser creates another signed-in member and returns its auth.User.
func secondUser(t *testing.T, pool *pgxpool.Pool, username string) auth.User {
	t.Helper()
	row, err := db.New(pool).CreateUser(context.Background(), db.CreateUserParams{
		Email:       username + "@example.com",
		Username:    username,
		DisplayName: username,
		RoleKey:     "MEMBER",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return auth.User{ID: uuid.UUID(row.ID.Bytes), Username: username, Role: ref.UserRoleMember}
}

// taggedInput is a CreateInput with a front-matter tags list.
func taggedInput(spaceID uuid.UUID, title string, tags ...string) page.CreateInput {
	fm := "tags:\n"
	for _, tag := range tags {
		fm += "  - " + tag + "\n"
	}
	return page.CreateInput{SpaceID: spaceID, Title: title, FrontmatterRaw: strings.TrimRight(fm, "\n")}
}

// The backlink list: one entry per source page, with an HTML-escaped
// snippet around the link text.
func TestBacklinksListAndSnippet(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Escaped", ContentMD: "Old note about <Alpha> tags.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Linked", ContentMD: "See [[Alpha]] for details.",
	}); err != nil {
		t.Fatal(err)
	}

	backlinks, err := svc.Backlinks(ctx, actor, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Only the [[Alpha]] page is a source: a bare title mention is not a
	// link (markdown.md §3.1).
	if len(backlinks) != 1 || backlinks[0].Page.Title != "Linked" {
		t.Fatalf("backlinks: %+v", backlinks)
	}
	if snip := backlinks[0].Snippet; !strings.Contains(snip, "[[Alpha]]") {
		t.Fatalf("snippet missing link text: %q", snip)
	}
}

// A resolved link whose title occurs in the body gets an escaped snippet.
func TestBacklinkSnippetEscaping(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, page.CreateInput{
		SpaceID: spaceID, Title: "Src", ContentMD: "<b>[[Alpha]]</b> and more words after the link text here.",
	}); err != nil {
		t.Fatal(err)
	}
	backlinks, err := svc.Backlinks(ctx, actor, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(backlinks) != 1 {
		t.Fatalf("backlinks: %+v", backlinks)
	}
	snip := backlinks[0].Snippet
	if !strings.Contains(snip, "&lt;b&gt;") {
		t.Fatalf("snippet not escaped: %q", snip)
	}
	if strings.Contains(snip, "<") || strings.Contains(snip, ">") {
		t.Fatalf("snippet has raw markup: %q", snip)
	}
}

// Backlinks only count sources the caller can read: another user's private
// space never leaks, even when it links to the same page title. Asking for
// backlinks of a page the caller cannot read (or that does not exist) is
// ErrNotFound: the endpoint is [viewer] and must not reveal existence
// (R2-F03; api.md §2.6, §1.6).
func TestBacklinksVisibility(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	target, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Shared"})
	if err != nil {
		t.Fatal(err)
	}
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: bobSpace.ID, Title: "BobLink", ContentMD: "From [[Shared]].",
	}); err != nil {
		t.Fatal(err)
	}

	// Ann cannot read Bob's space, so the backlink list is empty.
	backlinks, err := svc.Backlinks(ctx, actor, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(backlinks) != 0 {
		t.Fatalf("leaked backlinks: %+v", backlinks)
	}

	// A page in Bob's private space: 404, even though Bob's page links
	// to readable pages.
	bobPage, err := svc.Create(ctx, bob, page.CreateInput{
		SpaceID: bobSpace.ID, Title: "Bob page", ContentMD: "Links [[Shared]].",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Backlinks(ctx, actor, bobPage.ID); err == nil {
		t.Fatal("backlinks of unreadable page: want error")
	}
	// An unknown page is indistinguishable from an unreadable one.
	if _, err := svc.Backlinks(ctx, actor, uuid.New()); err == nil {
		t.Fatal("backlinks of unknown page: want error")
	}
	// Bob, who owns the space, gets the real list.
	if links, err := svc.Backlinks(ctx, bob, bobPage.ID); err != nil || len(links) != 0 {
		t.Fatalf("bob backlinks: %v %+v", err, links)
	}
}

// Tags are counted per visible page; another user's private tags stay out.
func TestTagListAndVisibility(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	if _, err := svc.Create(ctx, actor, taggedInput(spaceID, "Guided tour", "guides", "homelab")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, actor, taggedInput(spaceID, "More guides", "guides")); err != nil {
		t.Fatal(err)
	}
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Create(ctx, bob, taggedInput(bobSpace.ID, "Bob page", "guides", "private")); err != nil {
		t.Fatal(err)
	}

	tags, err := svc.Tags(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, tag := range tags {
		counts[tag.Name] = tag.PageCount
	}
	if counts["guides"] != 2 || counts["homelab"] != 1 {
		t.Fatalf("counts: %+v", tags)
	}
	if _, ok := counts["private"]; ok {
		t.Fatalf("private tag leaked: %+v", tags)
	}
}

// Tag pages are cursor-paged in tagged order.
func TestTagPagesPagination(t *testing.T) {
	t.Parallel()
	svc, _, actor, spaceID, _, ctx := newFixture(t)

	want := []uuid.UUID{}
	for _, title := range []string{"One", "Two", "Three"} {
		p, err := svc.Create(ctx, actor, taggedInput(spaceID, title, "series"))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, p.ID)
	}

	var got []uuid.UUID
	cursor := ""
	for i := 0; i < 5; i++ {
		pages, next, err := svc.TagPages(ctx, actor, "series", 1, cursor)
		if err != nil {
			t.Fatal(err)
		}
		if len(pages) != 1 {
			t.Fatalf("page %d: %+v", i, pages)
		}
		got = append(got, pages[0].ID)
		cursor = next
		if next == "" {
			break
		}
	}
	if len(got) != 3 {
		t.Fatalf("paged pages: %v", got)
	}
	for i, id := range want {
		if got[i] != id {
			t.Fatalf("order mismatch at %d: %v want %v", i, got, want)
		}
	}

	// The cursor is opaque base64url (api.md §1.3), never the raw
	// page_tags uuid (R2-F11), and a raw uuid is rejected as invalid.
	if _, next, err := svc.TagPages(ctx, actor, "series", 1, ""); err != nil {
		t.Fatal(err)
	} else if _, err := uuid.Parse(next); err == nil {
		t.Fatalf("cursor is a raw uuid: %q", next)
	}
	if _, _, err := svc.TagPages(ctx, actor, "series", 1, uuid.New().String()); !errors.Is(err, page.ErrInvalidCursor) {
		t.Fatalf("raw uuid cursor: %v, want ErrInvalidCursor", err)
	}

	// An unknown tag is simply empty.
	pages, next, err := svc.TagPages(ctx, actor, "nothing", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 0 || next != "" {
		t.Fatalf("unknown tag: %+v %q", pages, next)
	}
}

// Favorites append at the end, order by position, survive the delete and
// re-add cycle, and never show pages outside the caller's scope.
func TestFavoritesOrderAndVisibility(t *testing.T) {
	t.Parallel()
	svc, spaceSvc, actor, spaceID, pool, ctx := newFixture(t)

	first, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "First"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Create(ctx, actor, page.CreateInput{SpaceID: spaceID, Title: "Second"})
	if err != nil {
		t.Fatal(err)
	}

	if err := svc.AddFavorite(ctx, actor, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddFavorite(ctx, actor, second.ID); err != nil {
		t.Fatal(err)
	}
	// Repeat: still one favorite, order unchanged.
	if err := svc.AddFavorite(ctx, actor, first.ID); err != nil {
		t.Fatal(err)
	}
	favs, err := svc.Favorites(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(favs) != 2 || favs[0].ID != first.ID || favs[1].ID != second.ID {
		t.Fatalf("favorites: %+v", favs)
	}

	// Remove, then re-add: the revived favorite goes to the end.
	if err := svc.RemoveFavorite(ctx, actor, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddFavorite(ctx, actor, first.ID); err != nil {
		t.Fatal(err)
	}
	favs, err = svc.Favorites(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	if len(favs) != 2 || favs[0].ID != second.ID || favs[1].ID != first.ID {
		t.Fatalf("after revive: %+v", favs)
	}

	// Removing something not favorited is a no-op; unknown pages error.
	if err := svc.RemoveFavorite(ctx, actor, second.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RemoveFavorite(ctx, actor, uuid.New()); err != nil {
		t.Fatalf("remove unknown: %v", err)
	}
	if err := svc.AddFavorite(ctx, actor, uuid.New()); err == nil {
		t.Fatal("add unknown page: want error")
	}

	// Favoriting a page the caller cannot read is ErrNotFound, exactly
	// like an unknown page: the response must not reveal that it exists
	// (R2-F02; api.md §1.6).
	bob := secondUser(t, pool, "bob")
	bobSpace, err := spaceSvc.Create(ctx, bob, space.CreateInput{Name: "Bob"})
	if err != nil {
		t.Fatal(err)
	}
	bobPage, err := svc.Create(ctx, bob, page.CreateInput{SpaceID: bobSpace.ID, Title: "Bob page"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddFavorite(ctx, actor, bobPage.ID); err == nil {
		t.Fatal("add favorite of unreadable page: want error")
	}
	favs, err = svc.Favorites(ctx, actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range favs {
		if f.ID == bobPage.ID {
			t.Fatalf("unreadable favorite leaked: %+v", favs)
		}
	}
}
