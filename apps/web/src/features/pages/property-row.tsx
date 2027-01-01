import { X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { IconTip } from '../../components/ui/tooltip'

interface PropertyRowProps {
  /** null for a not-yet-committed new row; the key for an existing one. */
  originalKey: string | null
  initialKey: string
  initialValue: string
  onCommit: (originalKey: string | null, key: string, value: string) => void
  onRemove: (originalKey: string) => void
  onCancel: () => void
  readOnly?: boolean
}

export function PropertyRow({
  originalKey,
  initialKey,
  initialValue,
  onCommit,
  onRemove,
  onCancel,
  readOnly = false,
}: PropertyRowProps) {
  const [draftKey, setDraftKey] = useState(initialKey)
  const [draftValue, setDraftValue] = useState(initialValue)
  const rowRef = useRef<HTMLDivElement>(null)
  // A save from source mode can change the value under an existing row.
  useEffect(() => setDraftValue(initialValue), [initialValue])

  const commit = () => {
    onCommit(originalKey, draftKey, draftValue)
  }
  // Focus moving between the row's own inputs must not commit half an edit;
  // only leaving the row (or Enter) commits.
  const onBlur = (event: React.FocusEvent) => {
    if (rowRef.current?.contains(event.relatedTarget as Node | null)) return
    commit()
  }
  const onKeyDown = (event: React.KeyboardEvent) => {
    if (event.key === 'Enter') {
      event.preventDefault()
      commit()
    }
    if (event.key === 'Escape') {
      setDraftKey(initialKey)
      setDraftValue(initialValue)
      onCancel()
    }
  }

  return (
    <div ref={rowRef} className="flex items-center gap-2" data-testid="property-row">
      <input
        aria-label="Property name"
        data-testid="property-key-input"
        className="w-40 rounded-control bg-transparent px-2 py-1 text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent"
        value={draftKey}
        readOnly={readOnly}
        onChange={(event) => setDraftKey(event.target.value)}
        onKeyDown={onKeyDown}
        onBlur={onBlur}
      />
      <input
        aria-label="Property value"
        data-testid="property-value-input"
        className="flex-1 rounded-control bg-transparent px-2 py-1 text-sm outline-none focus-visible:ring-2 focus-visible:ring-accent"
        value={draftValue}
        readOnly={readOnly}
        onChange={(event) => setDraftValue(event.target.value)}
        onKeyDown={onKeyDown}
        onBlur={onBlur}
      />
      {originalKey !== null && !readOnly && (
        <IconTip label={`Remove ${originalKey}`}>
          <button
            type="button"
            aria-label={`Remove ${originalKey}`}
            data-testid={`property-remove-${originalKey}`}
            className="text-text-muted hover:text-text px-1 text-sm"
            // Keep focus out of the inputs so blur does not fire a commit.
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => onRemove(originalKey)}
          >
            <X className="h-3.5 w-3.5" aria-hidden />
          </button>
        </IconTip>
      )}
    </div>
  )
}
