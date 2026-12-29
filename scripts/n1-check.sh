#!/usr/bin/env bash
# n1-check.sh — N-1 compatibility check (M7-T05, S§3.1, S§3.5).
#
# The newest non-prerelease release tag's integration tests must still pass
# with HEAD's db/migrations copied over that tag's: rollback means running the
# previous image against the new schema, and the schema only ever moves
# forward. Needs: git, go, docker (testcontainers).
#   make n1-check
set -euo pipefail

REPO=$(git rev-parse --show-toplevel)
cd "$REPO"

TAG=$(git tag --list 'v[0-9]*' | grep -v -- '-' | sort -V | tail -1)
if [ -z "$TAG" ]; then
  echo "no release tag found; nothing to check" >&2
  exit 1
fi
echo "==> N-1 check: $TAG's integration tests on HEAD's migrations"

TMP=$(mktemp -d)
cleanup() {
  git worktree remove --force "$TMP/repo" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT

git worktree add --detach "$TMP/repo" "$TAG" >/dev/null

# HEAD's migrations replace the tag's own.
rm -rf "$TMP/repo/db/migrations"
cp -R db/migrations "$TMP/repo/db/migrations"
echo "==> migrations: HEAD ($(ls db/migrations | wc -l | tr -d ' ') files) over $TAG ($(git ls-tree "$TAG" db/migrations | wc -l | tr -d ' ') files)"

cd "$TMP/repo/apps/api"
go test -tags integration -count=1 ./...