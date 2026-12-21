import { useEffect, useMemo, useRef, useState } from 'react'
import { filterEmoji } from './emoji'

export interface EmojiPickerProps {
  /** The currently chosen emoji, if any. */
  value: string | null
  onSelect: (char: string) => void
  onRemove: () => void
  onClose: () => void
}

/**
 * The emoji icon picker (M1-T13b): a search box over the curated set plus a
 * grid of choices and a remove option. No dependency; closes on Escape or an
 * outside click.
 */
export function EmojiPicker({ value, onSelect, onRemove, onClose }: EmojiPickerProps) {
  const [query, setQuery] = useState('')
  const results = useMemo(() => filterEmoji(query), [query])
  const root = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    const onPointerDown = (event: MouseEvent) => {
      if (root.current && !root.current.contains(event.target as Node)) onClose()
    }
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('mousedown', onPointerDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('mousedown', onPointerDown)
    }
  }, [onClose])

  return (
    <div
      ref={root}
      role="dialog"
      aria-label="Choose icon"
      data-testid="emoji-picker"
      className="absolute left-0 top-full z-20 mt-1 w-72 rounded-lg border border-border bg-bg p-2 shadow-lg"
    >
      <input
        autoFocus
        aria-label="Search emoji"
        data-testid="emoji-search"
        className="w-full rounded-control border border-border bg-bg px-2 py-1 text-sm text-text outline-none"
        placeholder="Search emoji"
        value={query}
        onChange={(event) => setQuery(event.target.value)}
      />
      {value !== null && (
        <button
          type="button"
          data-testid="emoji-remove"
          className="mt-1 w-full rounded-control px-2 py-1 text-left text-sm text-text-muted hover:bg-bg-hover hover:text-text"
          onClick={() => {
            onRemove()
            onClose()
          }}
        >
          Remove icon
        </button>
      )}
      <div className="mt-1 grid max-h-56 grid-cols-8 gap-0.5 overflow-y-auto">
        {results.map((entry) => (
          <button
            key={entry.char}
            type="button"
            aria-label={entry.name}
            title={entry.name}
            className="rounded-control p-1 text-lg hover:bg-bg-hover"
            onClick={() => {
              onSelect(entry.char)
              onClose()
            }}
          >
            {entry.char}
          </button>
        ))}
      </div>
      {results.length === 0 && (
        <p className="px-2 py-3 text-sm text-text-muted">No emoji match “{query}”.</p>
      )}
    </div>
  )
}
