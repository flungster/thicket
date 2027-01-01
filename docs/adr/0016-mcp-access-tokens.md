# ADR-0016: Connected tools sign in with personal access tokens, not OAuth

- Status: Accepted
- Date: 2027-01-01
- Deciders: Owner, anthropic/claude-sonnet-5-6 (grilling session)

## Decision

A connected tool signs in to Thicket's MCP server with an access token that a user creates in Thicket and pastes into the tool. Tokens are personal, named, limited to chosen spaces and always expire. Thicket does not implement MCP's OAuth-based authorization.

## Why

- A default install serves plain HTTP on a home network, which suits OAuth poorly.
- OAuth would make Thicket an authorization server, which is far more to build and secure.
- The tools this is for (Claude Code, OpenCode) accept a pasted token.
- MCP makes authorization optional.

## Consequences

- A tool that supports only OAuth cannot connect.
- Tokens cross the network unencrypted unless the owner puts HTTPS in front, as passwords do today.
- Adding OAuth later is possible, beside tokens.
