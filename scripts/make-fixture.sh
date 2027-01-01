#!/usr/bin/env bash
# make-fixture.sh <tag> — build the upgrade fixture of one release (M7-T05, S§3.5).
#
# From a git worktree of the tag it builds that release's api, starts it on an
# empty Postgres 18 (auto-migrate), seeds it through its HTTP API with
# invented data only — two users, two spaces, nested pages, tags, a link, an
# attachment, a collection with a schema, a view and rows, a revision and a
# share — and dumps the database to db/fixtures/<tag>.sql.gz. The dump comes
# from the postgres container itself, so the runner's pg_dump does not matter.
#
# Needs: docker, go, curl, jq.
#   make fixture TAG=v0.6.0
set -euo pipefail

TAG="${1:?usage: make-fixture.sh <tag>   (make fixture TAG=v0.6.0)}"
REPO=$(git rev-parse --show-toplevel)
OUT="$REPO/db/fixtures/$TAG.sql.gz"
DB_PORT="${FIXTURE_DB_PORT:-55432}"
API_PORT="${FIXTURE_API_PORT:-18080}"
IMAGE="${POSTGRES_IMAGE:-postgres:18.7}"
NAME="thicket-fixture-${TAG//[^A-Za-z0-9_]/_}"
BASE_URL="http://127.0.0.1:$API_PORT"
API="$BASE_URL/api/v1"

TMP=$(mktemp -d)
API_PID=""
cleanup() {
  if [ -n "$API_PID" ]; then kill "$API_PID" 2>/dev/null || true; fi
  docker rm -f -v "$NAME" >/dev/null 2>&1 || true
  git worktree remove --force "$TMP/repo" >/dev/null 2>&1 || true
  rm -rf "$TMP"
}
trap cleanup EXIT

echo "==> worktree of $TAG"
git worktree add --detach "$TMP/repo" "$TAG" >/dev/null

echo "==> postgres ($IMAGE) on 127.0.0.1:$DB_PORT"
docker run -d --name "$NAME" \
  -e POSTGRES_USER=thicket -e POSTGRES_PASSWORD=thicket -e POSTGRES_DB=thicket \
  -p "127.0.0.1:$DB_PORT:5432" "$IMAGE" >/dev/null
# Over TCP: the temporary server of the first start listens on the socket only,
# and it goes away again before the real one is up.
for _ in $(seq 60); do
  docker exec "$NAME" pg_isready -h 127.0.0.1 -U thicket >/dev/null 2>&1 && break
  sleep 1
done
docker exec "$NAME" pg_isready -h 127.0.0.1 -U thicket >/dev/null 2>&1 || { echo "postgres did not come up" >&2; exit 1; }

echo "==> build the api at $TAG"
( cd "$TMP/repo/apps/api" && go build -o "$TMP/thicket-api" ./cmd/thicket-api )

echo "==> start it on the empty database (auto-migrate)"
# Run from $TMP: the api's dbmate auto-dumps ./db/schema.sql into its cwd,
# which must not be the checkout. exec keeps $! the api's own PID so the
# cleanup trap can stop it.
(
  cd "$TMP" &&
    exec env \
      DATABASE_URL="postgres://thicket:thicket@127.0.0.1:$DB_PORT/thicket?sslmode=disable" \
      THICKET_DATA_DIR="$TMP/data" \
      THICKET_LISTEN="127.0.0.1:$API_PORT" \
      THICKET_BASE_URL="$BASE_URL" \
      THICKET_LOG_LEVEL=warn \
      THICKET_UPDATE_CHECK=false \
      "$TMP/thicket-api" serve >"$TMP/api.log" 2>&1
) &
API_PID=$!
for _ in $(seq 60); do
  curl -sf "$BASE_URL/readyz" >/dev/null 2>&1 && break
  sleep 1
done
curl -sf "$BASE_URL/readyz" >/dev/null 2>&1 || { echo "api did not come up:" >&2; cat "$TMP/api.log" >&2; exit 1; }

# --- the seed ------------------------------------------------------------

JAR_A="$TMP/cookies-a"; JAR_B="$TMP/cookies-b"
: >"$JAR_A"; : >"$JAR_B"

# api METHOD PATH [JSON-BODY] [JAR] [HEADER] — fails the run on a non-2xx and
# prints the response body. HEADER is one extra curl header, e.g. 'If-Match: 7'.
api() {
  local method=$1 path=$2 body=${3:-} jar=${4:-$JAR_A} header=${5:-}
  local args=(-sS -o "$TMP/body" -w '%{http_code}' -X "$method" -b "$jar" -c "$jar")
  if [ -n "$body" ]; then args+=(-H 'Content-Type: application/json' --data "$body"); fi
  if [ -n "$header" ]; then args+=(-H "$header"); fi
  local status
  status=$(curl "${args[@]}" "$API$path")
  if [ "$status" -lt 200 ] || [ "$status" -ge 300 ]; then
    echo "FAIL: $method $path -> HTTP $status" >&2
    cat "$TMP/body" >&2; echo >&2
    exit 1
  fi
  cat "$TMP/body"
}

