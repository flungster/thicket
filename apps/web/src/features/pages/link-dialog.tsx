import { useEffect, useState, type FormEvent } from 'react'
import { normalizeLinkAddress } from '@thicket/editor'
import { Dialog, DialogContent, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Button } from '../../components/ui/button'

/**
 * The link dialog (FE§8.4): one address field, Save and Cancel. The address
 * rule from `packages/editor` decides what passes; anything else is
 * rejected with the message the spec names.
 */
export function LinkDialog({
  open,
  initialHref = '',
  onOpenChange,
  onSave,
}: {
  open: boolean
  /** The href of the link being edited, when there is one. */
  initialHref?: string
  onOpenChange: (open: boolean) => void
  onSave: (href: string) => void
}) {
  const [value, setValue] = useState(initialHref)
  const [error, setError] = useState<string | null>(null)

  // A fresh open starts from the link being edited, with no stale error.
  useEffect(() => {
    if (open) {
      setValue(initialHref)
      setError(null)
    }
  }, [open, initialHref])

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const href = normalizeLinkAddress(value)
    if (href === null) {
      setError('Enter a web or email address')
      return
    }
    onSave(href)
    onOpenChange(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle className="mb-3 text-base font-semibold">Link</DialogTitle>
        <form onSubmit={submit} className="flex flex-col gap-3">
          <label className="flex flex-col gap-1 text-sm">
            Link address
            <Input
              value={value}
              autoFocus
              onChange={(event) => {
                setValue(event.target.value)
                setError(null)
              }}
            />
          </label>
          {error !== null && (
            <p role="alert" className="text-xs text-danger">
              {error}
            </p>
          )}
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" variant="primary">
              Save
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  )
}
