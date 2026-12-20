# ADR-0003: React + Vite static SPA served by Caddy

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

The web app is a React + TypeScript single-page app built with Vite. A Caddy container serves the static build and reverse-proxies `/api` and `/share` to the API.

## Why

- React has the largest editor ecosystem and contributor pool.
- A static SPA needs no Node runtime in production.
- Server-side rendering is only needed for public share pages, and the Go API renders those directly.

## Consequences

- Bundle size is dominated by the editor, which is code-split per route.
- The web container is tiny and stateless.
