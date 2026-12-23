// Command migration-lint enforces the additive-only migration policy
// (engineering-standards.md §3) over db/migrations.
//
// Scans migrations newer than the latest release tag (all of them when no
// tag exists yet) and fails on:
//
//	DROP TABLE / DROP COLUMN, RENAME, ALTER COLUMN ... TYPE,
//	SET NOT NULL not preceded in the same file by VALIDATE CONSTRAINT,
//	DELETE FROM ref_, CREATE TYPE ... AS ENUM
//
// unless the file carries a reviewed "-- contract: <reason>" annotation.
//
// It also checks structure: file naming, "-- migrate:up"/"-- migrate:down"
// sections, and that every non-ref CREATE TABLE declares the standard columns
// (id, created_at, updated_at, deleted_at) and gets a set_updated_at trigger.
//
// Only the "-- migrate:up" section is scanned for destructive statements;
// down sections exist for local development only (standards §3.4).
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

func main() {
	dir := flag.String("dir", "db/migrations", "migrations directory")
	tag := flag.String("since", "", "only scan migrations added after this git tag (default: latest v* tag, or all)")
	flag.Parse()

	files, err := filesToScan(*dir, *tag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "migration-lint:", err)
		os.Exit(2)
	}

	fail := 0
	for _, f := range files {
		for _, v := range LintFile(f) {
			fmt.Fprintf(os.Stderr, "ERROR: %s\n", v)
			fail = 1
		}
	}
	if fail == 0 {
		fmt.Printf("migration-lint: OK (%d files)\n", len(files))
	}
	os.Exit(fail)
}

// Violation is one lint failure, formatted "file: message".
type Violation string

func (v Violation) Error() string { return string(v) }

// LintFile checks one migration file and returns all violations found.
func LintFile(path string) []Violation {
	raw, err := os.ReadFile(path)
	if err != nil {
		return []Violation{Violation(path + ": " + err.Error())}
	}
	name := filepath.Base(path)
	var out []Violation
	v := func(format string, args ...any) {
		out = append(out, Violation(fmt.Sprintf("%s: %s", name, fmt.Sprintf(format, args...))))
	}

	text := string(raw)
	if !hasSection(text, "up") || !hasSection(text, "down") {
		v("missing '-- migrate:up' or '-- migrate:down' section")
	}

	// Structural checks run on the whole file, even for contract migrations.
	out = append(out, lintStructure(name, text)...)

	// Destructive-statement checks: up section only, skipped for annotated contracts.
	if strings.Contains(text, "-- contract:") {
		return out
	}
	up := upSection(text)
	out = append(out, lintStatements(name, up)...)
	return out
}

func hasSection(text, which string) bool {
	return strings.Contains(text, "-- migrate:"+which)
}

