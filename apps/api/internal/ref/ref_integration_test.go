//go:build integration

package ref

import (
	"context"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// TestGeneratedKeysMatchDatabase asserts the generated constants equal the
// seeded rows in a migrated database for every ref_* table (table list
// discovered from information_schema, not hardcoded).
func TestGeneratedKeysMatchDatabase(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set; run against a migrated Postgres (make dev && make migrate)")
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })

	rows, err := conn.Query(ctx,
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

		var keys []string
		q := `SELECT key FROM ` + quoteIdent(table) + ` ORDER BY key`
		rows, err := conn.Query(ctx, q)
		if err != nil {
			t.Errorf("%s: query keys: %v", table, err)
			continue
		}
		keys = nil
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				t.Fatalf("scan key: %v", err)
			}
			keys = append(keys, k)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows: %v", err)
		}
		sort.Strings(keys)

		got := append([]string(nil), want...)
		sort.Strings(got)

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

func quoteIdent(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}
