/**
 * Snippet renders a server snippet (search hits and backlinks): the API
 * guarantees the HTML contains only <mark> tags and escapes everything
 * else (specs/api.md §2.6). We parse the two tags into React nodes and
 * decode the entities the server emitted, so users see the text as written
 * — exactly once — and a malformed or hostile snippet can never execute
 * anything (no dangerouslySetInnerHTML).
 */

const ENTITIES: Record<string, string> = {
  '&amp;': '&',
  '&lt;': '<',
  '&gt;': '>',
  '&quot;': '"',
  '&#39;': "'",
  '&#34;': '"',
}

/** Decodes the entities the API escapes everything else into. */
function decodeEntities(text: string): string {
  return text.replace(/&(?:amp|lt|gt|quot|#39|#34);/g, (m) => ENTITIES[m])
}

export function Snippet({ text, testId = 'search-snippet' }: { text: string; testId?: string }) {
  const parts = text.split(/(<mark>|<\/mark>)/)
  let marked = false
  return (
    <span data-testid={testId}>
      {parts.map((part, i) => {
        if (part === '<mark>') {
          marked = true
          return null
        }
        if (part === '</mark>') {
          marked = false
          return null
        }
        return marked ? (
          <mark key={i} className="rounded-sm bg-accent/20 text-text">
            {decodeEntities(part)}
          </mark>
        ) : (
          <span key={i}>{decodeEntities(part)}</span>
        )
      })}
    </span>
  )
}
