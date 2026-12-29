# Security checklist

Every control Thicket claims for v0.4, where it is enforced and the test
that fails if it regresses. Scope is the M4 security pass (M4-T05): the
controls in specs/api.md §1.5, architecture.md §12 and the implementation
plan — nothing aimed at public-internet exposure (Q-021 #2: home/LAN
deployment). Tests named `*_integration_test.go` run under `make test-int`
(real Postgres via testcontainers); the chain specs run under
`make e2e-compose` (full compose stack plus a TLS front proxy).

## Sessions and cookies

| Control | Enforced in | Test |
|---|---|---|
| `thicket_session` cookie: 32 random bytes base64url, `HttpOnly`, `SameSite=Lax`, `Path=/` (API§1.5) | `apps/api/internal/auth/cookie.go` (`SessionCookie`) | `TestSetupOnce`, `TestChainSecureCookieAndHeaders` (`internal/api/chain_integration_test.go`), e2e `security.spec.ts` |
| `Secure` flag when the request is HTTPS, directly or via `X-Forwarded-Proto` from a trusted proxy (API§1.5) | `auth.SecureCookies` + `httpx.RequestIsHTTPS`, fed by the `RealIP` middleware | `TestChainSecureCookieAndHeaders`; e2e `security.spec.ts` (TLS proxy → Caddy → API) |
| DB stores only `sha256(token)` (API§1.5) | `auth/session.go` (`tokenHash`) | `TestSessionLifecycle` (`internal/auth/auth_integration_test.go`) |
| Sliding lifetime (`auth.session_days`, default 30), `last_seen_at` updated at most once per 5 min (API§1.5) | `auth/session.go` (`Authenticate`, `SlideSession`) | `TestSessionExpiry`, `TestSessionExpirySlides` |
| Logging in or signing up revokes the session named by the request's cookie (API§1.5) | `auth.Service.RevokeCookieSession`, called from `auth.login` and `signup.PostSignup` (setup is excluded: it runs once, before any session exists) | `TestLoginRevokesPreviousSession`, `TestSignupRevokesPreviousSession` (`internal/api/security_integration_test.go`) |
| Logout revokes the session; password change revokes all others | `auth/handlers.go` (`PostLogout`, `PostMePassword`) | `TestLoginLogoutMe`, `TestPasswordChangeRevokesOtherSessions` |

## CSRF, rate limits, passwords

| Control | Enforced in | Test |
|---|---|---|
| CSRF: stdlib `http.CrossOriginProtection` on all non-GET/HEAD/OPTIONS, no tokens (API§1.5) | `httpx.CrossOrigin`, mounted on the whole router | `TestCrossOriginRejectsCrossSitePost`, `TestCrossOriginRejectionUsesEnvelope` (`internal/httpx/middleware_test.go`) |
| Login, signup and password change: 5/min per IP and 10/hour per account identifier, in-memory `golang.org/x/time/rate` (API§1.5) | `auth/limiter.go` (`LoginLimiter`), applied in `auth.PostLogin`, `signup.PostSignup`, `auth.PostMePassword` | `TestLoginPerIP`, `TestLoginPerAccount` (`limiter_test.go`); `TestPasswordChangeRateLimited`, `TestChainLoginLimitKeysOnForwardedFor`; e2e `security.spec.ts` |
| Share-password unlock: 5/min per IP per share (API§1.5) | `share/limiter.go` (`UnlockLimiter`) | `TestPublicShareUnlockRateLimit` (`internal/share/public_integration_test.go`) |
| 429 `RATE_LIMITED` with `Retry-After` (API§1.2) | the handlers above | asserted in every rate-limit test listed above |
| Passwords: argon2id `m=19456 KiB, t=2, p=1`, 16-byte salt, 32-byte key, PHC string; length 10–256 (API§1.5) | `auth/password.go` | `TestHashVerify`, `TestHashSalted`, `TestParsePHC`, `TestPasswordLengthBounds` (`password_test.go`) |
| Login timing does not reveal unknown accounts (dummy hash comparison) | `auth.Service.Login` | covered by `TestLoginLogoutMe` (same 401 body) |

