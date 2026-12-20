#!/usr/bin/env bash
# lint-migrations.sh [dir] — migration lint (engineering-standards.md §3.5 rule 3).
#
# Default dir: db/migrations (files named YYYYMMDDHHMMSS_<verb>_<object>.sql).
# Only the "-- migrate:up" section is checked for destructive statements; down
# sections exist for local development only (standards §3.4).
#
# Rejects, unless the file carries a reviewed "-- contract:" annotation:
#   - DROP / TRUNCATE statements
#   - RENAME of tables or columns
#   - ALTER COLUMN ... TYPE
#   - UPDATE / DELETE on ref_* tables, or ON CONFLICT ... DO UPDATE (reference key changes)
#   - NOT NULL that is not preceded (in this or an earlier migration) by
#     a CHECK (<col> IS NOT NULL)
# Also checks: file naming, presence of "-- migrate:up" and "-- migrate:down".
# Exits 1 on any violation.

set -euo pipefail
ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
cd "$ROOT"

DIR="${1:-db/migrations}"
if [ ! -d "$DIR" ]; then
  echo "no migrations directory ($DIR), nothing to lint"
  exit 0
fi

fail=0
err() { echo "ERROR: $1" >&2; fail=1; }

# up_section <file>: up section only (cut at "-- migrate:down" BEFORE comments
# are stripped, or the marker would be gone), comments removed, lower-cased.
up_section() {
  awk '/^-- migrate:down/{exit} {print}' "$1" \
    | sed -E 's/--.*$//' | sed '/^[[:space:]]*$/d' | tr 'A-Z' 'a-z'
}

# check_cols <file>: columns guarded by "CHECK (<col> IS NOT NULL)".
check_cols() {
  up_section "$1" \
    | grep -oE 'check[[:space:]]*\([[:space:]]*[a-z_]+[[:space:]]+is[[:space:]]+not[[:space:]]+null' \
    | sed -E 's/.*\([[:space:]]*([a-z_]+).*/\1/' || true
}

for f in "$DIR"/*.sql; do
  [ -f "$f" ] || continue
  name="$(basename "$f")"

  case "$name" in
    [0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]_*.sql) ;;
    *) err "$name: name must be YYYYMMDDHHMMSS_<verb>_<object>.sql" ;;
  esac

  grep -q -- '-- migrate:up' "$f" || err "$name: missing '-- migrate:up' section"
  grep -q -- '-- migrate:down' "$f" || err "$name: missing '-- migrate:down' section"

  body="$(up_section "$f")"
  [ -n "$body" ] || continue

  # Reviewed contract migration: annotated by the implementer, signed off in review.
  if grep -qi -- '-- contract:' "$f"; then
    echo "  $name: '-- contract:' annotation present, destructive checks skipped (reviewed)"
    continue
  fi

  forbidden() {
    local hits
    hits="$(printf '%s\n' "$body" | grep -n -E "$1" || true)"
    if [ -n "$hits" ]; then
      printf '%s\n' "$hits" | sed "s|^|  $name: |"
      err "$name: $2 (engineering-standards.md §3.3; '-- contract:' only after review)"
    fi
  }
  forbidden '\b(drop|truncate)\b' 'DROP/TRUNCATE statement'
  # RENAME as a statement keyword, not the word inside string literals/seed text.
  forbidden '(^|[;[:space:]])(alter[[:space:]]+(table|index|sequence|view)[[:space:]]+[a-z0-9_."]+[[:space:]]+rename|rename[[:space:]]+(to|column|table))' 'RENAME statement'
  forbidden 'delete[[:space:]]+from[[:space:]]+ref_' 'DELETE FROM ref_ statement'
  forbidden 'alter[[:space:]]+column[[:space:]]+[a-z_]+[[:space:]]+type' 'column type change'
  if printf '%s\n' "$body" | grep -q -E '\bref_[a-z_]+'; then
    forbidden '(update|delete[[:space:]]+from)[[:space:]]+ref_' 'reference key change'
    forbidden 'on[[:space:]]+conflict[^;]*do[[:space:]]+update' 'ON CONFLICT DO UPDATE on a reference table'
  fi

  # NOT NULL requires the check-constraint pattern from an earlier migration.
  if printf '%s\n' "$body" | grep -qE 'set[[:space:]]+not[[:space:]]+null|not[[:space:]]+null'; then
    checked=""
    for g in "$DIR"/*.sql; do
      [ -f "$g" ] || continue
      [ "$g" \< "$f" ] || [ "$g" = "$f" ] || continue
      checked="$checked
$(check_cols "$g")"
    done
    checked="$(printf '%s\n' "$checked" | sed '/^$/d' | sort -u)"
    targets="$(printf '%s\n' "$body" | grep -oE 'alter[[:space:]]+column[[:space:]]+[a-z_]+[[:space:]]+set[[:space:]]+not[[:space:]]+null|add[[:space:]]+column[[:space:]]+[a-z_]+[[:space:]]+[a-z()0-9, ]+not[[:space:]]+null' || true)"
    for c in $(printf '%s\n' "$targets" | sed -E 's/.*column[[:space:]]+([a-z_]+).*/\1/' | sed '/^$/d' | sort -u); do
      printf '%s\n' "$checked" | grep -qx "$c" || \
        err "$name: NOT NULL on column \`$c\` without a CHECK ($c IS NOT NULL) added in an earlier migration"
    done
  fi
done

if [ "$fail" -eq 0 ]; then
  echo "migration lint: OK"
fi
exit "$fail"