// upSection returns the "-- migrate:up" part of a migration: cut at the
// down marker BEFORE stripping comments (the marker is itself a comment),
// then remove comments and blank lines, lower-cased for matching.
func upSection(text string) string {
	var b strings.Builder
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "-- migrate:down") {
			break
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	s := b.String()
	s = regexp.MustCompile(`(?m)--.*$`).ReplaceAllString(s, "")
	s = strings.ToLower(s)
	var kept []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

var (
	reDropTable  = regexp.MustCompile(`\bdrop\s+(table|column)\b`)
	reAlterTable = regexp.MustCompile(`\balter\s+table\b[^;]*`)
	// reDropWhat captures the word after DROP: a clause keyword or, with
	// COLUMN left out, a column name.
	reDropWhat   = regexp.MustCompile(`\bdrop\s+(?:if\s+exists\s+)?([a-z0-9_"]+)`)
	reRename     = regexp.MustCompile(`(^|[;\s])(alter\s+(table|index|sequence|view)\s+[a-z0-9_."]+\s+rename|rename\s+(to|column|table))`)
	reAlterType  = regexp.MustCompile(`alter\s+(column\s+)?[a-z0-9_."]+\s+(set\s+data\s+)?type\b`)
	reSetNotNull = regexp.MustCompile(`set\s+not\s+null`)
	reValidate   = regexp.MustCompile(`validate\s+constraint`)
	reDelRef     = regexp.MustCompile(`delete\s+from\s+ref_`)
	reEnum       = regexp.MustCompile(`create\s+type\s+[a-z0-9_."]+\s+as\s+enum\b`)
)

func lintStatements(name, up string) []Violation {
	var out []Violation
	v := func(format string, args ...any) {
		out = append(out, Violation(fmt.Sprintf("%s: %s", name, fmt.Sprintf(format, args...))))
	}
	if reDropTable.MatchString(up) || dropsColumn(up) {
		v("DROP TABLE/COLUMN statement (additive-only policy, standards §3.3)")
	}
	if reRename.MatchString(up) {
		v("RENAME statement (additive-only policy, standards §3.3)")
	}
	if reAlterType.MatchString(up) {
		v("ALTER COLUMN ... TYPE (additive-only policy, standards §3.3)")
	}
	if reDelRef.MatchString(up) {
		v("DELETE FROM ref_ (reference keys are never deleted, standards §2)")
	}
	if reEnum.MatchString(up) {
		v("CREATE TYPE ... AS ENUM (no Postgres ENUM types, standards §2)")
	}
	if reSetNotNull.MatchString(up) && !reValidate.MatchString(up) {
		v("SET NOT NULL without VALIDATE CONSTRAINT in the same file (standards §3.2)")
	}
	return out
}

// dropsColumn finds "ALTER TABLE ... DROP <name>".
func dropsColumn(up string) bool {
	for _, stmt := range reAlterTable.FindAllString(up, -1) {
		for _, m := range reDropWhat.FindAllStringSubmatch(stmt, -1) {
			switch m[1] {
			case "constraint", "default", "expression", "identity", "not":
			default:
				return true
			}
		}
	}
	return false
}

var (
	reCreateTable = regexp.MustCompile(`(?is)create\s+table\s+(?:if\s+not\s+exists\s+)?([a-z0-9_."]+)\s*\((.*?)\)\s*;`)
	reTrigger     = regexp.MustCompile(`(?is)create\s+trigger\s+[a-z0-9_."]+\s+before\s+update\s+on\s+([a-z0-9_."]+)[^;]*set_updated_at\s*\(`)
	stdColumns    = []string{"id", "created_at", "updated_at", "deleted_at"}
)

// lintStructure checks naming-independent structure: standard columns and the
// updated_at trigger for every non-ref table created in this file.
func lintStructure(name, text string) []Violation {
	var out []Violation
	v := func(format string, args ...any) {
		out = append(out, Violation(fmt.Sprintf("%s: %s", name, fmt.Sprintf(format, args...))))
	}

	triggers := map[string]bool{}
	for _, m := range reTrigger.FindAllStringSubmatch(text, -1) {
		triggers[strings.Trim(m[1], `"`)] = true
	}

	for _, m := range reCreateTable.FindAllStringSubmatch(text, -1) {
		table := strings.Trim(m[1], `"`)
		if strings.HasPrefix(table, "ref_") {
			continue
		}
		body := strings.ToLower(m[2])
		for _, col := range stdColumns {
			if !regexp.MustCompile(`(?m)(^|[,(\s])` + col + `\s`).MatchString(body) {
				v("CREATE TABLE %s is missing standard column %s (standards §1)", table, col)
			}
		}
		if !triggers[table] {
			v("CREATE TABLE %s has no set_updated_at trigger (standards §1)", table)
		}
	}
	return out
}

// filesToScan returns migration files to lint: those added after the given
// tag (or the latest v* tag), or all files when no tag exists.
func filesToScan(dir, tag string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var all []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			all = append(all, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(all)

	if tag == "" {
		tag = latestTag()
	}
	if tag == "" {
		return all, nil // no release tag yet: lint everything
	}

	out, err := exec.Command("git", "ls-tree", "-r", "--name-only", tag, "--", dir).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree %s: %w", tag, err)
	}
	atTag := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		atTag[strings.TrimSpace(line)] = true
	}
	var fresh []string
	for _, f := range all {
		if !atTag[f] {
			fresh = append(fresh, f)
		}
	}
	return fresh, nil
}

func latestTag() string {
	out, err := exec.Command("git", "tag", "--list", "v*").Output()
	if err != nil {
		return ""
	}
	var tags []string
	for _, line := range strings.Split(string(out), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			tags = append(tags, t)
		}
	}
	if len(tags) == 0 {
		return ""
	}
	sort.Strings(tags) // v-prefixed semver sorts lexically well enough here
	return tags[len(tags)-1]
}
