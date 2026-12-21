import { useState, type FormEvent } from 'react'
import { useNavigate } from 'react-router'
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '../../components/ui/dialog'
import { useCreateSpace } from './api'
import { useToast } from '../../components/ui/toast'

/** CreateSpaceDialog opens a modal with a name field and creates a space. */
export function CreateSpaceDialog({
  onCreated,
  triggerLabel = '+',
  testId = 'create-space',
}: {
  onCreated?: (id: string) => void
  triggerLabel?: string
  testId?: string
}) {
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const createSpace = useCreateSpace()
  const { toast } = useToast()
  const navigate = useNavigate()

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const trimmed = name.trim()
    if (!trimmed) return
    createSpace.mutate(
      { name: trimmed },
      {
        onSuccess: (space) => {
          toast('Space created', space.name)
          setName('')
          setOpen(false)
          if (onCreated) onCreated(space.id)
          else navigate(`/s/${space.slug}`)
        },
        onError: () => toast('Could not create space'),
      },
    )
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <button
          type="button"
          className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
          aria-label="Create space"
          data-testid={testId}
        >
          {triggerLabel}
        </button>
      </DialogTrigger>
      <DialogContent>
        <DialogTitle className="mb-3 text-base font-semibold">New space</DialogTitle>
        <form onSubmit={submit} className="flex flex-col gap-3">
          <label className="flex flex-col gap-1 text-sm">
            Name
            <input
              className="rounded-control border border-border bg-bg px-2 py-1.5"
              value={name}
              autoFocus
              maxLength={100}
              onChange={(event) => setName(event.target.value)}
            />
          </label>
          <button
            type="submit"
            className="self-end rounded-control bg-accent px-3 py-1.5 text-sm text-white disabled:opacity-50"
            disabled={!name.trim() || createSpace.isPending}
          >
            Create
          </button>
        </form>
      </DialogContent>
    </Dialog>
  )
}
