#!/bin/sh
# check-trailers.sh — validate the Task trailer on a commit range
# (docs/ai-workflow.md §3.2). POSIX sh.
#
# Usage: check-trailers.sh [range]   (default: HEAD~1..HEAD)
# Used by CI on every push; mirrors .githooks/commit-msg.
# AI-provenance trailers (AI-Model, AI-Tool, …) are optional and not checked.

set -eu

RANGE="${1:-HEAD~1..HEAD}"
rc=0

SHAS="$(git rev-list --reverse "$RANGE")" || {
  echo "check-trailers: cannot resolve range '$RANGE'" >&2
  exit 2
}

for sha in $SHAS; do
  # Merge commits carry no trailers of their own.
  parents="$(git rev-list --parents -n 1 "$sha" | wc -w)"
  [ "$parents" -le 2 ] || continue

  subject="$(git log -1 --format='%s' "$sha")"
  trailers="$(git log -1 --format='%(trailers:only,unfold)' "$sha")"

  has() { printf '%s\n' "$trailers" | grep -qi "^$1:"; }

  fail() {
    printf 'FAIL %s %s: %s\n' "$sha" "$subject" "$1" >&2
    rc=1
  }

  if ! has Task; then
    fail "missing 'Task:' trailer"
  fi
done

if [ "$rc" -eq 0 ]; then
  echo "check-trailers: OK ($RANGE)"
fi
exit "$rc"