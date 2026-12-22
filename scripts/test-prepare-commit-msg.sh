#!/bin/sh
# test-prepare-commit-msg.sh — checks .githooks/prepare-commit-msg against
# docs/ai-workflow.md §3.1–3.2 with a fixed config. POSIX sh.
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

# The repo does not track which model wrote a change (Q-013), so the hook
# fills AI-Tool only and never invents an AI-Model from thicket.ai.model.
check "fills AI-Tool only" \
  'x\n\nTask: none\n' \
  'AI-Tool: opencode'
check "does not resolve the alias into a model" \
  'x\n\nTask: none\nAI-Model: more-brain\n' \
  'AI-Model: more-brain|AI-Tool: opencode'
check "keeps an explicit AI-Tool" \
  'x\n\nTask: none\nAI-Tool: claude-code\n' \
  'AI-Tool: claude-code'

exit "$rc"
