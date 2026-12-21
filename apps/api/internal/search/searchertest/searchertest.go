// Package searchertest holds the search contract suite every backend runs
// (architecture.md §8 rule 5). Assertions are ranking-tolerant where the
// spec does not pin an order: expected ids must be present, nothing else
// may leak. Implement Backend on the fixture environment (rows for the
// Postgres backend, index pushes for an engine) and call Conform.
package searchertest

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/flungster/thicket/apps/api/internal/search"
)

// User is a fixture user.
type User struct {
	ID       uuid.UUID
	Username string
}

// Space is a fixture space.
type Space struct {
	ID         uuid.UUID
	Name       string
	Visibility string
}

// Page is a fixture page.
type Page struct {
	ID    uuid.UUID
	Space Space
	Title string
	Body  string
}

// Backend is the search backend plus the fixture operations the suite
// needs. NewBackend receives a fresh database per Conform run.
type Backend interface {
	Name() string
	Searcher() search.Searcher
	CreateUser(t *testing.T, email, username string) User
	CreateSpace(t *testing.T, owner User, name, visibility string) Space
	CreatePage(t *testing.T, owner User, space Space, title, body string) Page
	// ScopeFor returns the search scope of a user: the spaces they may read.
	ScopeFor(t *testing.T, u User) search.Scope
}

// Conform runs the contract suite against a backend factory.
func Conform(t *testing.T, newBackend func(t *testing.T) Backend) {
	ctx := context.Background()
	b := newBackend(t)
	s := b.Searcher()

	alice := b.CreateUser(t, "alice-searchertest@example.com", "alice-st")
	bob := b.CreateUser(t, "bob-searchertest@example.com", "bob-st")

	public := b.CreateSpace(t, alice, "Public Notes", "PUBLIC")
	private := b.CreateSpace(t, bob, "Private Notes", "PRIVATE")

	quokka := b.CreatePage(t, alice, public, "Quokkas", "Quokkas are small round marsupials.")
	b.CreatePage(t, alice, public, "Wallabies", "Wallabies are tall and lanky.")
	secret := b.CreatePage(t, bob, private, "Quokka Secrets", "Nobody outside bob may read quokkas here.")

	t.Run(b.Name()+"/finds pages by content with marked snippets", func(t *testing.T) {
		res, err := s.Search(ctx, search.Query{
			Scope: b.ScopeFor(t, alice), Text: "quokkas", Limit: 20,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !hasResult(res.Items, quokka.ID) {
			t.Fatalf("quokka page missing from %v", res.Items)
		}
		for _, r := range res.Items {
			if strings.Contains(r.Snippet, "<mark>") && !strings.Contains(r.Snippet, "</mark>") {
				t.Errorf("unbalanced <mark> in snippet %q", r.Snippet)
			}
			if strings.ContainsAny(r.Snippet, "<>") && !onlyMarkTags(r.Snippet) {
				t.Errorf("snippet has tags other than <mark>: %q", r.Snippet)
			}
		}
	})

	t.Run(b.Name()+"/never returns pages of unreadable spaces", func(t *testing.T) {
		res, err := s.Search(ctx, search.Query{
			Scope: b.ScopeFor(t, alice), Text: "quokkas", Limit: 50,
		})
		if err != nil {
			t.Fatal(err)
		}
		// Alice may read the PUBLIC space but not bob's PRIVATE one: the
		// secret page must never appear, even for a matching query.
		if hasResult(res.Items, secret.ID) {
			t.Fatalf("private page leaked to alice: %v", res.Items)
		}
		if !hasResult(res.Items, quokka.ID) {
			t.Fatalf("public page missing for alice: %v", res.Items)
		}
		// Bob reads the PUBLIC space and his own PRIVATE one.
		res, err = s.Search(ctx, search.Query{
			Scope: b.ScopeFor(t, bob), Text: "quokkas", Limit: 50,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !hasResult(res.Items, quokka.ID) || !hasResult(res.Items, secret.ID) {
			t.Fatalf("bob missing expected pages: %v", res.Items)
		}
	})

	t.Run(b.Name()+"/suggest puts prefix matches first and stays scoped", func(t *testing.T) {
		b.CreatePage(t, alice, public, "Quokka facts", "Facts about quokkas.")
		b.CreatePage(t, alice, public, "Marsupial watch", "Watch the marsupials.")
		hits, err := s.Suggest(ctx, search.SuggestQuery{
			Scope: b.ScopeFor(t, alice), UserID: alice.ID, Text: "quok", Limit: 10,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) == 0 || hits[0].PageID != quokka.ID {
			t.Fatalf("prefix match not first: %v", hits)
		}
		for _, h := range hits {
			if h.PageID == secret.ID {
				t.Fatal("suggest leaked a page outside the scope")
			}
		}
	})

	t.Run(b.Name()+"/space filter limits hits", func(t *testing.T) {
		other := b.CreateSpace(t, alice, "Elsewhere", "PUBLIC")
		page := b.CreatePage(t, alice, other, "Quokka elsewhere", "Quokkas live elsewhere.")
		res, err := s.Search(ctx, search.Query{
			Scope: b.ScopeFor(t, alice), Text: "quokkas", SpaceID: &other.ID, Limit: 20,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !hasResult(res.Items, page.ID) {
			t.Fatalf("filtered page missing: %v", res.Items)
		}
		for _, r := range res.Items {
			if r.SpaceID != other.ID {
				t.Fatalf("hit outside the space filter: %+v", r)
			}
		}
	})

}

func hasResult(items []search.Result, id uuid.UUID) bool {
	for _, r := range items {
		if r.PageID == id {
			return true
		}
	}
	return false
}

// onlyMarkTags reports whether the snippet contains only <mark>/</mark>
// markup (everything else must be escaped, so no raw < or > remain).
func onlyMarkTags(snippet string) bool {
	stripped := strings.NewReplacer("<mark>", "", "</mark>", "").Replace(snippet)
	return !strings.ContainsAny(stripped, "<>")
}
