import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { deriveKey, useSaveSchema, type PropertyType, type SchemaDoc } from './api'

/** The ten types of ref_property_type; options exist for three of them (COL§2). */
export const PROPERTY_TYPES: { key: PropertyType; label: string }[] = [
  { key: 'TEXT', label: 'Text' },
  { key: 'NUMBER', label: 'Number' },
  { key: 'SELECT', label: 'Select' },
  { key: 'MULTI_SELECT', label: 'Multi-select' },
  { key: 'STATUS', label: 'Status' },
  { key: 'DATE', label: 'Date' },
  { key: 'CHECKBOX', label: 'Checkbox' },
  { key: 'URL', label: 'URL' },
  { key: 'PERSON', label: 'Person' },
  { key: 'PAGE_LINK', label: 'Page link' },
]

export const WITH_OPTIONS = new Set<PropertyType>(['SELECT', 'MULTI_SELECT', 'STATUS'])

/** STATUS starts with the default options every UI-created status has (COL§2). */
export const STATUS_DEFAULTS = [
  { value: 'Todo', color: 'GRAY' },
  { value: 'Doing', color: 'BLUE' },
  { value: 'Done', color: 'GREEN' },
]

/**
 * AddColumnDialog appends a schema property: name plus type, all ten types
 * offered. The key is derived client-side per COL§2 and the whole schema is
 * PUT under the schema's If-Match.
 */
export function AddColumnDialog({
  pageId,
  schema,
  etag,
  onClose,
  onError,
  onAdded,
}: {
  pageId: string
  schema: SchemaDoc
  etag: string
  onClose: () => void
  onError: (message: string) => void
  /** Called with the new key after the schema PUT succeeds, so the grid can show it. */
  onAdded?: (key: string) => void
}) {
  const [name, setName] = useState('')
  const [type, setType] = useState<PropertyType>('TEXT')
  const [error, setError] = useState<string | null>(null)
  const saveSchema = useSaveSchema(pageId)

  const submit = () => {
    const trimmed = name.trim()
    if (trimmed === '' || trimmed.length > 100) {
      setError('Name must be 1–100 characters.')
      return
    }
    const key = deriveKey(trimmed, new Set(schema.properties.map((p) => p.key)))
    const property = {
      key,
      name: trimmed,
      type,
      ...(WITH_OPTIONS.has(type) ? { options: type === 'STATUS' ? STATUS_DEFAULTS : [] } : {}),
    }
    saveSchema.mutate(
      { schema: { properties: [...schema.properties, property] }, etag },
      {
        onSuccess: () => {
          onAdded?.(key) // the grid adds it to its layout (R6-F23)...
          onClose()
        },
        onError: (err: Error) => {
          setError(err.message)
          onError(err.message)
        },
      },
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogTitle>New column</DialogTitle>
        <DialogDescription>
          The column name decides its key; keys cannot change later.
        </DialogDescription>
        <div className="mt-4 flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="column-name">Name</Label>
            <Input
              id="column-name"
              value={name}
              data-testid="column-name"
              autoFocus
              onChange={(event) => setName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') submit()
              }}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="column-type">Type</Label>
            <select
              id="column-type"
              className="rounded-control border border-border bg-bg px-2 py-1.5 text-sm"
              data-testid="column-type"
              value={type}
              onChange={(event) => setType(event.target.value as PropertyType)}
            >
              {PROPERTY_TYPES.map((t) => (
                <option key={t.key} value={t.key}>
                  {t.label}
                </option>
              ))}
            </select>
          </div>
          {error && <p className="text-sm text-danger">{error}</p>}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button data-testid="column-create" onClick={submit}>
            Add column
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
