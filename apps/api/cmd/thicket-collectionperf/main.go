// Command thicket-collectionperf measures collection query latency against a
// seeded collection (task M5-T11, specs/collections.md §8): a query with two
// filters and one sort, and group totals, over a 5,000-row collection. It
// seeds the rows straight into the database, measures through the collection
// service (the code path behind POST /collections/{pageId}/query and
// /groups) and removes everything again unless -keep is set. Dev only:
//
//	DATABASE_URL=... go run ./cmd/thicket-collectionperf [-rows 5000] [-q 50]
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	dbq "github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
	"github.com/flungster/thicket/apps/api/internal/pgutil"
	"github.com/flungster/thicket/apps/api/internal/ref"
	"github.com/flungster/thicket/apps/api/internal/space"

	thicketdb "github.com/flungster/thicket/db"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "thicket-collectionperf:", err)
		os.Exit(1)
	}
}

func run() error {
	fs := flag.NewFlagSet("thicket-collectionperf", flag.ContinueOnError)
	rows := fs.Int("rows", 5000, "seeded rows")
	queries := fs.Int("q", 50, "measured queries per endpoint")
	warmup := fs.Int("warmup", 5, "unmeasured warm-up queries per endpoint")
	keep := fs.Bool("keep", false, "keep the seeded collection afterwards")
	if err := fs.Parse(os.Args[1:]); err != nil {
		return err
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	db, err := database.Connect(ctx, cfg.DatabaseURL, thicketdb.Migrations)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(); err != nil {
		return err
	}
	pool := db.Pool()
	q := dbq.New(pool)

	// A dedicated admin user, created straight in the database: the run
	// never logs in over HTTP. Its password is random and never printed (R6-F46).
	username := fmt.Sprintf("colperf%d", time.Now().UnixNano()%1_000_000)
	secret := make([]byte, 16)
	if _, err := rand.Read(secret); err != nil {
		return fmt.Errorf("generate password: %w", err)
	}
	hash, err := auth.HashPassword(hex.EncodeToString(secret))
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	userRow, err := q.CreateUser(ctx, dbq.CreateUserParams{
		Email:        pgtype.Text{String: username + "@perf.local", Valid: true},
		Username:     pgtype.Text{String: username, Valid: true},
		DisplayName:  "Collection perf user",
		PasswordHash: pgtype.Text{String: hash, Valid: true},
		RoleKey:      ref.UserRoleAdmin,
	})
	if err != nil {
		return fmt.Errorf("create perf user: %w", err)
	}

	// Registered as soon as the user exists, so a failure in any later step
	// still removes it (R6-F46). -keep skips the whole cleanup.
	run := &perfRun{user: userRow.ID}
	defer func() {
		if *keep {
			return
		}
		if err := run.cleanup(ctx, q); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
		}
	}()

	actor := auth.User{ID: uuid.UUID(userRow.ID.Bytes), Role: ref.UserRoleAdmin}

	// A space holding one collection page with the measured schema.
	spaces := space.New(pool)
	sp, err := spaces.Create(ctx, actor, space.CreateInput{Name: fmt.Sprintf("Collection perf %d", time.Now().UnixNano()%1_000_000)})
	if err != nil {
		return fmt.Errorf("create space: %w", err)
	}
	run.space = pgutil.UUID(sp.ID) // cleanup removes it once the run is over.
	pageSvc := page.New(pool)
	collPage, err := pageSvc.Create(ctx, actor, page.CreateInput{
		SpaceID: sp.ID, Title: "Perf collection",
	})
	if err != nil {
		return fmt.Errorf("create collection page: %w", err)
	}
	run.page = pgutil.UUID(collPage.ID) // cleanup removes it once the run is over.
	collectionSvc := collection.New(pool, pageSvc, 25*1024*1024, os.TempDir())
	if _, _, err := collectionSvc.Convert(ctx, actor, collPage.ID); err != nil {
		return fmt.Errorf("convert: %w", err)
	}
	version := 1
	if _, _, _, err := collectionSvc.PutSchema(ctx, actor, collPage.ID, &version, collection.PutInput{
		Schema: collection.Schema{Properties: []collection.Property{
			{Key: "status", Name: "Status", Type: ref.PropertyTypeStatus, Options: []collection.Option{
				{Value: "Todo", Color: ref.OptionColorGray},
				{Value: "Doing", Color: ref.OptionColorBlue},
				{Value: "Done", Color: ref.OptionColorGreen},
				{Value: "Blocked", Color: ref.OptionColorRed},
			}},
			{Key: "count", Name: "Count", Type: ref.PropertyTypeNumber},
			{Key: "due", Name: "Due", Type: ref.PropertyTypeDate},
		}},
	}); err != nil {
		return fmt.Errorf("put schema: %w", err)
	}

	// The two measured views: a filtered, sorted query and group totals.
	filter := `{"and": [{"property": "status", "op": "EQ", "value": "Todo"},` +
		` {"property": "count", "op": "GTE", "value": 250}]}`
	queryView, err := collectionSvc.CreateView(ctx, actor, collPage.ID, collection.CreateViewInput{
		Name: "Perf query", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"columns": [{"key": "status"}, {"key": "count"}],` +
			`"filter": ` + filter + `,` +
			`"sort": [{"property": "count", "direction": "ASC"}]}`),
	})
	if err != nil {
		return fmt.Errorf("create query view: %w", err)
	}
	groupView, err := collectionSvc.CreateView(ctx, actor, collPage.ID, collection.CreateViewInput{
		Name: "Perf groups", Type: ref.ViewTypeTable,
		Definition: json.RawMessage(`{"columns": [{"key": "status"}],` +
			`"filter": ` + filter + `,"groupBy": "status"}`),
	})
	if err != nil {
		return fmt.Errorf("create group view: %w", err)
	}

	if err := seedRows(ctx, q, run.space, run.page, *rows, userRow.ID); err != nil {
		return fmt.Errorf("seed rows: %w", err)
	}

	fmt.Printf("seeded %d rows; measuring %d queries (+%d warm-up)\n", *rows, *queries, *warmup)

	querySamples, err := measure(*queries, *warmup, func() error {
		_, err := collectionSvc.Query(ctx, actor, collPage.ID, collection.QueryInput{
			ViewID: queryView.ID, Limit: 200,
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("query: %w", err)
	}
	groupSamples, err := measure(*queries, *warmup, func() error {
		_, err := collectionSvc.Groups(ctx, actor, collPage.ID, collection.GroupsInput{
			ViewID: groupView.ID,
		})
		return err
	})
	if err != nil {
		return fmt.Errorf("groups: %w", err)
	}

	report("query (2 filters + 1 sort, limit 200)", querySamples)
	report("groups (totals)", groupSamples)
	return nil
}

// seedRows inserts the collection's rows straight into the database, in
// batches of 500: the measurement is of reads, not of the seeding path.
// Statuses, counts and due dates cycle so the filter matches a quarter of
// the rows. Each batch travels as one jsonb array (R6-F46: no raw SQL here).
func seedRows(ctx context.Context, q *dbq.Queries, spaceID, parentID pgtype.UUID, rows int, author pgtype.UUID) error {
	const batch = 500
	statuses := []string{"Todo", "Doing", "Done", "Blocked"}
	for start := 0; start < rows; start += batch {
		end := min(start+batch, rows)
		parts := make([]string, 0, end-start) // one object per row: pos, ttl and prp.
		for i := start; i < end; i++ {
			props := fmt.Sprintf(`{"status": %q, "count": %d, "due": "2027-01-%02d"}`,
				statuses[i%len(statuses)], i%1000, i%28+1)
			parts = append(parts, fmt.Sprintf(
				`{"pos":"%010d","ttl":"Perf row %05d","prp":%s}`, i, i, props))
		}
		if err := q.PerfSeedRows(ctx, dbq.PerfSeedRowsParams{
			Space:    spaceID,
			ParentID: parentID,
			Author:   author,
			Rows:     []byte("[" + strings.Join(parts, ",") + "]"),
		}); err != nil {
			return fmt.Errorf("seed rows %d–%d: %w", start, end-1, err)
		}
	}
	return nil
}

// perfRun tracks the synthetic rows this run creates so cleanup can remove
// them — including when a later step fails (R6-F46). space and page are valid
// only once those steps have succeeded.
type perfRun struct {
	user  pgtype.UUID // the synthetic admin user; valid from creation on.
	space pgtype.UUID // filled once the space exists.
	page  pgtype.UUID // filled once the collection page exists.
}

// cleanup removes everything in FK order: seeded rows, views and schema of the
// collection page, then the page itself, memberships, space and finally the
// user. Seeded data — and this run's own admin account — is not real user
// data, so it hard-deletes (R6-F46).
func (r *perfRun) cleanup(ctx context.Context, q *dbq.Queries) error {
	if r.page.Valid {
		if err := q.PerfDeleteRows(ctx, r.page); err != nil {
			return fmt.Errorf("delete rows: %w", err)
		}
		if err := q.PerfDeleteViews(ctx, r.page); err != nil {
			return fmt.Errorf("delete views: %w", err)
		}
		if err := q.PerfDeleteSchema(ctx, r.page); err != nil {
			return fmt.Errorf("delete schema: %w", err)
		}
		if err := q.PerfDeleteCollectionPage(ctx, r.page); err != nil {
			return fmt.Errorf("delete collection page: %w", err)
		}
	}
	if r.space.Valid {
		if err := q.PerfDeleteSpaceMembers(ctx, r.space); err != nil {
			return fmt.Errorf("delete space members: %w", err)
		}
		if err := q.PerfDeleteSpace(ctx, r.space); err != nil {
			return fmt.Errorf("delete space: %w", err)
		}
	}
	if err := q.PerfDeleteUser(ctx, r.user); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return nil
}

// measure runs op warmup+queries times and returns the latencies in ms.
func measure(queries, warmup int, op func() error) ([]float64, error) {
	var samples []float64
	for i := 0; i < queries+warmup; i++ {
		start := time.Now()
		err := op()
		elapsed := float64(time.Since(start).Nanoseconds()) / 1e6
		if err != nil {
			return nil, err
		}
		if i >= warmup {
			samples = append(samples, elapsed)
		}
	}
	return samples, nil
}

// report prints the p50/p95/max of a latency sample.
func report(name string, ms []float64) {
	sort.Float64s(ms)
	pct := func(p float64) float64 {
		idx := int(math.Ceil(p/100*float64(len(ms)))) - 1
		if idx < 0 {
			idx = 0
		}
		return ms[idx]
	}
	fmt.Printf("%s: n=%d p50=%.1fms p95=%.1fms max=%.1fms\n",
		name, len(ms), pct(50), pct(95), ms[len(ms)-1])
}
