/**
 * Tag chips (M2-T09b, FE§3): the page header links the front-matter tags
 * to /tags/:name. The tags come from the saved page's properties column;
 * the parsing mirrors the server (markdown/extract.go: "tags" is a string
 * or a list, trimmed, deduplicated case-insensitively, no splitting).
 */
export function pageTags(properties: Record<string, unknown> | null | undefined): string[] {
  const raw = properties?.tags
  const names: string[] = []
  if (typeof raw === 'string') {
    names.push(raw)
  } else if (Array.isArray(raw)) {
    for (const entry of raw) {
      if (typeof entry === 'string') names.push(entry)
    }
  }
  const seen = new Set<string>()
  const out: string[] = []
  for (const name of names) {
    const trimmed = name.trim()
    const lower = trimmed.toLowerCase()
    if (trimmed === '' || seen.has(lower)) continue
    seen.add(lower)
    out.push(trimmed)
  }
  return out
}