Rate-limit notes: password change shares the login/signup buckets keyed on
the user's email (the spec fixes the limits, not bucket sharing); the
"per IP" key is the IP `RealIP` resolved, so it is only as good as the
trusted-proxy configuration below.

## Headers

| Control | Enforced in | Test |
|---|---|---|
| Strict CSP from Caddy, covering SPA and proxied API/share responses (architecture §12) | `apps/web/Caddyfile` (`header` block) | e2e `security.spec.ts` ("Caddy's CSP … ride every response") |
| `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer` (Q-021 #12) | `httpx.SecurityHeaders` | `TestSecurityHeaders` (`internal/httpx/middleware_test.go`), `TestChainSecureCookieAndHeaders`, e2e `security.spec.ts` |
| `Permissions-Policy` — value not fixed by a spec; the minimal set `camera=(), microphone=(), geolocation=()` disables the device features a notes app never uses | `httpx.SecurityHeaders` | `TestSecurityHeaders`, e2e `security.spec.ts` |
| `Server` header removed on proxied responses | `apps/web/Caddyfile` (`-Server`) | `TestCaddyStripsServerHeader` (`tools/deploy-lint`); asserted on every response in e2e `security.spec.ts` |

## Proxies and forwarded headers

| Control | Enforced in | Test |
|---|---|---|
| API trusts `X-Forwarded-*` only from `THICKET_TRUSTED_PROXIES` CIDRs (comma-separated, default the private ranges) and walks X-Forwarded-For from the right | `httpx.RealIP` + `config.TrustedProxies` | `TestRealIP`, `TestParseTrustedProxies` (`middleware_test.go`), `TestChainLoginLimitKeysOnForwardedFor`, and the untrusted-LAN-peer case of `TestRealIP` (forged XFF ignored, R5-F13) |
| Caddy keeps inbound `X-Forwarded-Proto`/`X-Forwarded-For` from trusted peers instead of overwriting them (Q-021 #13): `servers { trusted_proxies static … }` fed by `THICKET_WEB_TRUSTED_PROXIES` (space-separated, default loopback only so LAN clients cannot forge their IP, R5-F13; `deploy/compose.yaml` passes it through) | `apps/web/Caddyfile` | e2e `security.spec.ts` (whole TLS chain: Secure cookie + per-IP 429 through front proxy → Caddy → API); `TestCaddyfileTrustsLoopbackByDefault` (`tools/deploy-lint`) |

Without the Caddy configuration, a TLS-terminating proxy in front of
thicket-web would make every session cookie lose `Secure` and collapse all
clients onto one rate-limit bucket — the e2e chain test fails on both.

## Uploads and bodies

| Control | Enforced in | Test |
|---|---|---|
| Upload size cap `THICKET_MAX_UPLOAD_MB` (default 25), streamed so oversized uploads abort with 413 (API§1.2) | `config` + `file/handlers.go` | `TestFileUploadTooLarge` (`internal/api/file_integration_test.go`) |
| MIME sniffing of uploads; denied types rejected with 415 (architecture §12) | `file/service.go` (`SniffMIME`), `file/handlers.go` | `TestSniffMIME`, `TestDeniedMIME` (`internal/file/store_test.go`), `TestFileUploadDeniedType` |
| JSON bodies capped at 1 MiB → 413 (API§1.2) | `api/server.go` (`maxJSONBody`) | `TestBodyCapIgnoresMultipartContentType`, `TestPageBodyOverCapIs413` |

## Logging

| Control | Enforced in | Test |
|---|---|---|
| Share tokens never appear in access or panic logs (Q-021 #13) | `httpx.RedactSharePath` in `AccessLog`/`Recoverer` | `TestRedactSharePath`, `TestAccessAndPanicLogsRedactShareTokens` (`middleware_test.go`) |
| No passwords, tokens or page content in logs | `httpx.AccessLog` logs method, path, status, duration and remote only; handlers log request IDs and statuses | `TestLogsCarryNoCredentialsOrContent` (`internal/api/security_integration_test.go`) runs the full stack with a captured logger and asserts a password, a session token and page content appear nowhere; `TestAccessAndPanicLogsRedactShareTokens` |

## Deployment

| Control | Enforced in | Test |
|---|---|---|
| Images run as non-root (PUID/PGID via su-exec) | `apps/api/Dockerfile`, `apps/web/Dockerfile`, both `entrypoint.sh` | `TestEntrypointsDropPrivileges` (`tools/deploy-lint`) asserts both entrypoints exec su-exec as PUID:PGID and both Dockerfiles enter through them; image builds in CI (`images` job) |
| API publishes no port in the production stack; only thicket-web is exposed | `deploy/compose.yaml` | `TestOnlyWebPublishesPorts` (`tools/deploy-lint`); e2e reaches the API only through Caddy |
| Dependency scanning in CI (architecture §12): govulncheck and Trivy are wired; `npm audit` is not (flagged for the owner) | `.github/workflows/ci.yaml` | the CI jobs themselves |

## Application security (architecture §12)

| Control | Enforced in | Test |
|---|---|---|
| SSRF-safe: exactly one server-side URL, and only to the operator-set sidecar (architecture §12) | The API makes no outbound requests except PDF export: `transfer/pdf.go` sends rendered Markdown to the pandoc sidecar at `<THICKET_EXPORT_URL>/convert?to=pdf` (plus a `/healthz` probe). The URL is operator-supplied (`THICKET_EXPORT_URL`, unset by default), never derived from page content; the only other `http.Client` is the perf probe (`apps/api/cmd/thicket-perf`). In the sidecar, the page body cannot run Typst code, which could read staged files or download packages (R7-F03): pandoc reads it without raw blocks (`convert.go` `pandoc`), and the embedded `sanitize.lua` removes attributes, document metadata and citations and replaces images that name a path or a URL with their alt text. The container's own network access is not restricted | The egress point is grep-verifiable (`transfer/pdf.go` only). `make test-sidecar` (`scripts/test-export-sidecar.sh`, also in CI) converts hostile documents against the built image: images naming `/etc/passwd` and an `http://` URL leave only their alt text, a raw Typst block stays text, and Typst code in the attributes of a span, div, heading, table, table cell, image, code block or footnote, or in a title block, does not run. Revisit if any other outbound fetch is added |
| Sanitized HTML everywhere (architecture §12) | `internal/render` runs every Markdown body through bluemonday's UGC policy (`render/policy.go`); the server-rendered share pages are the only HTML Thicket serves to browsers | `TestXSSIsInert` (`internal/render/render_test.go`), `TestPublicShareXSS` (`internal/share/public_integration_test.go`), e2e `text-safety.spec.ts` |
| `SECURITY.md` with a disclosure process (architecture §12) | `SECURITY.md`: private reporting through GitHub security advisories, never a public issue | the artifact itself (a process document; not testable) |

## Open notes for the reviewer

- `THICKET_WEB_TRUSTED_PROXIES` is not listed in `specs/configuration.md`
  §1.2 (spec edits are out of scope for this task; recorded as Q-025); the
  deploy README and this checklist document it. The API's
  `THICKET_TRUSTED_PROXIES` stays comma-separated, Caddy's is
  space-separated, hence the separate name.
- The Caddyfile pins the `static` IP-source syntax
  (`trusted_proxies static <ranges>`); the `private` named source is not
  registered in the `caddy:2-alpine` build the image uses.
- `ClearedSessionCookie` (logout) does not set `Secure`; the §1.5
  requirement is about the session cookie itself, and a clearing cookie is
  inert. Left as-is deliberately.