/**
 * Snippet renders a search snippet: the API guarantees the HTML contains
 * only <mark> tags (everything else escaped, specs/api.md §2.6). We parse
 * the two tags into React nodes instead of injecting HTML, so a malformed
 * or hostile snippet can never execute anything.
 */

export function Snippet({ text }: { text: string }) {
  const parts = text.split(/(<mark>|<\/mark>)/)
  let marked = false
  return (
    <span data-testid="search-snippet">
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
            {part}
          </mark>
        ) : (
          <span key={i}>{part}</span>
        )
      })}
    </span>
  )
}
