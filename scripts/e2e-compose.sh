#!/usr/bin/env bash
# e2e-compose.sh — the CI side of `make e2e-compose` (Q-006=C, R1-F17):
# build both images from this checkout, bring up deploy/compose.yaml with
# throwaway volumes (deploy/compose.e2e.yaml), run the Playwright suite
# against the stack, then tear it all down. Every run is a fresh install.
#
# Local development keeps using the fast throwaway stack (`make e2e`,
# scripts/e2e-api.sh).
set -euo pipefail

TMP="${TMPDIR:-/tmp}"

# Tee everything to a file: Playwright swallows server output on success.
exec > >(tee "$TMP/thicket-e2e-compose.log") 2>&1

cd "$(dirname "$0")/.."

# Pass the variables through an env file: some setups wrap docker in sudo,
# which strips the environment. Written first so every compose call,
# including the cleanup ones, can interpolate compose.yaml.
ENV_FILE="$(mktemp)"
chmod 600 "$ENV_FILE"
echo "POSTGRES_PASSWORD=e2e-only-not-a-secret" > "$ENV_FILE"

compose() {
	docker compose -p thicket-e2e \
		-f deploy/compose.yaml -f deploy/compose.build.yaml -f deploy/compose.e2e.yaml \
		--env-file "$ENV_FILE" "$@"
}

cleanup() {
	compose down --volumes --remove-orphans >/dev/null 2>&1 || true
}
trap 'cleanup; rm -f "$ENV_FILE"' EXIT

cleanup # never leave a stale stack from a previous run

# A cached session from an earlier run would sign in against a database that
# no longer exists (e2e/helpers.ts keeps it in os.tmpdir()).
rm -f "$TMP/thicket-e2e-auth.json"

compose up -d --build --wait --wait-timeout 300

# Caddy proxies /healthz to the API; wait until the whole stack answers.
ready=0
for _ in $(seq 1 60); do
	if curl -sf http://localhost:8080/healthz >/dev/null 2>&1; then
		ready=1
		break
	fi
	sleep 1
done
[ "$ready" -eq 1 ] || { echo "the compose stack did not become healthy" >&2; exit 1; }

# Some specs fake time by running SQL against the stack's Postgres. Compose
# names that container after the project (thicket-e2e-thicket-db-1), so
# history.spec.ts and presence.spec.ts would not find it under the name
# scripts/e2e-api.sh uses; hand them the id they actually have to use.
DB_CONTAINER="$(compose ps -q thicket-db)"
[ -n "$DB_CONTAINER" ] || { echo "the compose stack has no database container" >&2; exit 1; }
export E2E_DB_CONTAINER="$DB_CONTAINER"

pnpm exec playwright test --config playwright.compose.config.ts
