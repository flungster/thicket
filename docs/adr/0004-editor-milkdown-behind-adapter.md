# ADR-0004: Milkdown editor behind an adapter (confirmed by the M0 spike)

- Status: Accepted
- Date: 2026-12-20
- Deciders: Owner, anthropic/claude-opus-5.5 (planning)

## Decision

Milkdown/Crepe (ProseMirror + remark) is the WYSIWYG editor, with CodeMirror 6 for raw-source mode. Apps use it only through `packages/editor`.

## Why

- Milkdown is remark-native and has a `preserveSource` option, giving the best Markdown fidelity.
- TipTap's Markdown support is still labelled "early release", with open round-trip bugs (#8779, #8471).
- BlockNote describes its own Markdown handling as lossy.
- Milkdown is very active but has essentially one maintainer, so the adapter limits the blast radius.

## Consequences

- M0-T12 runs the corpus against Milkdown and TipTap. If Milkdown fails the pass criteria, TipTap is used behind the same adapter and this ADR is updated.
- No direct editor-library imports are allowed outside `packages/editor`.
