/** The warning glyph shown next to values the schema rejects (COL§2.1). */
export function InvalidMark({ className = 'mr-1' }: { className?: string }) {
  return (
    <span aria-label="invalid value" className={className}>
      ⚠
    </span>
  )
}
