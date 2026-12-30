/**
 * The link address rule (FE§8.4, V1.1-T13): allowed addresses are `http:`,
 * `https:`, `mailto:` and relative paths starting with `/`; an address
 * without a scheme gets `https://`. Anything else — `javascript:`, `data:`,
 * any other scheme — is rejected (null), whatever its casing or padding.
 * The link dialog, the toolbar Link button and the paste rule all run
 * through this one function, and Open link / Edit link are left out for an
 * address it rejects.
 */
import type { EditorState } from '@milkdown/kit/prose/state'

/** One `http:`, `https:` or `mailto:` URL, nothing else around it. */
const URL_PATTERN = /^(?:https?:|mailto:)\S+$/i

export function isSingleUrl(text: string): boolean {
  return URL_PATTERN.test(text.trim())
}

export function normalizeLinkAddress(input: string): string | null {
  const value = input.trim()
  if (!value) return null
  // A relative path stays as it is.
  if (value.startsWith('/')) return value
  // Something that reads as a scheme (RFC 3986): allowed only if allowed.
  const scheme = /^([a-zA-Z][a-zA-Z0-9+.-]*):/.exec(value)
  if (scheme) return URL_PATTERN.test(value) ? value : null
  // No scheme: https:// goes in front.
  return `https://${value}`
}

/** The run of link mark around `pos` inside its block: the range to select
 * and the href the Link menu reports (FE§8.3 Link). Exported for tests. */
export function linkAt(
  state: EditorState,
  pos: number,
): { from: number; to: number; href: string } | null {
  const linkType = state.schema.marks.link
  if (!linkType) return null
  const $pos = state.doc.resolve(pos)
  // The nearest textblock ancestor of `pos`.
  let block: { node: import('@milkdown/kit/prose/model').Node; start: number } | null = null
  for (let depth = $pos.depth; depth >= 1; depth--) {
    const node = $pos.node(depth)
    if (node.isTextblock) {
      block = { node, start: $pos.start(depth) }
      break
    }
  }
  if (!block) return null
  const base = block.start
  let found: { from: number; to: number; href: string } | null = null
  let runStart = -1
  let runHref = ''
  let at = base
  const close = (end: number) => {
    if (runStart !== -1 && runStart <= pos && pos <= end) {
      found = { from: runStart, to: end, href: runHref }
    }
    runStart = -1
  }
  block.node.forEach((child) => {
    const mark = child.isInline ? linkType.isInSet(child.marks) : undefined
    if (mark) {
      if (runStart === -1) {
        runStart = at
        runHref = String(mark.attrs.href ?? '')
      }
    } else {
      close(at)
    }
    at += child.nodeSize
  })
  close(at)
  return found
}
