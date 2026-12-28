//go:build integration

package search_test

// The Postgres backend runs the shared contract suite (M2-T06).

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/authz"
	"github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/search"
	"github.com/flungster/thicket/apps/api/internal/search/searchertest"
	"github.com/flungster/thicket/apps/api/internal/space"
	"github.com/flungster/thicket/apps/api/internal/testdb"
)

func TestPostgresBackendContract(t *testing.T) {
	searchertest.Conform(t, func(t *testing.T) searchertest.Backend {
		ctx := context.Background()
		h := testdb.Setup(ctx, t)
		pool := h.NewDB(ctx, t)
		return &fixture{t: t, ctx: ctx, pool: pool, q: db.New(pool)}
	})
}

type fixture struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	q    *db.Queries
}

func (f *fixture) Name() string { return "postgres" }

func (f *fixture) Searcher() search.Searcher { return search.NewPostgres(f.pool) }

func (f *fixture) db() *pgxpool.Pool { return f.pool }

func (f *fixture) CreateUser(_ *testing.T, email, username string) searchertest.User {
	row, err := f.q.CreateUser(f.ctx, db.CreateUserParams{
		Email: email, Username: username, DisplayName: username, RoleKey: "MEMBER",
	})
	if err != nil {
		f.t.Fatalf("create user: %v", err)
	}
	return searchertest.User{ID: uuid.UUID(row.ID.Bytes), Username: username}
}

func (f *fixture) CreateSpace(_ *testing.T, owner searchertest.User, name, visibility string) searchertest.Space {
	svc := space.New(f.db())
	sp, err := svc.Create(f.ctx, auth.User{ID: owner.ID, Username: owner.Username, Role: ref.UserRoleMember},
		space.CreateInput{Name: name, Visibility: ref.SpaceVisibility(visibility)})
	if err != nil {
		f.t.Fatalf("create space: %v", err)
	}
	return searchertest.Space{ID: sp.ID, Name: name, Visibility: visibility}
}

func (f *fixture) CreatePage(_ *testing.T, owner searchertest.User, sp searchertest.Space, title, body string) searchertest.Page {
	svc := page.New(f.db(), nil)
	p, err := svc.Create(f.ctx, auth.User{ID: owner.ID, Username: owner.Username, Role: ref.UserRoleMember},
		page.CreateInput{SpaceID: sp.ID, Title: title, ContentMD: body})
	if err != nil {
		f.t.Fatalf("create page: %v", err)
	}
	return searchertest.Page{ID: p.ID, Space: sp, Title: title, Body: body}
}

func (f *fixture) ScopeFor(_ *testing.T, u searchertest.User) search.Scope {
	ids, err := authz.New(f.q, u.ID, false).ReadableSpaces(f.ctx)
	if err != nil {
		f.t.Fatalf("scope: %v", err)
	}
	return search.Scope{SpaceIDs: ids}
}

// Reindex completes and Index/Delete accept their calls: on Postgres the
// generated column is authoritative, so all three are no-ops
// (architecture.md §8 rule 4).
func TestPostgresReindexAndNoOps(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	s := search.NewPostgres(pool)

	if err := s.Index(ctx, search.Doc{}); err != nil {
		t.Errorf("Index: %v", err)
	}
	if err := s.Delete(ctx, uuid.New()); err != nil {
		t.Errorf("Delete: %v", err)
	}
	var lastDone, lastTotal int
	if err := s.Reindex(ctx, func(done, total int) { lastDone, lastTotal = done, total }); err != nil {
		t.Errorf("Reindex: %v", err)
	}
	if lastDone != 0 || lastTotal != 0 {
		t.Errorf("progress = %d/%d", lastDone, lastTotal)
	}
}

// Tags are citext, so the search filter ignores case too.
func TestPostgresTagFilterIgnoresCase(t *testing.T) {
	ctx := context.Background()
	h := testdb.Setup(ctx, t)
	pool := h.NewDB(ctx, t)
	f := &fixture{t: t, ctx: ctx, pool: pool, q: db.New(pool)}

	ann := f.CreateUser(t, "ann@example.com", "ann")
	sp := f.CreateSpace(t, ann, "Notes", "PRIVATE")
	tagged, err := page.New(pool, nil).Create(ctx,
		auth.User{ID: ann.ID, Username: ann.Username, Role: ref.UserRoleMember},
		page.CreateInput{SpaceID: sp.ID, Title: "Doc", ContentMD: "quokkas", FrontmatterRaw: "tags: [Work]\n"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := f.Searcher().Search(ctx, search.Query{
		Scope: f.ScopeFor(t, ann), Text: "quokkas", Tags: []string{"work"}, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[0].PageID != tagged.ID {
		t.Fatalf("hits = %+v, want the page tagged Work", got.Items)
	}
}
