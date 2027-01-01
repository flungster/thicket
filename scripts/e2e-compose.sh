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
echo "POSTGRES_PASSWORD=e2e-only-not-a-secret" >"$ENV_FILE"
# The throwaway stack fronts Caddy with a TLS proxy, so the chain test in
# e2e/security.spec.ts needs Caddy to trust that hop; with the R5-F13
# default (loopback only) every chain client would collapse onto it.
echo "THICKET_WEB_TRUSTED_PROXIES=10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 127.0.0.0/8 ::1/128 fc00::/7" >>"$ENV_FILE"

compose() {
	docker compose -p thicket-e2e \
		-f deploy/compose.yaml -f deploy/compose.build.yaml -f deploy/compose.e2e.yaml \
		--env-file "$ENV_FILE" "$@"
}

cleanup() {
	compose down --volumes --remove-orphans >/dev/null 2>&1 || true
	docker rm -f -v thicket-e2e-front >/dev/null 2>&1 || true
	[ -n "${FRONT_DIR:-}" ] && rm -rf "$FRONT_DIR"
	return 0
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

# The TLS chain leg (M4-T05, Q-021 #13): a throwaway Caddy terminates TLS in
# front of thicket-web, so e2e/security.spec.ts can assert that forwarded
# headers survive the whole browser → TLS proxy → Caddy → API path (Secure
# cookie, per-IP rate limits). Self-signed is fine: the spec ignores cert
# errors. The front proxy trusts the private ranges: it is itself a hop
# between real clients and Caddy, so its own peer (the test runner on the
# host) must be trusted for the chain to resolve real client IPs (R5-F13).
FRONT_DIR="$(mktemp -d)"
openssl req -x509 -newkey rsa:2048 -nodes \
	-keyout "$FRONT_DIR/tls.key" -out "$FRONT_DIR/tls.crt" \
	-days 1 -subj "/CN=localhost" >/dev/null 2>&1
cat > "$FRONT_DIR/Caddyfile" <<'EOF'
{
	admin off
	auto_https off
	servers {
		trusted_proxies static 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 127.0.0.0/8 ::1/128 fc00::/7
	}
}

:8443 {
	tls /certs/tls.crt /certs/tls.key
	reverse_proxy thicket-web:80
}
EOF
WEB_CONTAINER="$(compose ps -q thicket-web)"
[ -n "$WEB_CONTAINER" ] || { echo "the compose stack has no web container" >&2; exit 1; }
FRONT_NET="$(docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}' "$WEB_CONTAINER")"
docker rm -f -v thicket-e2e-front >/dev/null 2>&1 || true
docker run -d --name thicket-e2e-front --network "$FRONT_NET" \
	-p 127.0.0.1:8443:8443 -v "$FRONT_DIR:/certs:ro" \
	caddy:2-alpine caddy run --config /certs/Caddyfile >/dev/null

tls_ready=0
for _ in $(seq 1 30); do
	if curl -sfk https://localhost:8443/healthz >/dev/null 2>&1; then
		tls_ready=1
		break
	fi
	sleep 1
done
[ "$tls_ready" -eq 1 ] || { echo "the TLS front proxy did not become healthy" >&2; exit 1; }
export E2E_TLS_BASE_URL="https://localhost:8443"

pnpm exec playwright test --config playwright.compose.config.ts
