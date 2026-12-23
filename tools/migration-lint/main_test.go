package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func lintOne(t *testing.T, content string) []Violation {
	t.Helper()
	dir := t.TempDir()
	path := write(t, dir, "20990101000000_test.sql", content)
	return LintFile(path)
}

func messages(vs []Violation) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = v.Error()
	}
	return strings.Join(parts, "\n")
}

func TestCleanCreateTablePasses(t *testing.T) {
	vs := lintOne(t, `-- Test: a normal additive migration.

-- migrate:up
CREATE TABLE pages (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL,
  title      text        NOT NULL DEFAULT ''
);
CREATE TRIGGER pages_set_updated_at BEFORE UPDATE ON pages
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- migrate:down
DROP TABLE IF EXISTS pages;
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got:\n%s", messages(vs))
	}
}

func TestRefTableNeedsNoStandardColumns(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
CREATE TABLE ref_page_kind (
  key         text PRIMARY KEY,
  description text NOT NULL
);

-- migrate:down
DROP TABLE IF EXISTS ref_page_kind;
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got:\n%s", messages(vs))
	}
}

func TestMissingStandardColumnFails(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
CREATE TABLE pages (
  id             uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  deleted_at     timestamptz NULL,
  title          text        NOT NULL
);
CREATE TRIGGER pages_set_updated_at BEFORE UPDATE ON pages
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();
ALTER TABLE pages DROP COLUMN title;

-- migrate:down
SELECT 1;
`)
	got := messages(vs)
	if !strings.Contains(got, "DROP TABLE/COLUMN") {
		t.Errorf("expected DROP COLUMN violation, got:\n%s", got)
	}
}

func TestMissingTriggerFails(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
CREATE TABLE pages (
  id         uuid        PRIMARY KEY DEFAULT uuidv7(),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz NULL
);

-- migrate:down
SELECT 1;
`)
	if !strings.Contains(messages(vs), "set_updated_at trigger") {
		t.Errorf("expected trigger violation, got:\n%s", messages(vs))
	}
}

func TestDestructiveStatementsFail(t *testing.T) {
	cases := map[string]string{
		"drop table":  "DROP TABLE pages;",
		"rename":      "ALTER TABLE pages RENAME TO documents;",
		"type change": "ALTER TABLE pages ALTER COLUMN title TYPE varchar(500);",
		"ref delete":  "DELETE FROM ref_page_kind WHERE key = 'NOTE';",
		"enum type":   "CREATE TYPE page_kind AS ENUM ('NOTE');",
		"not null":    "ALTER TABLE pages ALTER COLUMN title SET NOT NULL;",
	}
	for name, stmt := range cases {
		t.Run(name, func(t *testing.T) {
			vs := lintOne(t, "-- migrate:up\n"+stmt+"\n\n-- migrate:down\nSELECT 1;\n")
			if len(vs) == 0 {
				t.Errorf("expected a violation for %q", stmt)
			}
		})
	}
}

func TestContractAnnotationSkipsDestructiveChecks(t *testing.T) {
	vs := lintOne(t, `-- contract: pages.title is NOT NULL in every released version; R0 review approved.

-- migrate:up
ALTER TABLE pages ALTER COLUMN title SET NOT NULL;

-- migrate:down
SELECT 1;
`)
	if len(vs) != 0 {
		t.Errorf("contract migration should skip destructive checks, got:\n%s", messages(vs))
	}
}

func TestNotNullWithValidateConstraintPasses(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
ALTER TABLE pages ADD CONSTRAINT pages_title_nn_chk CHECK (title IS NOT NULL) NOT VALID;
ALTER TABLE pages VALIDATE CONSTRAINT pages_title_nn_chk;
ALTER TABLE pages ALTER COLUMN title SET NOT NULL;

-- migrate:down
SELECT 1;
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got:\n%s", messages(vs))
	}
}

func TestDownSectionNotScanned(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
ALTER TABLE pages ADD COLUMN summary text NULL;

-- migrate:down
DROP TABLE pages;
`)
	if len(vs) != 0 {
		t.Errorf("down section must not be scanned, got:\n%s", messages(vs))
	}
}

func TestMissingSectionsFail(t *testing.T) {
	vs := lintOne(t, "SELECT 1;\n")
	if !strings.Contains(messages(vs), "migrate:up") {
		t.Errorf("expected missing-section violation, got:\n%s", messages(vs))
	}
}

func TestRepoMigrationsPass(t *testing.T) {
	entries, err := os.ReadDir("../../db/migrations")
	if err != nil {
		t.Skip("no db/migrations")
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		vs := LintFile(filepath.Join("../../db/migrations", e.Name()))
		if len(vs) != 0 {
			t.Errorf("%s:\n%s", e.Name(), messages(vs))
		}
	}
}

// Postgres allows leaving COLUMN out; the policy applies all the same.
func TestShorthandColumnStatementsFail(t *testing.T) {
	for _, stmt := range []string{
		"ALTER TABLE pages DROP title;",
		"ALTER TABLE pages DROP IF EXISTS title;",
		"ALTER TABLE pages ADD a int, DROP title;",
		"ALTER TABLE pages ALTER title TYPE varchar(10);",
		"ALTER TABLE pages ALTER title SET DATA TYPE varchar(10);",
	} {
		vs := lintOne(t, "-- migrate:up\n"+stmt+"\n-- migrate:down\n")
		if len(vs) != 1 {
			t.Errorf("%s: violations = %q, want one", stmt, messages(vs))
		}
	}
}

func TestOtherDropsPass(t *testing.T) {
	vs := lintOne(t, `-- migrate:up
ALTER TABLE pages DROP CONSTRAINT pages_title_chk;
ALTER TABLE pages ALTER COLUMN title DROP NOT NULL, ALTER icon DROP DEFAULT;
DROP INDEX pages_parent_idx;
-- migrate:down
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got:\n%s", messages(vs))
	}
}
