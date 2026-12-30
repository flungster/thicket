import { TriangleAlert } from 'lucide-react'

/** The warning icon shown next to values the schema rejects (COL§2.1). */
export function InvalidMark({ className = 'mr-1' }: { className?: string }) {
  return (
    <span aria-label="invalid value" className={className}>
      <TriangleAlert className="inline h-3.5 w-3.5 text-danger" aria-hidden />
    </span>
  )
}
