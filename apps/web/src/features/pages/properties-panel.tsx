import { useState } from 'react'
import { PropertyRow } from './property-row'

/**
 * Properties panel (M3-T03b, specs/api.md §2.4): front-matter properties as
 * key/value rows under the title, edited through
 * PATCH /pages/{pageId}/properties. Values are edited as text with a
 * YAML-ish inference: `true`/`false` become booleans, numeric text becomes a
 * number, and only `tags` splits a comma-separated list.
 */

const isScalar = (value: unknown) => value === null || typeof value !== 'object'

/** Lists of plain values are edited as "a, b"; anything else as JSON. */
function isCommaList(value: unknown): value is unknown[] {
  return (
    Array.isArray(value) && value.every((entry) => isScalar(entry) && !String(entry).includes(','))
  )
}

function splitList(text: string): string[] {
  return text
    .split(',')
    .map((part) => part.trim())
    .filter((part) => part !== '')
}

function inferScalar(text: string): unknown {
  if (text === 'true') return true
  if (text === 'false') return false
  if (text.trim() !== '' && !Number.isNaN(Number(text))) return Number(text)
  return text
}

/**
 * Infer the stored value from the text input, keeping the shape the property
 * had before. Undefined means the text does not fit that shape.
 */
export function inferValue(key: string, text: string, previous?: unknown): unknown {
  if (key === 'tags') return splitList(text)
  if (isCommaList(previous)) {
    const parts = splitList(text)
    const strings = previous.every((entry) => typeof entry === 'string')
    return strings ? parts : parts.map(inferScalar)
  }
  if (!isScalar(previous)) {
    try {
      const parsed: unknown = JSON.parse(text)
      return isScalar(parsed) ? undefined : parsed
    } catch {
      return undefined
    }
  }
  return inferScalar(text)
}

/** Display a stored value as editable text. */
export function formatValue(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (isCommaList(value)) return value.map((entry) => String(entry)).join(', ')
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
  // Folded when there is nothing to show and open when properties exist, also
  // ones that arrive later, until the user chooses.
  const [chosen, setOpen] = useState<boolean | null>(null)
  const open = chosen ?? entries.length > 0
  const [adding, setAdding] = useState(false)
  const [invalid, setInvalid] = useState<string | null>(null)

  const commit = (originalKey: string | null, key: string, value: string) => {
    setAdding(false)
    const trimmedKey = key.trim()
    if (trimmedKey === '' || RESERVED_KEYS.has(trimmedKey)) return
    const previous = properties?.[originalKey ?? trimmedKey]
    const untouched = originalKey !== null && formatValue(previous) === value
    setInvalid(null)
    if (untouched && originalKey === trimmedKey) return
    // A renamed key keeps its value exactly.
    const next = untouched ? previous : inferValue(trimmedKey, value, previous)
    if (next === undefined) {
      setInvalid(trimmedKey)
      return
    }
    const set: Record<string, unknown> = { [trimmedKey]: next }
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
        onClick={() => setOpen(!open)}
      >
        {open ? 'Hide properties' : `Properties${entries.length > 0 ? ` (${entries.length})` : ''}`}
      </button>
      {open && (
        <div className="border-border flex flex-col gap-1.5 border-y py-3">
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
          {invalid !== null && (
            <p role="alert" className="text-xs text-danger">
              Not saved. “{invalid}” needs valid JSON.
            </p>
          )}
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
