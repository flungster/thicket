package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const schema = `CREATE TABLE public.jobs (
  id uuid,
  deleted_at timestamptz,
  job_kind_key text
);

CREATE TABLE public.ref_job_kind (
  key text PRIMARY KEY
);

CREATE TABLE public.schema_migrations (
  version bigint
);
`

func setup(t *testing.T, queries string) (map[string]bool, string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	std, err := StandardTables(write("schema.sql", schema))
	if err != nil {
		t.Fatal(err)
	}
	qpath := write(filepath.Join("internal", "job", "query.sql"), queries)
	_ = qpath
	return std, dir
}

func TestStandardTablesDetection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "schema.sql")
	if err := os.WriteFile(path, []byte(schema), 0o644); err != nil {
		t.Fatal(err)
	}
	std, err := StandardTables(path)
	if err != nil {
		t.Fatal(err)
	}
	if !std["jobs"] {
		t.Error("jobs should be a standard table")
	}
	if std["ref_job_kind"] || std["schema_migrations"] {
		t.Errorf("non-standard tables flagged: %v", std)
	}
}

func lint(t *testing.T, queries string) []string {
	t.Helper()
	std, dir := setup(t, queries)
	vs, err := LintDir(dir, std)
	if err != nil {
		t.Fatal(err)
	}
	return vs
}

func TestCleanQueryPasses(t *testing.T) {
	vs := lint(t, `-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1 AND deleted_at IS NULL;
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got %v", vs)
	}
}

func TestMissingDeletedAtFails(t *testing.T) {
	vs := lint(t, `-- name: ListJobs :many
SELECT * FROM jobs ORDER BY created_at;
`)
	if len(vs) != 1 || !strings.Contains(vs[0], "ListJobs") {
		t.Errorf("expected ListJobs violation, got %v", vs)
	}
}

func TestAllowDeletedAnnotationPasses(t *testing.T) {
	vs := lint(t, `-- name: CountAllJobs :one
-- allow-deleted: admin retention dashboard counts purged rows too
SELECT count(*) FROM jobs;
`)
	if len(vs) != 0 {
		t.Errorf("allow-deleted should silence, got %v", vs)
	}
}

func TestRefTableOnlyQueryPasses(t *testing.T) {
	vs := lint(t, `-- name: ListJobKinds :many
SELECT key, description FROM ref_job_kind ORDER BY key;
`)
	if len(vs) != 0 {
		t.Errorf("ref tables are not standard tables, got %v", vs)
	}
}

func TestOnlyViolatingQueriesReported(t *testing.T) {
	vs := lint(t, `-- name: GetJob :one
SELECT * FROM jobs WHERE id = $1 AND deleted_at IS NULL;

-- name: DeleteJob :exec
DELETE FROM jobs WHERE id = $1;
`)
	if len(vs) != 1 || !strings.Contains(vs[0], "DeleteJob") {
		t.Errorf("expected only DeleteJob violation, got %v", vs)
	}
}

// A plain INSERT needs no deleted_at filter (database.md §11.1 covers reads
// and updates).
func TestInsertExemptFromFilter(t *testing.T) {
	vs := lint(t, `-- name: CreateJob :one
INSERT INTO jobs (job_kind_key) VALUES ($1) RETURNING id;
`)
	if len(vs) != 0 {
		t.Errorf("plain insert should pass, got %v", vs)
	}
}

func TestInsertWithSelectNotExempt(t *testing.T) {
	vs := lint(t, `-- name: InsertFromJobs :exec
INSERT INTO jobs (job_kind_key) SELECT job_kind_key FROM ref_job_kind;
`)
	if len(vs) != 1 || !strings.Contains(vs[0], "InsertFromJobs") {
		t.Errorf("insert...select should be linted, got %v", vs)
	}
}

// Each standard table needs its own filter (standards §1.2).
func TestUnfilteredJoinFails(t *testing.T) {
	for name, q := range map[string]string{
		"join":     "SELECT * FROM jobs j JOIN jobs k ON k.id = j.id WHERE j.deleted_at IS NULL;",
		"subquery": "SELECT * FROM jobs WHERE deleted_at IS NULL AND id IN (SELECT id FROM jobs);",
		"mixed":    "SELECT * FROM jobs a JOIN jobs ON jobs.id = a.id WHERE jobs.deleted_at IS NULL;",
	} {
		if vs := lint(t, "-- name: Q :many\n"+q+"\n"); len(vs) != 1 {
			t.Errorf("%s: violations = %v, want one", name, vs)
		}
	}
}

func TestEveryTableFilteredPasses(t *testing.T) {
	vs := lint(t, `-- name: Q :many
SELECT * FROM jobs AS j
LEFT JOIN jobs k ON k.id = j.id AND k.deleted_at IS NULL
WHERE j.deleted_at IS NULL
  AND EXISTS (SELECT 1 FROM jobs WHERE deleted_at IS NULL)
FOR UPDATE SKIP LOCKED;
`)
	if len(vs) != 0 {
		t.Errorf("expected no violations, got %v", vs)
	}
}
