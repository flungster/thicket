package httpx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestIDGeneratedAndEchoed(t *testing.T) {
	var seen string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if seen == "" || rec.Header().Get("X-Request-Id") != seen {
		t.Errorf("request id mismatch: ctx=%q header=%q", seen, rec.Header().Get("X-Request-Id"))
	}
}

func TestRequestIDPassthrough(t *testing.T) {
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	req.Header.Set("X-Request-Id", "abc123")
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Request-Id") != "abc123" {
		t.Errorf("X-Request-Id = %q", rec.Header().Get("X-Request-Id"))
	}
}

func TestRequestIDRejectsMalformed(t *testing.T) {
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	for _, bad := range []string{
		strings.Repeat("a", 65),
		"abc\ninjected=1",
		"has space",
		`quote"`,
		"ünïcode",
	} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/x", nil)
		req.Header.Set("X-Request-Id", bad)
		h.ServeHTTP(rec, req)
		got := rec.Header().Get("X-Request-Id")
		if got == bad || got == "" {
			t.Errorf("X-Request-Id %q should be replaced, got %q", bad, got)
		}
	}

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/x", nil)
	uuid := "0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e"
	req.Header.Set("X-Request-Id", uuid)
	h.ServeHTTP(rec, req)
	if rec.Header().Get("X-Request-Id") != uuid {
		t.Errorf("UUID request id should pass through, got %q", rec.Header().Get("X-Request-Id"))
	}
}

func TestRecovererReturns500Envelope(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Recoverer(log)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d", rec.Code)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != CodeInternal {
		t.Errorf("code = %q", body.Error.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := SecurityHeaders(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing nosniff")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("missing X-Frame-Options")
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Error("missing Referrer-Policy")
	}
	// The value is not fixed by a spec; the minimal sensible set disables
	// the device features a notes app never uses (docs/security-checklist.md).
	if got := rec.Header().Get("Permissions-Policy"); got != "camera=(), microphone=(), geolocation=()" {
		t.Errorf("Permissions-Policy = %q", got)
	}
}

func TestCrossOriginRejectsCrossSitePost(t *testing.T) {
	h := CrossOrigin()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("POST", "/x", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code < 400 {
		t.Errorf("cross-site POST should be rejected, got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("safe method should pass, got %d", rec.Code)
	}
}

func TestParseTrustedProxies(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	nets := ParseTrustedProxies("127.0.0.0/8, not-a-cidr,::1/128", log)
	if len(nets) != 2 {
		t.Fatalf("expected 2 networks, got %d", len(nets))
	}
}

func TestRealIP(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	trusted := ParseTrustedProxies("10.0.0.0/8,127.0.0.0/8", log)

	cases := []struct {
		name, remote string
		xff          []string
		want         string
	}{
		{"bare ip from trusted proxy", "10.0.0.2:5000", []string{"203.0.113.7"}, "203.0.113.7:0"},
		{"ipv6 client", "10.0.0.2:5000", []string{"2001:db8::1"}, "[2001:db8::1]:0"},
		{"spoofed leftmost entry ignored", "10.0.0.2:5000", []string{"1.2.3.4, 203.0.113.7"}, "203.0.113.7:0"},
		{"trusted hops skipped", "10.0.0.2:5000", []string{"203.0.113.7, 10.0.0.9"}, "203.0.113.7:0"},
		{"multiple header lines", "10.0.0.2:5000", []string{"1.2.3.4", "203.0.113.7"}, "203.0.113.7:0"},
		{"untrusted peer ignored", "198.51.100.1:5000", []string{"203.0.113.7"}, "198.51.100.1:5000"},
		{"malformed entry ignored", "10.0.0.2:5000", []string{"not-an-ip"}, "10.0.0.2:5000"},
		{"no header", "10.0.0.2:5000", nil, "10.0.0.2:5000"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			h := RealIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				got = r.RemoteAddr
			}))
			req := httptest.NewRequest("GET", "/x", nil)
			req.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if got != tc.want {
				t.Errorf("RemoteAddr = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRouterHealthAndNotFound(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := NewRouter(Deps{Log: log, Readyz: func() bool { return true }})

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Errorf("/healthz = %d %q", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/readyz = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/x", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/api/v1/x = %d", rec.Code)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("404 must use the error envelope: %v (%s)", err, rec.Body.String())
	}
	if body.Error.Code != CodeNotFound {
		t.Errorf("code = %q", body.Error.Code)
	}
}

func TestReadyzDown(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := NewRouter(Deps{Log: log, Readyz: func() bool { return false }})
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("/readyz = %d, want 503", rec.Code)
	}
}

// A cross-origin rejection is a 403 in the error envelope (api.md §1.2).
func TestCrossOriginRejectionUsesEnvelope(t *testing.T) {
	handler := CrossOrigin()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/pages", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	if rec.Code != http.StatusForbidden || body.Error.Code != CodeForbidden {
		t.Errorf("status=%d code=%q", rec.Code, body.Error.Code)
	}
}

func TestRedactSharePath(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"/share/s3cr3tTokenAbCdEf", "/share/[redacted]"},
		{"/share/s3cr3tToken/p/0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e", "/share/[redacted]/p/0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e"},
		{"/share/s3cr3tToken/unlock", "/share/[redacted]/unlock"},
		{"/api/v1/pages", "/api/v1/pages"},
		{"/share/", "/share/"},
	} {
		if got := RedactSharePath(tc.in); got != tc.want {
			t.Errorf("RedactSharePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Share tokens are bearer secrets and never reach the logs (API§2.8): the
// access log and the panic log both redact the token segment.
func TestAccessAndPanicLogsRedactShareTokens(t *testing.T) {
	var buf strings.Builder
	log := slog.New(slog.NewTextHandler(&buf, nil))

	handler := AccessLog(log)(Recoverer(log)(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) { panic("boom") },
	)))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest("GET", "/share/s3cr3tToken/p/abc", nil))

	out := buf.String()
	if strings.Contains(out, "s3cr3tToken") {
		t.Errorf("token leaked into the logs: %s", out)
	}
	if !strings.Contains(out, "/share/[redacted]/p/abc") {
		t.Errorf("redacted path missing from the logs: %s", out)
	}
}
