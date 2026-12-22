/**
 * Callout support stub (specs/markdown.md §3.3, frontend.md §6).
 *
 * M0 status: GitHub-alert blockquotes (`> [!NOTE]`) round-trip as ordinary
 * blockquotes; no styled rendering yet. The M3 implementation maps them to a
 * `thicket_callout` node with attrs { type, title } using the same
 * remark-plugin approach as the rest of the GFM preset.
 *
 * Types and the unknown-type fallback rule live here so renderers and the
 * future node agree on one definition.
 */

export const CALLOUT_TYPES = ['NOTE', 'TIP', 'IMPORTANT', 'WARNING', 'CAUTION'] as const

export type CalloutType = (typeof CALLOUT_TYPES)[number]

/** Unknown markers render as NOTE (markdown.md §3.3). */
export function calloutType(marker: string): CalloutType {
  const upper = marker.toUpperCase()
  return (CALLOUT_TYPES as readonly string[]).includes(upper) ? (upper as CalloutType) : 'NOTE'
}

/** Parse the marker line `> [!TYPE] Optional title` into parts. */
export function parseCalloutMarker(line: string): { type: CalloutType; title: string } | null {
  const match = /^\[!([A-Za-z]+)\](?:\s+(.*))?$/.exec(line.trim())
  if (!match) return null
  return { type: calloutType(match[1] as string), title: match[2] ?? '' }
}

/**
 * Rebuild the marker text `[!TYPE] Optional title` (markdown.md §3.3).
 * The raw marker is kept verbatim so unknown types serialize byte-exact
 * even though they render as NOTE.
 */
export function formatCalloutMarker(marker: string, title: string): string {
  return title ? `[!${marker}] ${title}` : `[!${marker}]`
}