# etag PATH [JAR] — the ETag header of a GET.
etag() {
  local jar=${2:-$JAR_A}
  curl -sS -b "$jar" -c "$jar" -D "$TMP/headers" -o /dev/null "$API$1"
  sed -n 's/^[Ee][Tt]ag:[[:space:]]*//p' "$TMP/headers" | tr -d '\r'
}

echo "==> seed: setup, spaces, second user"
api POST /setup '{"workspaceName":"Fixture Workspace","email":"admin@example.com","username":"admin","displayName":"Fixture Admin","password":"fixture-admin-pass"}' >/dev/null
SPACE_A=$(api POST /spaces '{"name":"Homelab Notes"}' | jq -r .id)
SPACE_B=$(api POST /spaces '{"name":"Reading List"}' | jq -r .id)
INVITE_URL=$(api POST /invites '{"role":"MEMBER","email":"bo@example.com"}' | jq -r .url)
TOKEN=${INVITE_URL##*invite=}
BO_ID=$(curl -sS -c "$JAR_B" -H 'Content-Type: application/json' \
  -d "$(jq -cn --arg t "$TOKEN" '{invite:$t,email:"bo@example.com",username:"bo",displayName:"Bo Example",password:"fixture-bo-pass"}')" \
  "$API/auth/signup" | jq -r .id)
{ [ "$BO_ID" != "null" ] && [ -n "$BO_ID" ]; } || { echo "signup failed" >&2; exit 1; }
api PUT "/spaces/$SPACE_A/members/$BO_ID" '{"role":"EDITOR"}' "$JAR_A" >/dev/null

echo "==> seed: nested pages, tags, link, revision, attachment"
P1=$(api POST /pages "$(jq -cn --arg s "$SPACE_A" '{spaceId:$s,title:"Guides"}')" | jq -r .id)
P2=$(api POST /pages "$(jq -cn --arg s "$SPACE_A" --arg p "$P1" '{spaceId:$s,parentId:$p,title:"Getting Started",contentMd:"---\ntags: [alpha, beta]\n---\nFirst guide body.\n"}')" | jq -r .id)
P3=$(api POST /pages "$(jq -cn --arg s "$SPACE_A" --arg p "$P2" '{spaceId:$s,parentId:$p,title:"Deep Child",contentMd:"The deepest note.\n"}')" | jq -r .id)
# The root links to its child: one resolved page_links row. Then a second save
# of P2, which also records its revision (page_version > 1 by the end).
api PUT "/pages/$P1" "$(jq -cn '{title:"Guides",contentMd:"Root of the guides; see [[Getting Started]].\n"}')" "$JAR_A" "If-Match: $(etag "/pages/$P1" | tr -d '"')" >/dev/null
printf '\211PNG\r\n\032\nfixture picture' >"$TMP/diagram.png"
FILE_ID=$(curl -sS -b "$JAR_A" -c "$JAR_A" -F "file=@$TMP/diagram.png;type=image/png" -F "pageId=$P2" "$API/files" | jq -r .id)
{ [ "$FILE_ID" != "null" ] && [ -n "$FILE_ID" ]; } || { echo "upload failed" >&2; exit 1; }
api PUT "/pages/$P2" \
  "$(jq -cn '{title:"Getting Started",frontmatterRaw:"tags: [alpha, beta]",contentMd:("Updated guide body.\n\n![diagram](/api/v1/files/" + $f + "/diagram.png)\n")}' --arg f "$FILE_ID")" \
  "$JAR_A" "If-Match: $(etag "/pages/$P2" | tr -d '"')" >/dev/null

echo "==> seed: collection with schema, view and rows"
C1=$(api POST /pages "$(jq -cn --arg s "$SPACE_B" '{spaceId:$s,title:"Books"}')" | jq -r .id)
api POST "/pages/$C1/collection" '' >/dev/null
ETAG=$(etag "/collections/$C1/schema")
[ -n "$ETAG" ] || { echo "no ETag on the schema" >&2; exit 1; }
api PUT "/collections/$C1/schema" \
  '{"schema":{"properties":[{"key":"author","name":"Author","type":"TEXT"},{"key":"genre","name":"Genre","type":"SELECT","options":[{"value":"Fiction","color":"BLUE"},{"value":"Poetry","color":"GREEN"}]}]}}' \
  "$JAR_A" "If-Match: $ETAG" >/dev/null
api POST "/collections/$C1/views" '{"name":"By Genre","type":"TABLE"}' >/dev/null
api POST "/collections/$C1/rows" '{"title":"The Glass Meridian","properties":{"author":"A. Nonymous","genre":"Fiction"}}' >/dev/null
api POST "/collections/$C1/rows" '{"title":"Salt and Compass","properties":{"author":"B. Example","genre":"Poetry"}}' >/dev/null

echo "==> seed: a share"
api POST /shares "$(jq -cn --arg p "$P3" '{pageId:$p}')" >/dev/null

# --- the dump ------------------------------------------------------------

echo "==> stop the api and dump"
kill "$API_PID"; wait "$API_PID" 2>/dev/null || true
API_PID=""
mkdir -p "$REPO/db/fixtures"
docker exec "$NAME" pg_dump -U thicket --no-owner --no-privileges --dbname thicket \
  | gzip -9 >"$OUT"
echo "wrote $OUT ($(du -h "$OUT" | cut -f1))"