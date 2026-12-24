// Package deploylint holds static checks over the deployment surface
// (docs/security-checklist.md, M4 review): controls that used to be marked
// "inspected in review" and can be verified without building or running an
// image. Runs under `make test` like the other tools; no binary to wire into
// `make lint`.
package deploylint

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// repo reads a file relative to the repository root (the test runs from
// tools/deploy-lint).
func repo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// Both images start from a base whose default user is root, but the service
// itself never runs as root: the entrypoint creates or reuses the PUID/PGID
// account and exec's into su-exec (checklist: "Images run as non-root").
func TestEntrypointsDropPrivileges(t *testing.T) {
	for _, ep := range []string{"apps/api/entrypoint.sh", "apps/web/entrypoint.sh"} {
		body := repo(t, ep)
		if !strings.Contains(body, `exec su-exec "${PUID}:${PGID}"`) {
			t.Errorf("%s must exec su-exec as PUID:PGID before the service runs", ep)
		}
	}
	for _, df := range []string{"apps/api/Dockerfile", "apps/web/Dockerfile"} {
		body := repo(t, df)
		if !strings.Contains(body, "su-exec") {
			t.Errorf("%s must install su-exec for the privilege drop", df)
		}
		if !strings.Contains(body, `ENTRYPOINT ["/entrypoint.sh"]`) {
			t.Errorf("%s must enter through /entrypoint.sh, which drops privileges", df)
		}
	}
}

var serviceLine = regexp.MustCompile(`^  ([a-z][a-z0-9-]*):`)

// Only thicket-web publishes a port: the API and the database stay on the
// compose network and are reached through Caddy (checklist: "API publishes
// no port in the production stack").
func TestOnlyWebPublishesPorts(t *testing.T) {
	compose := repo(t, "deploy/compose.yaml")
	published := map[string]bool{}
	current := ""
	inServices := false
	for _, line := range strings.Split(compose, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue // blank lines are not top-level keys
		}
		if !strings.HasPrefix(line, " ") {
			inServices = trimmed == "services:"
			continue
		}
		if !inServices {
			continue
		}
		if m := serviceLine.FindStringSubmatch(line); m != nil {
			current = m[1]
			continue
		}
		if current != "" && strings.HasPrefix(trimmed, "ports:") {
			published[current] = true
		}
	}
	if !published["thicket-web"] {
		t.Error("thicket-web should publish the stack's only port")
	}
	for _, svc := range []string{"thicket-api", "thicket-db"} {
		if published[svc] {
			t.Errorf("%s publishes a port; the production stack must expose only thicket-web", svc)
		}
	}
}

// Caddy strips the Server header so proxied and static responses do not
// advertise the server (checklist: "Server header removed on proxied
// responses"; the runtime leg is e2e/security.spec.ts).
func TestCaddyStripsServerHeader(t *testing.T) {
	caddyfile := repo(t, "apps/web/Caddyfile")
	if !strings.Contains(caddyfile, "-Server") {
		t.Error("apps/web/Caddyfile must remove the Server header")
	}
}