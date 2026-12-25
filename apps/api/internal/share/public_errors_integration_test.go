//go:build integration

package share_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

// R5-F20: a failure on a public share route answers 500 and is logged with
// the request id; neither the share token (which sits in the URL path) nor
// page content may reach the log.
func TestServeErrorIsLoggedWithoutToken(t *testing.T) {
	h := newPHarness(t)

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })

	token := "f20-test-token-abcdef"
	h.pool.Close() // every query on the route now fails

	req, err := http.NewRequest(http.MethodGet, h.srv.URL+"/share/"+token, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Request-Id", "req-r5-f20")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", resp.StatusCode)
	}

	out := logs.String()
	if !strings.Contains(out, "req-r5-f20") {
		t.Errorf("log should carry the request id; got:\n%s", out)
	}
	if strings.Contains(out, token) {
		t.Errorf("log must not contain the share token; got:\n%s", out)
	}
	if !strings.Contains(out, "share") {
		t.Errorf("log should name the failing share route; got:\n%s", out)
	}
}
