/** The stored form of a PAGE_LINK value: `[[Title|uuid]]` (COL§2.1). */
const PAGE_LINK_RE = /^\[\[(.*)\|([0-9a-fA-F-]{36})\]\]$/

/**
 * parsePageLink splits a stored page-link value into its title and target id.
 * The greedy middle keeps titles that contain `[`, `]` or `|`. It lives in its
 * own file so cells and link-cells share one parser without importing each other.
 */
export function parsePageLink(value: unknown): { title: string; pageId: string } | null {
  if (typeof value !== 'string') return null
  const match = PAGE_LINK_RE.exec(value)
  if (!match) return null
  return { title: match[1], pageId: match[2] }
}
