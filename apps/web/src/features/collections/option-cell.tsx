import { useState } from 'react'
import type { components } from '../../api/schema'
import { Input } from '../../components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import { cn } from '../../lib/cn'
import {
  useCollectionSchema,
  useOptionUsage,
  useSaveSchema,
  useSetProperty,
  useUnsetProperty,
  type SchemaOption,
  type SchemaProperty,
} from './api'

type CollectionRow = components['schemas']['CollectionRow']

/**
 * optionColorClasses maps the ref_option_color keys to the Tailwind values
 * FE§4 allows: `<hue>-100 bg / 800 text` light, `<hue>-900 / 200` dark.
 */
const optionColorClasses: Record<string, string> = {
  GRAY: 'bg-gray-100 text-gray-800 dark:bg-gray-900 dark:text-gray-200',
  BROWN: 'bg-stone-100 text-stone-800 dark:bg-stone-900 dark:text-stone-200',
  ORANGE: 'bg-orange-100 text-orange-800 dark:bg-orange-900 dark:text-orange-200',
  YELLOW: 'bg-amber-100 text-amber-800 dark:bg-amber-900 dark:text-amber-200',
  GREEN: 'bg-green-100 text-green-800 dark:bg-green-900 dark:text-green-200',
  BLUE: 'bg-blue-100 text-blue-800 dark:bg-blue-900 dark:text-blue-200',
  PURPLE: 'bg-purple-100 text-purple-800 dark:bg-purple-900 dark:text-purple-200',
  PINK: 'bg-pink-100 text-pink-800 dark:bg-pink-900 dark:text-pink-200',
  RED: 'bg-red-100 text-red-800 dark:bg-red-900 dark:text-red-200',
}

const OPTION_COLORS = Object.keys(optionColorClasses)

/** validOptionValue: 1–100 chars, no commas (they separate CSV values, COL§2). */
function validOptionValue(value: string) {
  const trimmed = value.trim()
  return trimmed !== '' && trimmed.length <= 100 && !trimmed.includes(',')
}

/**
 * OptionCell is the SELECT / MULTI_SELECT / STATUS cell (M5-T05c): a chip
 * per selected value, and a popover that picks, toggles, creates, renames
 * and deletes options. Multi-select stores a list; the others a string.
 * Values without an option are kept and shown greyed (COL§2.1).
 */
export function OptionCell({
  property,
  row,
  pageId,
  canEdit = true,
  canManageOptions = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  pageId: string
  canEdit?: boolean
  /** Without it the cell picks values but cannot manage options (COL§9). */
  canManageOptions?: boolean
}) {
  const options = property.options ?? []
  const raw = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)
  const multi = property.type === 'MULTI_SELECT'
  // Strings and list entries both count; anything else (a number, an object)
  // is invalid but kept, and shows as its text.
  const selected: string[] = Array.isArray(raw)
    ? raw.filter((v): v is string => typeof v === 'string')
    : typeof raw === 'string' && raw !== ''
      ? [raw]
      : []
  const displayValues: string[] =
    selected.length > 0 ? selected : raw != null && raw !== '' ? [String(raw)] : []

  const [open, setOpen] = useState(false)
  const setProperty = useSetProperty(pageId, row.id) // per-row scope (R6-F24)...
  const unsetProperty = useUnsetProperty(pageId, row.id) // ... shared with the other cells of this row.

  const toggle = (value: string) => {
    const has = selected.includes(value)
    if (!multi) {
      if (has) {
        void unsetProperty.mutate({ rowId: row.id, version: row.version, key: property.key })
      } else {
        void setProperty.mutate({
          rowId: row.id,
          version: row.version,
          key: property.key,
          value,
        })
      }
      setOpen(false)
      return
    }
    const next = has ? selected.filter((v) => v !== value) : [...selected, value]
    if (next.length === 0) {
      void unsetProperty.mutate({ rowId: row.id, version: row.version, key: property.key })
    } else {
      void setProperty.mutate({
        rowId: row.id,
        version: row.version,
        key: property.key,
        value: next,
      })
    }
  }

  if (!canEdit) {
    // Viewers see the chips but no popover or option management (R6-F26).
    return (
      <div
        data-testid={`cell-${property.key}`}
        data-invalid={invalid || undefined}
        className={cn(
          'flex w-full items-center gap-1 truncate px-2 py-1 text-left text-sm',
          invalid && 'outline outline-1 -outline-offset-1 outline-danger',
        )}
      >
        {invalid && (
          <span aria-label="invalid value" className="mr-1">
            ⚠
          </span>
        )}
        {displayValues.map((value) => (
          <OptionChip key={value} value={value} options={options} />
        ))}
      </div>
    )
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          data-testid={`cell-${property.key}`}
          data-invalid={invalid || undefined}
          className={cn(
            'flex w-full items-center gap-1 truncate px-2 py-1 text-left text-sm',
            invalid && 'outline outline-1 -outline-offset-1 outline-danger',
          )}
        >
          {invalid && (
            <span aria-label="invalid value" className="mr-1">
              ⚠
            </span>
          )}
          {/* Unknown values are kept and shown greyed (COL§2.1). */}
          {displayValues.map((value) => (
            <OptionChip key={value} value={value} options={options} />
          ))}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-64">
        <OptionEditor
          property={property}
          pageId={pageId}
          selected={selected}
          onToggle={toggle}
          canManageOptions={canManageOptions}
        />
      </PopoverContent>
    </Popover>
  )
}

