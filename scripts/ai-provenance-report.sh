#!/usr/bin/env bash
# ai-provenance-report.sh [range] — Markdown report of commits by task.
#
# Usage: scripts/ai-provenance-report.sh [range]     e.g. m1-done..HEAD, v1.0.0..HEAD, HEAD~20
# Output: per-commit table + totals per task (commits, files changed, insertions, deletions).
# Run for each release and paste into the release notes (docs/ai-workflow.md §3.2).
# The repo does not track which model wrote a change, so nothing groups by model.

set -euo pipefail

RANGE="${1:-HEAD}"
cd "$(git rev-parse --show-toplevel)"

if ! git rev-list --quiet -1 "$RANGE" 2>/dev/null; then
  echo "not a valid revision or range: $RANGE" >&2
  exit 2
fi

COUNT="$(git rev-list --count --no-merges "$RANGE")"
if [ "$COUNT" -eq 0 ]; then
  echo "No commits in range \`$RANGE\`."
  exit 0
fi

TMP="$(mktemp "${TMPDIR:-/tmp}/thicket-provenance.XXXXXX")"
trap 'rm -f "$TMP"' EXIT

echo "# Commit report"
echo
echo "Range: \`$RANGE\` ($COUNT commits, generated $(date -u +%Y-%m-%dT%H:%M:%SZ))"
echo

# One line per commit: sha <US> task <US> files <US> insertions <US> deletions
LOG_FMT='%H%x1f%(trailers:key=Task,valueonly,separator=%x2C)'
: > "$TMP"
git log --no-merges --format="$LOG_FMT" "$RANGE" | while IFS=$'\x1f' read -r sha task; do
  [ -n "$sha" ] || continue
  git show --numstat --format= "$sha" | awk -v sha="$sha" -v task="${task:-none}" '
    { files++; ins += $1; del += $2 }
    END { printf "%s\x1f%s\x1f%d\x1f%d\x1f%d\n", sha, task, files, ins+0, del+0 }' >> "$TMP"
done

echo "## Commits"
echo
echo "| Commit | Task | Files | +/- |"
echo "|---|---|---:|---:|"
awk -F'\x1f' '{ printf "| \`%.7s\` | %s | %s | +%s/-%s |\n", $1, $2, $3, $4, $5 }' "$TMP"

echo
echo "## Totals by task"
echo
echo "| Task | Commits | Files changed | Insertions | Deletions |"
echo "|---|---:|---:|---:|---:|"
awk -F'\x1f' '{
    if (!($2 in seen)) { seen[$2]=1; order[++n]=$2 }
    c[$2]++; f[$2]+=$3; ins[$2]+=$4; del[$2]+=$5;
  } END {
    for (i = 1; i <= n; i++) { t = order[i];
      printf "| %s | %d | %d | +%d | -%d |\n", t, c[t], f[t], ins[t], del[t] }
  }' "$TMP"

echo
echo "_\`none\` means the commit carries \`Task: none\`; see docs/ai-workflow.md §3._"
