#!/bin/sh
# test-prepare-commit-msg.sh — checks .githooks/prepare-commit-msg against
# docs/ai-workflow.md §3.1a with a fixed config. POSIX sh.
set -eu

HOOK="$(cd "$(dirname "$0")/.." && pwd)/.githooks/prepare-commit-msg"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/thicket-hooktest.XXXXXX")"
trap 'rm -rf "$WORK"' EXIT

git init -q "$WORK/repo"
cd "$WORK/repo"
git config thicket.ai.alias more-brain
git config thicket.ai.model example/configured-model
git config thicket.ai.tool opencode

rc=0
# check <name> <message> <expected AI-* lines, '|'-separated>
check() {
  printf '%b' "$2" > msg
  sh "$HOOK" msg message
  got="$(grep '^AI-' msg | paste -sd '|' -)"
  if [ "$got" = "$3" ]; then
    echo "ok   $1"
  else
    echo "FAIL $1: got '$got', want '$3'" >&2
    rc=1
  fi
}

check "fills missing trailers" \
  'x\n\nTask: none\n' \
  'AI-Model: example/configured-model|AI-Model-Alias: more-brain|AI-Tool: opencode'
check "resolves the alias" \
  'x\n\nTask: none\nAI-Model: more-brain\n' \
  'AI-Model: example/configured-model|AI-Model-Alias: more-brain|AI-Tool: opencode'
check "leaves an explicit model alone" \
  'x\n\nTask: none\nAI-Model: anthropic/claude-opus-5-5\nAI-Tool: opencode\n' \
  'AI-Model: anthropic/claude-opus-5-5|AI-Tool: opencode'
check "keeps AI-Model: none" \
  'x\n\nTask: none\nAI-Model: none\n' \
  'AI-Model: none|AI-Tool: opencode'

exit "$rc"