/** OptionChip shows one value: the option's color, or greyed when unknown. */
function OptionChip({ value, options }: { value: string; options: SchemaOption[] }) {
  const option = options.find((o) => o.value === value)
  return (
    <span
      className={cn(
        'truncate rounded px-1.5 py-0.5 text-xs',
        option
          ? (optionColorClasses[option.color] ?? optionColorClasses.GRAY)
          : 'bg-bg-subtle text-text-muted',
      )}
      data-testid={`option-chip-${value}`}
    >
      {value}
    </span>
  )
}

/**
 * OptionEditor is the popover body: the option list with pick, rename and
 * delete, plus a create row. Schema edits go through PUT under If-Match;
 * a rename also carries optionRenames so the server job reaches the rows
 * (COL§2.3).
 */
function OptionEditor({
  property,
  pageId,
  selected,
  onToggle,
  canManageOptions = true,
}: {
  property: SchemaProperty
  pageId: string
  selected: string[]
  onToggle: (value: string) => void
  /** Without it picking works, but create, rename and delete are hidden (COL§9). */
  canManageOptions?: boolean
}) {
  const [newName, setNewName] = useState('')
  const [newColor, setNewColor] = useState('GRAY')
  const [renaming, setRenaming] = useState<string | null>(null)
  const [renameDraft, setRenameDraft] = useState('')
  const [deleting, setDeleting] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const schemaQuery = useCollectionSchema(pageId)
  const saveSchema = useSaveSchema(pageId)
  // COL§2: the delete dialog counts rows holding this value; MULTI_SELECT stores a list, so membership is CONTAINS.
  const multi = property.type === 'MULTI_SELECT'
  const usageFilter = deleting
    ? { property: property.key, op: multi ? 'CONTAINS' : 'EQ', value: deleting }
    : null
  const usage = useOptionUsage(pageId, usageFilter)

  const schema = schemaQuery.data?.schema
  const etag = schemaQuery.data?.etag ?? ''

  const saveOptions = (
    options: SchemaOption[],
    optionRenames?: { key: string; from: string; to: string }[],
  ) => {
    if (!schema) return
    const properties = schema.properties.map((p) =>
      p.key === property.key ? { ...p, options } : p,
    )
    saveSchema.mutate(
      { schema: { properties }, etag, optionRenames },
      { onError: (err: Error) => setError(err.message) },
    )
  }

  const create = () => {
    if (!validOptionValue(newName)) {
      setError('Options need 1–100 characters and no commas.')
      return
    }
    if ((property.options ?? []).some((o) => o.value === newName.trim())) {
      setError('That option already exists.')
      return
    }
    setError(null)
    setNewName('')
    saveOptions([...(property.options ?? []), { value: newName.trim(), color: newColor }])
  }

  const rename = (from: string) => {
    const to = renameDraft.trim()
    setRenaming(null)
    if (!validOptionValue(to) || to === from) return
    setError(null)
    saveOptions(
      (property.options ?? []).map((o) => (o.value === from ? { ...o, value: to } : o)),
      [{ key: property.key, from, to }],
    )
  }

  const remove = (value: string) => {
    setDeleting(null)
    setError(null)
    // The option goes; the rows keep their value and show it greyed (COL§2).
    saveOptions((property.options ?? []).filter((o) => o.value !== value))
  }

  return (
    <div className="flex flex-col gap-1" data-testid="option-editor">
      {(property.options ?? []).map((option) =>
        renaming === option.value ? (
          <div key={option.value} className="flex items-center gap-1">
            <Input
              className="h-7 flex-1"
              autoFocus
              value={renameDraft}
              aria-label={`Rename option ${option.value}`}
              data-testid="option-rename-input"
              onChange={(event) => setRenameDraft(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') rename(option.value)
                if (event.key === 'Escape') setRenaming(null)
              }}
              onBlur={() => rename(option.value)}
            />
          </div>
        ) : deleting === option.value ? (
          <div
            key={option.value}
            className="flex items-center justify-between gap-2 rounded px-1 py-1 text-sm"
            data-testid="option-delete-confirm"
          >
            <span className="text-text-muted">
              {usage.data ?? '…'} rows use “{option.value}”. Keep the value?
            </span>
            <div className="flex gap-1">
              <button
                type="button"
                className="rounded px-1.5 py-0.5 text-xs text-text-muted hover:text-text"
                onClick={() => setDeleting(null)}
              >
                Cancel
              </button>
              <button
                type="button"
                className="rounded px-1.5 py-0.5 text-xs text-danger"
                data-testid="option-delete-yes"
                onClick={() => remove(option.value)}
              >
                Remove
              </button>
            </div>
          </div>
        ) : (
          <div key={option.value} className="group flex items-center gap-1">
            <button
              type="button"
              className="flex flex-1 items-center gap-2 rounded px-1 py-1 text-left text-sm hover:bg-bg-hover"
              data-testid={`option-${option.value}`}
              onClick={() => onToggle(option.value)}
            >
              <span className="w-4 text-xs text-accent">
                {selected.includes(option.value) ? '✓' : ''}
              </span>
              <OptionChip value={option.value} options={[option]} />
            </button>
            {canManageOptions && (
              <>
                <button
                  type="button"
                  aria-label={`Rename option ${option.value}`}
                  className="rounded px-1 text-xs text-text-muted opacity-0 hover:text-text group-hover:opacity-100"
                  data-testid={`option-rename-${option.value}`}
                  onClick={() => {
                    setRenameDraft(option.value)
                    setRenaming(option.value)
                  }}
                >
                  ✎
                </button>
                <button
                  type="button"
                  aria-label={`Delete option ${option.value}`}
                  className="rounded px-1 text-xs text-text-muted opacity-0 hover:text-danger group-hover:opacity-100"
                  data-testid={`option-delete-${option.value}`}
                  onClick={() => setDeleting(option.value)}
                >
                  ✕
                </button>
              </>
            )}
          </div>
        ),
      )}
      {error && <p className="text-xs text-danger">{error}</p>}
      {canManageOptions && (
        <div className="mt-1 flex items-center gap-1 border-t border-border pt-2">
          <Input
            className="h-7 flex-1"
            placeholder="New option"
            aria-label="New option name"
            data-testid="option-new-name"
            value={newName}
            onChange={(event) => setNewName(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Enter') create()
            }}
          />
          <select
            className="h-7 rounded-control border border-border bg-bg px-1 text-xs"
            aria-label="New option color"
            data-testid="option-new-color"
            value={newColor}
            onChange={(event) => setNewColor(event.target.value)}
          >
            {OPTION_COLORS.map((color) => (
              <option key={color} value={color}>
                {color.charAt(0) + color.slice(1).toLowerCase()}
              </option>
            ))}
          </select>
          <button
            type="button"
            className="rounded-control border border-border px-2 py-1 text-xs hover:bg-bg-hover"
            data-testid="option-create"
            onClick={create}
          >
            Add
          </button>
        </div>
      )}
    </div>
  )
}
