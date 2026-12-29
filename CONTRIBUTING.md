# Contributing to Thicket

Thicket is currently built by its owner and AI models from a written plan. It is **not yet open to external contributions**; check the [roadmap](docs/roadmap.md) and open issues before starting work.

## Getting started

```sh
git clone https://github.com/flungster/thicket && cd thicket
make hooks    # installs the git hooks (commit message checks)
make dev      # Postgres + API (hot reload) + web (Vite)
make check    # lint + tests + generated-code drift check (must pass before committing)
```

The integration tests (`make test-int`) run against a real Postgres started by
[testcontainers](https://golang.testcontainers.org/), so they need Docker. The
backup tests also shell out to `pg_dump`/`pg_restore`: install the PostgreSQL
18 client on your `PATH` (`postgresql-client-18` on Debian/Ubuntu via the
[PGDG apt repo](https://wiki.postgresql.org/wiki/Apt)), matching the server
major the tests run against.

## Workflow

1. Read [AGENTS.md](AGENTS.md) for the rules every change follows.
2. Pick a task from [docs/implementation-plan.md](docs/implementation-plan.md) or an issue marked as open.
3. One task per session or pull request; keep changes small.
4. Write tests with every change and make `make check` pass.
5. If a spec is unclear or contradictory, stop and add an entry to `docs/questions.md` instead of guessing.

## Commits

Conventional Commits subject, a short body, then Git trailers:

```
feat(pages): add move endpoint with fractional positions

Implements POST /api/v1/pages/{id}/move per specs/api.md#pages.

Task: M1-T08
```

- Subject: `type(scope): summary`, lower case, max ~72 characters. Types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `build`, `ci`, `perf`.
- Run `make hooks` once per clone. The hooks add the `AI-Tool` trailer from your local git config when configured; the hooks reject messages missing `Task`.
- Do not record which model wrote a change: no `AI-Model` or `AI-Model-Alias` trailer. See [docs/ai-workflow.md](docs/ai-workflow.md).
- Pull requests are not required yet; ask in an issue if you want to contribute directly.

## Reporting bugs and ideas

Open a GitHub issue with what you expected, what happened, and your setup (Docker version, Thicket version, browser). Security issues go through [GitHub private advisories](https://github.com/flungster/thicket/security/advisories/new), see [SECURITY.md](SECURITY.md).

## Code of conduct

This project follows the [Contributor Covenant](CODE_OF_CONDUCT.md).
