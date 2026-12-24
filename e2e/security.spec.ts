import { expect, test, request as requestFixture } from "@playwright/test";

import { CREDENTIALS } from "./helpers";

/**
 * The TLS chain leg of the deploy topology (architecture.md §3):
 * TLS proxy → Caddy (thicket-web) → API. scripts/e2e-compose.sh brings up
 * a throwaway Caddy that terminates TLS in front of the stack and exports
 * E2E_TLS_BASE_URL; without it (the plain `make e2e` run) these tests skip.
 *
 * What it proves (M4-T05, Q-021 #13): X-Forwarded-Proto and
 * X-Forwarded-For survive every Caddy hop, so the session cookie is
 * Secure and the login rate limit buckets per real client IP instead of
 * collapsing every client onto the proxy.
 */
const TLS_BASE = process.env.E2E_TLS_BASE_URL;

test.describe("security: TLS proxy → Caddy → API chain", () => {
  test.skip(!TLS_BASE, "no TLS front proxy in this run");

  test("the session cookie is Secure, HttpOnly and SameSite=Lax", async ({
    browser,
  }) => {
    const ctx = await browser.newContext({ ignoreHTTPSErrors: true });
    const resp = await ctx.request.post(`${TLS_BASE}/api/v1/auth/login`, {
      data: { login: CREDENTIALS.user, password: CREDENTIALS.password },
    });
    expect(resp.status()).toBe(200);

    const session = (await ctx.cookies()).find(
      (c) => c.name === "thicket_session",
    );
    expect(session, "login should set the session cookie").toBeDefined();
    expect(session!.secure).toBe(true);
    expect(session!.httpOnly).toBe(true);
    expect(session!.sameSite).toBe("Lax");
    expect(session!.path).toBe("/");
    await ctx.close();
  });

  test("the login rate limit keys on the forwarded client IP", async () => {
    const rc = await requestFixture.newContext({ ignoreHTTPSErrors: true });
    const body = {
      login: "chain-ratelimit@example.com",
      password: "wrong password",
    };
    const from = (ip: string) => ({ "X-Forwarded-For": ip });

    // 5/min per IP (API§1.5): the burst is spent, then 429 + Retry-After.
    for (let i = 0; i < 5; i++) {
      const r = await rc.post(`${TLS_BASE}/api/v1/auth/login`, {
        data: body,
        headers: from("203.0.113.7"),
      });
      expect(r.status(), `attempt ${i + 1}`).toBe(401);
    }
    const limited = await rc.post(`${TLS_BASE}/api/v1/auth/login`, {
      data: body,
      headers: from("203.0.113.7"),
    });
    expect(limited.status()).toBe(429);
    expect(limited.headers()["retry-after"]).toBeTruthy();

    // A different client IP has its own bucket.
    const other = await rc.post(`${TLS_BASE}/api/v1/auth/login`, {
      data: body,
      headers: from("203.0.113.8"),
    });
    expect(other.status()).toBe(401);
    await rc.dispose();
  });

  test("Caddy's CSP and the API's security headers ride every response", async () => {
    const rc = await requestFixture.newContext({ ignoreHTTPSErrors: true });

    // The SPA: Caddy's header block applies to everything it serves.
    const spa = await rc.get(`${TLS_BASE}/`);
    expect(spa.ok()).toBeTruthy();
    expect(spa.headers()["content-security-policy"]).toContain(
      "default-src 'self'",
    );
    // No Server header anywhere (checklist: Caddy's -Server).
    expect(spa.headers()["server"]).toBeUndefined();

    // A proxied path: Caddy's headers plus the API's own, no clobbering.
    const api = await rc.get(`${TLS_BASE}/healthz`);
    const h = api.headers();
    expect(api.ok()).toBeTruthy();
    expect(h["content-security-policy"]).toContain("default-src 'self'");
    expect(h["x-content-type-options"]).toBe("nosniff");
    expect(h["x-frame-options"]).toBe("DENY");
    expect(h["referrer-policy"]).toBe("no-referrer");
    expect(h["permissions-policy"]).toBeTruthy();
    expect(h["server"]).toBeUndefined();
    await rc.dispose();
  });
});