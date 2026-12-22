import { useEffect, useRef, useState } from 'react'

/**
 * Properties panel (M3-T03b, specs/api.md §2.4): front-matter properties as
 * key/value rows under the title, edited through
 * PATCH /pages/{pageId}/properties. Values are edited as text with a
 * YAML-ish inference: `true`/`false` become booleans, numeric text becomes a
 * number, and only `tags` splits a comma-separated list.
 */

/** Infer the stored value from the text input (tags: comma-separated list). */
export function inferValue(key: string, text: string): unknown {
  if (key === 'tags') {
    return text
      .split(',')
      .map((part) => part.trim())
      .filter((part) => part !== '')
  }
  if (text === 'true') return true
  if (text === 'false') return false
  if (text.trim() !== '' && !Number.isNaN(Number(text))) return Number(text)
  return text
}

/** Display a stored value as editable text. */
export function formatValue(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (Array.isArray(value)) return value.map((entry) => String(entry)).join(', ')
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

/** `thicket` is export/import-only and never stored (markdown.md §2.1). */
const RESERVED_KEYS = new Set(['thicket'])

interface PropertyRowProps {
  /** null for a not-yet-committed new row; the key for an existing one. */
  originalKey: string | null
  initialKey: string
  initialValue: string
  onCommit: (originalKey: string | null, key: string, value: string) => void
  onRemove: (originalKey: string) => void
  onCancel: () => void
}

function PropertyRow({
  originalKey,
  initialKey,
  initialValue,
  onCommit,
  onRemove,
  onCancel,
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
      onCancel()
    }
  }

  return (
    <div ref={rowRef} className="flex items-center gap-2" data-testid="property-row">
      <input
        aria-label="Property name"
        data-testid="property-key-input"
        className="w-40 rounded-control border border-border bg-transparent px-2 py-1 text-sm"
        value={draftKey}
        onChange={(event) => setDraftKey(event.target.value)}
        onKeyDown={onKeyDown}
        onBlur={onBlur}
      />
      <input
        aria-label="Property value"
        data-testid="property-value-input"
        className="flex-1 rounded-control border border-border bg-transparent px-2 py-1 text-sm"
        value={draftValue}
        onChange={(event) => setDraftValue(event.target.value)}
        onKeyDown={onKeyDown}
        onBlur={onBlur}
      />
      {originalKey !== null && (
        <button
          type="button"
          aria-label={`Remove ${originalKey}`}
          data-testid={`property-remove-${originalKey}`}
          className="text-text-muted hover:text-text px-1 text-sm"
          // Keep focus out of the inputs so blur does not fire a commit.
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => onRemove(originalKey)}
        >
          ×
        </button>
      )}
    </div>
  )
}

interface PropertiesPanelProps {
  properties: Record<string, unknown> | undefined
  /** Sends the patch; the screen serialises it with autosave. */
  onPatch: (set: Record<string, unknown>, unset: string[]) => void
}

export function PropertiesPanel({ properties, onPatch }: PropertiesPanelProps) {
  const entries = Object.entries(properties ?? {})
  // Folded by default when there is nothing to show; open when properties exist.
  const [open, setOpen] = useState(entries.length > 0)
  const [adding, setAdding] = useState(false)

  const commit = (originalKey: string | null, key: string, value: string) => {
    setAdding(false)
    const trimmedKey = key.trim()
    if (trimmedKey === '' || RESERVED_KEYS.has(trimmedKey)) return
    const unchanged = originalKey === trimmedKey && formatValue(properties?.[trimmedKey]) === value
    if (unchanged) return
    const set: Record<string, unknown> = { [trimmedKey]: inferValue(trimmedKey, value) }
    const unset = originalKey !== null && originalKey !== trimmedKey ? [originalKey] : []
    onPatch(set, unset)
  }

  const remove = (key: string) => onPatch({}, [key])

  return (
    <div className="flex flex-col gap-2" data-testid="properties-panel">
      <button
        type="button"
        data-testid="properties-toggle"
        className="text-text-muted hover:text-text w-fit text-xs"
        onClick={() => setOpen((value) => !value)}
      >
        {open ? 'Hide properties' : `Properties${entries.length > 0 ? ` (${entries.length})` : ''}`}
      </button>
      {open && (
        <div className="flex flex-col gap-1.5">
          {entries
            .filter(([key]) => !RESERVED_KEYS.has(key))
            .map(([key, value]) => (
              <PropertyRow
                key={key}
                originalKey={key}
                initialKey={key}
                initialValue={formatValue(value)}
                onCommit={commit}
                onRemove={remove}
                onCancel={() => undefined}
              />
            ))}
          {adding ? (
            <PropertyRow
              originalKey={null}
              initialKey=""
              initialValue=""
              onCommit={commit}
              onRemove={remove}
              onCancel={() => setAdding(false)}
            />
          ) : (
            <button
              type="button"
              data-testid="property-add"
              className="text-text-muted hover:text-text w-fit text-xs"
              onClick={() => setAdding(true)}
            >
              Add property
            </button>
          )}
        </div>
      )}
    </div>
  )
}
