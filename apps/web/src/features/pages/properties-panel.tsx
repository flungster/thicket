import { useState } from 'react'
import { PropertyRow } from './property-row'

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

interface PropertiesPanelProps {
  properties: Record<string, unknown> | undefined
  /** Sends the patch; the screen serialises it with autosave. */
  onPatch: (set: Record<string, unknown>, unset: string[]) => void
  readOnly?: boolean
}

export function PropertiesPanel({ properties, onPatch, readOnly = false }: PropertiesPanelProps) {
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
                readOnly={readOnly}
              />
            ))}
          {readOnly ? null : adding ? (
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
