/**
 * Wiki-link text handling (specs/markdown.md §3.1, frontend.md §6).
 *
 * Pure helpers only: parsing and formatting the `[[...]]` syntax. The
 * Milkdown schema, remark plugin and view live in wiki-link-node.ts.
 */
import type { LinkTarget, ThicketEditorProps } from '../types'

/** Props subset a wiki-link implementation needs. */
export interface WikiLinkDeps {
  onLinkSearch: ThicketEditorProps['onLinkSearch']
  resolveLink: ThicketEditorProps['resolveLink']
  onNavigate: ThicketEditorProps['onNavigate']
}

/** Characters forbidden inside a wiki link; display text uses lookalikes. */
const WIKILINK_ESCAPE = new Map<string, string>([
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

/** Resolve a stored link target for display (delegates to the prop). */
export function displayTitle(
  deps: WikiLinkDeps,
  pageId: string,
  fallbackTitle: string,
): { title: string; exists: boolean } {
  return deps.resolveLink(pageId) ?? { title: fallbackTitle, exists: false }
}

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

/** A parsed `[[...]]`: target, display text, and Thicket page uuid if any. */
export interface WikiLinkParts {
  /** The part before `|`, or the whole title when there is no pipe. */
  target: string
  /** The text readers see. */
  title: string
  /** The target uuid, when the part after `|` is a UUID (markdown.md §3.1). */
  pageId: string | null
}

/**
 * Parse the inner text of `[[inner]]` per the markdown.md §3.1
 * disambiguation rule: a UUID after `|` makes it a Thicket target,
 * anything else is Obsidian's `[[target|alias]]`.
 */
export function parseWikiLinkInner(inner: string): WikiLinkParts {
  const pipe = inner.indexOf('|')
  if (pipe === -1) return { target: inner, title: inner, pageId: null }
  const left = inner.slice(0, pipe)
  const right = inner.slice(pipe + 1)
  if (UUID_RE.test(right)) return { target: left, title: left, pageId: right }
  return { target: left, title: right, pageId: null }
}

/** Format wiki-link parts back into `[[...]]` syntax with escaped display. */
export function formatWikiLink(parts: WikiLinkParts): string {
  const title = escapeWikiDisplay(parts.title)
  if (parts.pageId) return `[[${title}|${parts.pageId}]]`
  if (parts.target && parts.target !== parts.title) {
    return `[[${escapeWikiDisplay(parts.target)}|${title}]]`
  }
  return `[[${title}]]`
}

/**
 * Matches `[[...]]` in plain text: no brackets or newlines inside, and no
 * match when another `[` precedes it, so `[[[nested]]` stays literal.
 * Global — reset `lastIndex` before each use.
 */
export const WIKI_LINK_RE = /(?<!\[)\[\[([^[\]\n]+)\]\]/g

export type { LinkTarget }
