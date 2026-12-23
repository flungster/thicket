// Command query-lint enforces the soft-delete query rule
// (engineering-standards.md §1.2 / AGENTS.md golden rule 3): every sqlc query
// in apps/api/internal/**/query.sql must filter each standard table it reads or
// updates (one with a deleted_at column per db/schema.sql) by "deleted_at IS
// NULL", or carry a "-- allow-deleted:" annotation.
//
// Usage: query-lint [-schema db/schema.sql] [dir ...]
// Default dir: apps/api/internal. Exits 1 on any violation.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func main() {
	schema := flag.String("schema", "db/schema.sql", "schema dump defining standard tables")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: query-lint [-schema db/schema.sql] [dir ...]")
		flag.PrintDefaults()
	}
	flag.Parse()

	dirs := flag.Args()
	if len(dirs) == 0 {
		dirs = []string{"apps/api/internal"}
	}

	stdTables, err := StandardTables(*schema)
	if err != nil {
		fmt.Fprintln(os.Stderr, "query-lint:", err)
		os.Exit(2)
	}

	fail := 0
	for _, dir := range dirs {
		violations, err := LintDir(dir, stdTables)
		if err != nil {
			fmt.Fprintln(os.Stderr, "query-lint:", err)
			os.Exit(2)
		}
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, "ERROR:", v)
			fail = 1
		}
	}
	if fail == 0 {
		fmt.Println("query-lint: OK")
	}
	os.Exit(fail)
}

// StandardTables returns the set of tables in the schema dump that have a
// deleted_at column. Ref tables and dbmate's schema_migrations never do.
func StandardTables(schemaPath string) (map[string]bool, error) {
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		return nil, err
	}
	tables := map[string]bool{}
	for _, m := range reTable.FindAllStringSubmatch(string(data), -1) {
		name := strings.TrimPrefix(strings.Trim(m[1], `"`), "public.")
		if regexp.MustCompile(`(?m)^\s+deleted_at\s`).MatchString(m[2]) {
			tables[name] = true
		}
	}
	return tables, nil
}

var reTable = regexp.MustCompile(`(?is)CREATE TABLE (?:IF NOT EXISTS )?(?:public\.)?([a-z0-9_"]+) \((.*?)\n\);`)

// LintDir walks dir for query.sql files and returns violations.
func LintDir(dir string, stdTables map[string]bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != "query.sql" {
			return nil
		}
		out = append(out, LintFile(path, stdTables)...)
		return nil
	})
	return out, err
}

var (
	reName = regexp.MustCompile(`(?m)^-- name:\s*(\S+)`)
	// reFirstKw matches the first SQL keyword of a statement block.
	reFirstKw = regexp.MustCompile(`(?i)\b(insert|update|delete|select|with)\b`)
)

// isPureInsert reports whether the statement is a plain INSERT with no
// SELECT/UPDATE/DELETE anywhere (e.g. a CTE or a subquery would not be).
// Word boundaries matter: a column named updated_by must not read as an
// UPDATE.
var reMutation = regexp.MustCompile(`(?i)\b(select|update|delete)\b`)

func isPureInsert(lower string) bool {
	m := reFirstKw.FindStringSubmatchIndex(lower)
	if m == nil || lower[m[2]:m[3]] != "insert" {
		return false
	}
	rest := strings.ToLower(lower[m[1]:])
	return !reMutation.MatchString(rest)
}

// LintFile checks one query.sql file and returns violations.
func LintFile(path string, stdTables map[string]bool) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return []string{path + ": " + err.Error()}
	}
	var out []string
	text := string(data)

	// Split into blocks: everything from one "-- name:" comment to the next.
	// A file without "-- name:" comments is treated as one block.
	type block struct {
		name string
		text string
	}
	var blocks []block
	positions := reName.FindAllStringIndex(text, -1)
	for i, p := range positions {
		end := len(text)
		if i+1 < len(positions) {
			end = positions[i+1][0]
		}
		blocks = append(blocks, block{
			name: reName.FindStringSubmatch(text[p[0]:])[1],
			text: text[p[0]:end],
		})
	}
	if len(blocks) == 0 {
		blocks = []block{{name: "(file)", text: text}}
	}

	for _, b := range blocks {
		// SQL only, comments dropped, for table references.
		sql := stripComments(b.text)
		lower := strings.ToLower(sql)
		// The rule (database.md §11.1) covers SELECT and UPDATE: live reads
		// and updates must filter deleted_at. Pure INSERT statements write to
		// the table and need no filter. DELETE is not exempt: it only appears
		// in retention-purge code and must still be annotated or filtered.
		if isPureInsert(lower) {
			continue
		}
		if strings.Contains(strings.ToLower(b.text), "-- allow-deleted:") {
			continue
		}
		hits := unfiltered(lower, stdTables)
		if len(hits) == 0 {
			continue
		}
		out = append(out, fmt.Sprintf("%s: query %q references %s without \"deleted_at IS NULL\" (add \"-- allow-deleted: <reason>\" if intended; standards §1.2)",
			path, b.name, strings.Join(hits, ", ")))
	}
	return out
}

var (
	reRef    = regexp.MustCompile(`\b(?:from|join|update)\s+(?:public\.)?([a-z0-9_]+)`)
	reInto   = regexp.MustCompile(`\binto\s+(?:public\.)?([a-z0-9_]+)`)
	reFilter = regexp.MustCompile(`\bdeleted_at\s+is\s+null\b`)
	// reAlias matches what follows a table name, if it names an alias.
	reAlias  = regexp.MustCompile(`^\s+(?:as\s+)?([a-z_][a-z0-9_]*)`)
	reBare   = regexp.MustCompile(`(^|[^.a-z0-9_])deleted_at\s+is\s+null\b`)
	keywords = map[string]bool{
		"as": true, "cross": true, "for": true, "full": true, "group": true, "having": true,
		"inner": true, "join": true, "left": true, "limit": true, "natural": true, "offset": true,
		"on": true, "order": true, "returning": true, "right": true, "set": true, "union": true,
		"using": true, "where": true, "window": true,
	}
)

// unfiltered returns the standard tables of a statement that lack their own
// filter. An aliased table needs "alias.deleted_at IS NULL"; each unaliased
// one needs an unqualified (or table-qualified) filter of its own.
func unfiltered(sql string, stdTables map[string]bool) []string {
	var hits []string
	bare := len(reBare.FindAllString(sql, -1))
	for _, m := range reRef.FindAllStringSubmatchIndex(sql, -1) {
		table := sql[m[2]:m[3]]
		if !stdTables[table] {
			continue
		}
		alias := ""
		if a := reAlias.FindStringSubmatch(sql[m[1]:]); a != nil && !keywords[a[1]] {
			alias = a[1]
		}
		name := alias
		if name == "" {
			name = table
		}
		if regexp.MustCompile(`\b` + name + `\.deleted_at\s+is\s+null\b`).MatchString(sql) {
			continue
		}
		if alias == "" && bare > 0 {
			bare--
			continue
		}
		hits = append(hits, table)
	}
	// An INSERT fed by a query needs a filter somewhere (the target itself
	// takes none).
	if m := reInto.FindStringSubmatch(sql); m != nil && stdTables[m[1]] && !reFilter.MatchString(sql) {
		hits = append(hits, m[1])
	}
	return hits
}

func stripComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "--") {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}
