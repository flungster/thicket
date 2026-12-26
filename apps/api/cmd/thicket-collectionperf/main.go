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
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/collection"
	"github.com/flungster/thicket/apps/api/internal/config"
	"github.com/flungster/thicket/apps/api/internal/database"
	dbq "github.com/flungster/thicket/apps/api/internal/db"
	"github.com/flungster/thicket/apps/api/internal/page"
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
	// never logs in over HTTP.
	username := fmt.Sprintf("colperf%d", time.Now().UnixNano()%1_000_000)
	hash, err := auth.HashPassword("perf-password-not-real")
	if err != nil {
		return err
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
	actor := auth.User{ID: uuid.UUID(userRow.ID.Bytes), Role: ref.UserRoleAdmin}

	// A space holding one collection page with the measured schema.
	spaces := space.New(pool)
	sp, err := spaces.Create(ctx, actor, space.CreateInput{Name: fmt.Sprintf("Collection perf %d", time.Now().UnixNano()%1_000_000)})
	if err != nil {
		return fmt.Errorf("create space: %w", err)
	}
	pageSvc := page.New(pool)
	collPage, err := pageSvc.Create(ctx, actor, page.CreateInput{
		SpaceID: sp.ID, Title: "Perf collection",
	})
	if err != nil {
		return fmt.Errorf("create collection page: %w", err)
	}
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

	if err := seedRows(ctx, pool, sp.ID, collPage.ID, *rows, uuid.UUID(userRow.ID.Bytes)); err != nil {
		return err
	}
	if !*keep {
		defer func() {
			if err := cleanup(ctx, pool, sp.ID, collPage.ID); err != nil {
				fmt.Fprintln(os.Stderr, "cleanup:", err)
			}
		}()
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
// batches: the measurement is of reads, not of the seeding path. Statuses,
// counts and due dates cycle so the filter matches a quarter of the rows.
func seedRows(ctx context.Context, pool *pgxpool.Pool, spaceID, parentID uuid.UUID, rows int, author uuid.UUID) error {
	const batch = 500
	statuses := []string{"Todo", "Doing", "Done", "Blocked"}
	for start := 0; start < rows; start += batch {
		end := min(start+batch, rows)
		values := make([]any, 0, (end-start)*6)
		args := ""
		for i := start; i < end; i++ {
			base := (i - start) * 6
			args += fmt.Sprintf("($%d::uuid, $%d::uuid, $%d::text, $%d::text, $%d::jsonb, $%d::uuid),",
				base+1, base+2, base+3, base+4, base+5, base+6)
			props := fmt.Sprintf(`{"status": %q, "count": %d, "due": "2027-01-%02d"}`,
				statuses[i%len(statuses)], i%1000, i%28+1)
			values = append(values,
				spaceID, parentID, fmt.Sprintf("%010d", i),
				fmt.Sprintf("Perf row %05d", i), props, author)
		}
		args = args[:len(args)-1]
		_, err := pool.Exec(ctx, fmt.Sprintf(`
			INSERT INTO pages (space_id, parent_id, position, title, properties, updated_by)
		 VALUES %s`, args), values...)
		if err != nil {
			return fmt.Errorf("seed rows %d–%d: %w", start, end-1, err)
		}
	}
	return nil
}

// cleanup removes everything the run seeded: the rows, the views, the schema
// and the space. Seeded data is not user data, so this hard-deletes.
func cleanup(ctx context.Context, pool *pgxpool.Pool, spaceID, collID uuid.UUID) error {
	steps := []struct {
		stmt string
		id   uuid.UUID
	}{
		{`DELETE FROM pages WHERE parent_id = $1`, collID},
		{`DELETE FROM collection_views WHERE collection_page_id = $1`, collID},
		{`DELETE FROM collection_schemas WHERE page_id = $1`, collID},
		{`DELETE FROM pages WHERE id = $1`, collID},
		{`DELETE FROM space_members WHERE space_id = $1`, spaceID},
		{`DELETE FROM spaces WHERE id = $1`, spaceID},
	}
	for _, step := range steps {
		if _, err := pool.Exec(ctx, step.stmt, step.id); err != nil {
			return fmt.Errorf("%s: %w", step.stmt, err)
		}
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
