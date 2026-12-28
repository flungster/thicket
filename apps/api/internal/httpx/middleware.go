package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey int

const (
	requestIDKey    ctxKey = 0
	trustedProxyKey ctxKey = 1
	requestKey      ctxKey = 2
)

// WithRequest stores the *http.Request in ctx. The generated strict-server
// handlers receive only their request object, but cookies and client metadata
// (IP, user agent) still come from the request; the API server's strict
// middleware sets this on every route.
func WithRequest(ctx context.Context, r *http.Request) context.Context {
	return context.WithValue(ctx, requestKey, r)
}

// RequestFrom returns the request stored by WithRequest; nil when the strict
// middleware is not in the stack.
func RequestFrom(ctx context.Context) *http.Request {
	r, _ := ctx.Value(requestKey).(*http.Request)
	return r
}

// WithTrustedProxy records that the direct peer of this request is a
// configured trusted proxy (so X-Forwarded-* headers may be honoured).
func WithTrustedProxy(ctx context.Context, trusted bool) context.Context {
	return context.WithValue(ctx, trustedProxyKey, trusted)
}

// FromTrustedProxy reports whether the direct peer is a trusted proxy.
// Set by RealIP; false when RealIP is not in the stack.
func FromTrustedProxy(ctx context.Context) bool {
	trusted, _ := ctx.Value(trustedProxyKey).(bool)
	return trusted
}

// WithRequestID stores the request ID in ctx (recovered by RequestID).
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestIDFrom returns the request ID stored in ctx, if any.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// maxRequestIDLen bounds client-supplied IDs, which end up in every log line.
const maxRequestIDLen = 64

// RequestID assigns each request an ID (from X-Request-Id when a proxy set a
// well-formed one, else random hex) and echoes it back on the response.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if !validRequestID(id) {
			id = newRequestID()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

// validRequestID accepts 1–64 characters of [A-Za-z0-9._-], which covers
// UUIDs and the hex IDs common proxies generate.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, c := range id {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.':
		default:
			return false
		}
	}
	return true
}

func newRequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "thicket"
	}
	return hex.EncodeToString(b)
}

// statusRecorder captures the status code for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// RedactSharePath hides the token segment of a /share/... path before it is
// logged: share tokens are bearer secrets and are never logged (API§2.8,
// Q-021 #13). The rest of the path stays readable.
func RedactSharePath(path string) string {
	rest, ok := strings.CutPrefix(path, "/share/")
	if !ok {
		return path
	}
	token, tail, hasTail := strings.Cut(rest, "/")
	if token == "" {
		return path
	}
	if !hasTail {
		return "/share/[redacted]"
	}
	return "/share/[redacted]/" + tail
}

// AccessLog logs one line per request with the request ID.
func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rec, r)
			log.Info("http",
				"request_id", RequestIDFrom(r.Context()),
				"method", r.Method,
				"path", RedactSharePath(r.URL.Path),
				"status", rec.status,
				"duration_ms", time.Since(start).Milliseconds(),
				"remote", r.RemoteAddr,
			)
		})
	}
}

// Recoverer turns panics into 500 INTERNAL and logs them with the request ID
// and stack (the message sent to the client is generic, specs/api.md §1.2).
func Recoverer(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() { //nolint:contextcheck // logging a panic needs no context
				if rec := recover(); rec != nil {
					log.Error("panic",
						"request_id", RequestIDFrom(r.Context()),
						"path", RedactSharePath(r.URL.Path),
						"panic", rec,
						"stack", string(debug.Stack()),
					)
					WriteInternal(w)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// SecurityHeaders sets the baseline security headers on every response.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

// RealIP resolves the client IP from X-Forwarded-For when the direct peer is
// a trusted proxy CIDR (THICKET_TRUSTED_PROXIES), else RemoteAddr.
func RealIP(trusted []*net.IPNet) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peerTrusted := ipTrusted(r.RemoteAddr, trusted)
			if peerTrusted && len(trusted) > 0 {
				if ip := clientFromXFF(r.Header.Values("X-Forwarded-For"), trusted); ip != nil {
					r.RemoteAddr = net.JoinHostPort(ip.String(), "0")
				}
			}
			next.ServeHTTP(w, r.WithContext(WithTrustedProxy(r.Context(), peerTrusted)))
		})
	}
}

// clientFromXFF walks X-Forwarded-For from the right (nearest hop) and
// returns the first address that is not a trusted proxy. Entries to the left
// of it are client-controlled and ignored. If every hop is trusted, the
// leftmost one is the client. Returns nil if an entry is malformed.
func clientFromXFF(values []string, trusted []*net.IPNet) net.IP {
	var hops []string
	for _, v := range values {
		hops = append(hops, strings.Split(v, ",")...)
	}
	var last net.IP
	for i := len(hops) - 1; i >= 0; i-- {
		ip := parseHop(strings.TrimSpace(hops[i]))
		if ip == nil {
			return nil
		}
		last = ip
		if !inNets(ip, trusted) {
			return ip
		}
	}
	return last
}

// parseHop accepts a bare IP ("203.0.113.7", "2001:db8::1") or host:port.
func parseHop(s string) net.IP {
	if ip := net.ParseIP(s); ip != nil {
		return ip
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		return net.ParseIP(host)
	}
	return nil
}

func inNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func ipTrusted(remoteAddr string, trusted []*net.IPNet) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && inNets(ip, trusted)
}

// ParseTrustedProxies turns the comma-separated CIDR list from config into
// parseable networks; invalid entries are skipped with a log line.
func ParseTrustedProxies(csv string, log *slog.Logger) []*net.IPNet {
	var out []*net.IPNet
	for _, p := range strings.Split(csv, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		_, n, err := net.ParseCIDR(p)
		if err != nil {
			log.Warn("invalid trusted proxy CIDR", "cidr", p, "err", err)
			continue
		}
		out = append(out, n)
	}
	return out
}

// CrossOrigin wraps the stdlib cross-origin protection (GET/HEAD/OPTIONS are
// safe; other methods must be same-origin). The share unlock form is the one
// exempt route: browsers post it with Origin: null (Referrer-Policy:
// no-referrer, Q-021 #12) and over plain HTTP on a LAN address send no
// Sec-Fetch-Site, so without the bypass (R5-F12) a real user could never
// unlock a password share. The route needs no ambient credential and the
// per-IP unlock limit still applies, so a cross-site post gains nothing.
func CrossOrigin() func(http.Handler) http.Handler {
	p := http.NewCrossOriginProtection()
	// Only the exact unlock route is exempt (api.md §2.8, Q-026).
	p.AddInsecureBypassPattern("POST /share/{token}/unlock")
	p.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteError(w, http.StatusForbidden, CodeForbidden, "Cross-origin request refused.", nil)
	}))
	return p.Handler
}

// ClientIP returns the host part of RemoteAddr — the client IP as RealIP
// resolved it (through trusted proxies when configured), or "" when absent.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host
}

// ClientAddr parses ClientIP into a netip.Addr; the zero Addr when absent.
func ClientAddr(r *http.Request) netip.Addr {
	ip := net.ParseIP(ClientIP(r))
	if ip == nil {
		return netip.Addr{}
	}
	addr, _ := netip.AddrFromSlice(ip.To16())
	return addr.Unmap()
}
