/**
 * Wiki-link support stub (specs/markdown.md §3.1, frontend.md §6).
 *
 * M0 status: `[[Page title|uuid]]` and `[[Page title]]` survive the
 * round-trip as plain text through the GFM pipeline; nothing interprets
 * them yet. This module pins the integration points the real implementation
 * (M3) will fill in behind `packages/editor`:
 *
 * - an inline node `thicket_wikilink` with attrs { title, pageId },
 * - `onLinkSearch` driving a `[[` autocomplete suggestion popup,
 * - `resolveLink`/`onNavigate` for rendered-link behaviour,
 * - display-text escaping with ［ ］ ｜ lookalikes (markdown.md §3.1).
 *
 * The stub exists so the adapter interface is exercised by the web test
 * route and the round-trip harness from day one.
 */
import type { LinkTarget, ThicketEditorProps } from '../types'

/** Props subset a wiki-link implementation needs. */
export interface WikiLinkDeps {
  onLinkSearch: ThicketEditorProps['onLinkSearch']
  resolveLink: ThicketEditorProps['resolveLink']
  onNavigate: ThicketEditorProps['onNavigate']
}

/** Characters forbidden inside a wiki link; display text uses lookalikes. */
export const WIKILINK_ESCAPE: ReadonlyMap<string, string> = new Map([
  ['[', '［'],
  [']', '］'],
  ['|', '｜'],
])

/** Escape display text per markdown.md §3.1. */
export function escapeWikiDisplay(text: string): string {
  let out = ''
  for (const ch of text) out += WIKILINK_ESCAPE.get(ch) ?? ch
  return out
}

/** Resolve a stored link target for display (stub: delegates to the prop). */
export function displayTitle(
  deps: WikiLinkDeps,
  pageId: string,
  fallbackTitle: string,
): { title: string; exists: boolean } {
  return deps.resolveLink(pageId) ?? { title: fallbackTitle, exists: false }
}

export type { LinkTarget }
