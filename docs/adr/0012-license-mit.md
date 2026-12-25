# ADR-0012: MIT license

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Thicket is released under the MIT License ("The Thicket Authors"). The api and web code may depend only on permissively licensed packages: MIT, BSD-2/3, ISC, Apache-2.0, MPL-2.0, Zlib, 0BSD, Unlicense/CC0, PostgreSQL or OFL-1.1 (added by the owner 2026-12-24 for `chroma/v2`, the render-pipeline syntax highlighter). Optional sidecar containers may bundle GPL tools such as Pandoc as separate programs called over HTTP.

## Why

- The owner wants the most open-source-friendly license, with no closed doors, and wants others to be able to reuse the code in their own projects.
- MIT is the most widely used and most compatible permissive license, including with GPLv2 projects, and is easy to understand.
- Apache-2.0 adds a patent grant but is incompatible with GPLv2-only projects.

## Consequences

- No open-core and no CLA. Contributions are accepted under MIT (inbound = outbound).
- CI runs license checks (`go-licenses`, `license-checker`) against the allow-list.
- AI-generated code: the license applies to whatever rights the authors hold. Which model wrote a change is not recorded (ADR-0013).
