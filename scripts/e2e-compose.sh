#!/usr/bin/env bash
# e2e-compose.sh — the CI side of `make e2e-compose` (Q-006=C, R1-F17):
# build both images from this checkout, bring up deploy/compose.yaml with
# throwaway data dirs (deploy/compose.e2e.yaml), run the Playwright suite
# against the stack, then tear it all down. Every run is a fresh install.
#
# Local development keeps using the fast throwaway stack (`make e2e`,
# scripts/e2e-api.sh).
set -euo pipefail

# Tee everything to a file: Playwright swallows server output on success.
exec > >(tee "${TMPDIR:-/tmp}/thicket-e2e-compose.log") 2>&1

cd "$(dirname "$0")/.."
ROOT="$PWD"

PROJECT=thicket-e2e
THICKET_E2E_DATA="$(mktemp -d)"
ENV_FILE=""

cleanup() {
	docker compose -p "$PROJECT" \
		-f deploy/compose.yaml -f deploy/compose.build.yaml -f deploy/compose.e2e.yaml \
		--env-file "$ENV_FILE" \
		down --volumes --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$THICKET_E2E_DATA" >/dev/null 2>&1 || true
}
trap cleanup EXIT

cleanup # never leave a stale stack from a previous run

# A cached session from an earlier run would sign in against a database that
# no longer exists.
rm -f /tmp/thicket-e2e-auth.json

# Pass the variables through an env file: some setups wrap docker in sudo,
# which strips the environment.
ENV_FILE="$(mktemp)"
cat > "$ENV_FILE" <<EOF
POSTGRES_PASSWORD=e2e-only-not-a-secret
THICKET_E2E_DATA=$THICKET_E2E_DATA
EOF
chmod 600 "$ENV_FILE"
trap 'cleanup; rm -f "$ENV_FILE"' EXIT

docker compose -p "$PROJECT" \
	-f deploy/compose.yaml -f deploy/compose.build.yaml -f deploy/compose.e2e.yaml \
	--env-file "$ENV_FILE" \
	up -d --build --wait --wait-timeout 300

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

pnpm exec playwright test --config playwright.compose.config.ts