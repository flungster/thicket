# Security policy

## Supported versions

Only the latest release is supported. Thicket is meant for a home or local network; exposing it to the public internet is not supported yet.

## Reporting a vulnerability

**Please do not open a public issue for security problems.**

Report privately through [GitHub security advisories](https://github.com/flungster/thicket/security/advisories/new). Include:

- a description of the issue and its impact
- steps to reproduce, ideally a minimal proof of concept
- the affected version or commit

You can expect an acknowledgement within a few days. We will confirm, work on a fix, and credit you in the release notes unless you prefer to stay anonymous.

## Scope

Thicket stores user data in Postgres and renders Markdown written by users. Particularly interesting reports:

- authentication, session, share-link or permission bypasses
- stored or reflected XSS, including through rendered Markdown or attachments
- SQL injection, path traversal, or unsafe file handling
- anything that discloses another user's pages or space content
