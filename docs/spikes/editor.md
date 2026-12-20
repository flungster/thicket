# Editor spike results (M0-T12)

- Date: 2026-12-20
- Environment: jsdom + Chromium (headless shell, Playwright 1.66), Linux x86_64
- Corpus: `testdata/markdown/`, 61 files, incl. a 500,023-byte document
- Editors under test:
  - **Milkdown 7.26.1** (`@milkdown/kit` core with the commonmark + gfm presets, `preserveSource` on; Crepe's UI layer is not used yet) via `packages/editor`
  - **TipTap 3.35.3** (`@tiptap/starter-kit` + `@tiptap/markdown`) in `spikes/tiptap/` (throwaway; kept in history at commit `ce0d116`, deleted in `c76067b`)

## Round-trip: load → serialize without edits

Byte-exact (`serialize(parse(md)) === md`):

| Editor | Byte-exact | Notes |
|---|---|---|
| Milkdown + gfm preset, `preserveSource: true` | **61/61 (100%)** | Untouched blocks serialize from their original source text |
| TipTap starter-kit + @tiptap/markdown | 1/61 (1.6%) | Only the empty document survives; every construct is regenerated and loses formatting (setext→atx, marker normalization, list/quote re-indentation, entity and escape handling) |

Milkdown's numbers come from `packages/editor` vitest (`src/roundtrip/corpus.test.ts`);
TipTap's from `spikes/tiptap/corpus.test.ts` (re-run at `ce0d116`: 1/61). The corpus covers headings (incl.
setext), nested/loose/task lists with offsets, tables (alignment, inline code,
escaped pipes, ragged rows), fences (3/4 backticks, tildes, info strings,
indented), quotes, GitHub-style callouts, `<details>`, wiki links (both forms +
Obsidian aliases), embeds, `thicket-view` fences, images, reference links,
hard breaks, entities, escapes, unicode, comments, autolinks, mixed documents
and front-matter edge cases.

## Scripted edit scope

`packages/editor` `src/roundtrip/edit.test.ts`: replacing text inside one list
item of a multi-block document changes exactly one line of the serialized
Markdown; all other blocks are byte-identical (passes).

## Typing latency (Playwright, real Chromium, Vite dev server)

`spikes/latency/editor-latency.spec.ts` (run with `npx playwright test`)
opens the dev-only test route `/__editor-test`, injecting the 500 KB document
from disk (`window.__thicketEditorTestMarkdown`); the small baseline uses the
route's built-in sample. For each of 190 keystrokes (after a warm-up burst) it
times `keyboard.type` plus a wait for the next `requestAnimationFrame`:

| Metric | 500 KB document | Small sample doc |
|---|---|---|
| Route load (nav → editor mounted) | 1,804 ms | not measured |
| p50 | 32 ms | 17 ms |
| p95 | 34 ms | 20 ms |
| mean | 29.8 ms | 16.7 ms |
| max | 46 ms | 20 ms |

**These are upper bounds, not input-to-paint latency.** The clock (`Date.now()`)
runs in the Playwright test process, so each sample also includes two
test-runner ↔ browser protocol round-trips (the keystroke and the frame wait).
The small-document column is roughly that fixed overhead plus one frame, so
the editor's own cost on the 500 KB document is about the difference
(~15 ms at p50). An in-page `performance.now()` measurement from `keydown` to
the next paint would give the true figure; it was not needed for the decision.

Verdict: usable. The 500 KB doc is ~2× the latency of a small doc at p50 and
stays well under a frame-budget concern; the spec's real limit is the debounce
on save, not typing.

## Decision

**Milkdown/Crepe wins on every criterion** (100% vs 1.6% round-trip, latency
adequate, remark-native per ADR-0004). ADR-0004 stands unchanged. `spikes/tiptap/`
and the TipTap root dev-dependencies are deleted; `packages/editor` becomes the
only editor path.

## Caveats for M3

- Wiki links, callouts and `thicket-view` fences pass through as literal text
  (stubs in `packages/editor/src/milkdown/` define the parse/escape rules and
  integration points; no node rendering yet).
- Callouts currently round-trip as plain blockquotes — visually acceptable for
  M0, styled in M3.
- The editor is code-split into its own chunk (~490 kB, ~150 kB gzip) loaded
  only by routes that use it.