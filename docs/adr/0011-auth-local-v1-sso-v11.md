# ADR-0011: Local accounts in v1.0; Google/OIDC in v1.1

- Status: Accepted. Update 2026-12-29: SSO moves from v1.1 to v1.3 (Q-039); the rest of the decision stands. Update 2027-01-01: to v1.4, after connected tools (Q-052).
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

v1.0 supports only local accounts:
- a first-run setup wizard;
- signup modes (invite-only by default);
- argon2id passwords;
- database-backed sessions;
- admin password reset in the UI or CLI, with no SMTP required.

v1.1, the first release after 1.0, adds Google login built as generic OIDC, so Authentik, Authelia, Keycloak and Pocket ID work too. Trusted-header auth and API tokens follow.

## Why

- The owner wants core functionality nailed down first.
- Research shows SSO matters to this audience, so it ships very soon after 1.0 and in the free core.

## Consequences

- The `user_identities` table and `ref_auth_provider` are added in v1.1 (additive).
- The README states the SSO timeline.
