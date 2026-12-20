#!/usr/bin/env bash
# ai-provenance-report.sh [range] — Markdown report of commits by model.
#
# Usage: scripts/ai-provenance-report.sh [range]     e.g. m1-done..HEAD, v1.0.0..HEAD, HEAD~20
# Output: per-commit table + totals per model (commits, files changed, insertions, deletions).
# Run for each release and paste into the release notes (docs/ai-workflow.md §3.2).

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

echo "# AI provenance report"
echo
echo "Range: \`$RANGE\` ($COUNT commits, generated $(date -u +%Y-%m-%dT%H:%M:%SZ))"
echo

# One line per commit: sha <US> AI-Model(s) <US> alias <US> task <US> files <US> insertions <US> deletions
LOG_FMT='%H%x1f%(trailers:key=AI-Model,valueonly,separator=%x2C)%x1f%(trailers:key=AI-Model-Alias,valueonly)%x1f%(trailers:key=Task,valueonly,separator=%x2C)'
: > "$TMP"
git log --no-merges --format="$LOG_FMT" "$RANGE" | while IFS=$'\x1f' read -r sha models alias task; do
  [ -n "$sha" ] || continue
  git show --numstat --format= "$sha" | awk -v sha="$sha" -v models="${models:-(missing)}" -v alias="${alias:--}" -v task="${task:--}" '
    { files++; ins += $1; del += $2 }
    END { printf "%s\x1f%s\x1f%s\x1f%s\x1f%d\x1f%d\x1f%d\n", sha, models, alias, task, files, ins+0, del+0 }' >> "$TMP"
done

echo "## Commits"
echo
echo "| Commit | Task | Model | Alias | Files | +/− |"
echo "|---|---|---|---|---:|---|"
awk -F'\x1f' '{ m=$2; gsub(/,/, ", ", m);
  printf "| `%.7s` | %s | %s | %s | %s | +%s/−%s |\n", $1, $4, m, $3, $5, $6, $7 }' "$TMP"

echo
echo "## Totals by model"
echo
echo "| Model | Alias | Commits | Files changed | Insertions | Deletions |"
echo "|---|---|---:|---:|---:|---:|"
awk -F'\x1f' '{
    k=$2 "\x1f" $3;
    if (!(k in seen)) { seen[k]=1; order[++n]=k; m[k]=$2; alias[k]=$3 }
    c[k]++; f[k]+=$5; ins[k]+=$6; del[k]+=$7;
  } END {
    for (i=1; i<=n; i++) { k=order[i];
      printf "| %s | %s | %d | %d | +%d | −%d |\n", m[k], alias[k], c[k], f[k], ins[k], del[k] }
  }' "$TMP"

echo
echo "_\`(missing)\` means the commit has no \`AI-Model:\` trailer; see docs/ai-workflow.md §3._"
