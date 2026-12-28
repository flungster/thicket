//go:build integration

package ref

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/flungster/thicket/apps/api/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestGeneratedKeysMatchDatabase asserts the generated constants equal the
// seeded rows in a migrated database for every ref_* table (table list
// discovered from information_schema, not hardcoded). The table name has to
// be interpolated into the query, so this one file keeps raw SQL: sqlc
// cannot generate a query whose relation is chosen at run time.
func TestGeneratedKeysMatchDatabase(t *testing.T) {
	ctx := context.Background()
	pool := testdb.Setup(ctx, t).NewDB(ctx, t)

	rows, err := pool.Query(ctx,
		`SELECT table_name FROM information_schema.tables
		  WHERE table_schema = 'public' AND table_name LIKE 'ref\_%' AND table_type = 'BASE TABLE'
		  ORDER BY table_name`)
	if err != nil {
		t.Fatalf("list ref tables: %v", err)
	}
	var dbTables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		dbTables = append(dbTables, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if len(dbTables) == 0 {
		t.Fatal("no ref_* tables found; run migrations first")
	}

	generated := AllRefTables()
	seen := map[string]bool{}

	for _, table := range dbTables {
		name := strings.TrimPrefix(table, "ref_")
		seen[name] = true

		want, ok := generated[name]
		if !ok {
			t.Errorf("%s exists in the database but has no generated constants", table)
			continue
		}

		keys, err := selectStrings(ctx, pool, `SELECT key FROM `+
			pgx.Identifier{table}.Sanitize()+` ORDER BY key`)
		if err != nil {
			t.Errorf("%s: query keys: %v", table, err)
			continue
		}

		got := append([]string(nil), want...)
		slices.Sort(got)

		if strings.Join(got, ",") != strings.Join(keys, ",") {
			t.Errorf("%s: generated %v != database %v", table, got, keys)
		}
	}

	for name := range generated {
		if !seen[name] {
			t.Errorf("generated constants for ref_%s but no such table in the database", name)
		}
	}
}

// selectStrings runs a single-column query and returns the values.
func selectStrings(ctx context.Context, pool *pgxpool.Pool, q string) ([]string, error) {
	rows, err := pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}

	return keys, rows.Err()
}
