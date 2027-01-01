import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { usePurgeTrashed, useRestoreTrashed } from './api'

function formatDate(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

/** One row: restore, or the two-step delete-forever confirmation. */
export function TrashRow({
  id,
  title,
  deletedAt,
}: {
  id: string
  title: string
  deletedAt: string
}) {
  const [confirming, setConfirming] = useState(false)
  const restoreTrashed = useRestoreTrashed()
  const purgeTrashed = usePurgeTrashed()
  // Success keeps the buttons disabled until the refetched list drops the row.
  const busy = [restoreTrashed, purgeTrashed].some((m) => m.isPending || m.isSuccess)
  const restore = () => restoreTrashed.mutate(id)
  const purge = () => purgeTrashed.mutate(id)

  return (
    <li className="border-border flex items-center justify-between gap-3 border-b py-2 last:border-b-0">
      <div className="min-w-0">
        <p className="truncate text-sm text-text">{title || 'Untitled'}</p>
        <p className="font-mono text-xs text-text-muted">Deleted {formatDate(deletedAt)}</p>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {confirming ? (
          <>
            <span className="text-sm text-text-muted" data-testid={`trash-confirm-${id}`}>
              Delete forever?
            </span>
            <Button variant="ghost" disabled={busy} onClick={() => setConfirming(false)}>
              Cancel
            </Button>
            <Button
              variant="ghost"
              data-testid={`trash-purge-confirm-${id}`}
              className="text-danger"
              disabled={busy}
              onClick={purge}
            >
              Delete
            </Button>
          </>
        ) : (
          <>
            <Button
              variant="ghost"
              data-testid={`trash-restore-${id}`}
              disabled={busy}
              onClick={restore}
            >
              Restore
            </Button>
            <Button
              variant="ghost"
              data-testid={`trash-purge-${id}`}
              className="text-danger"
              disabled={busy}
              onClick={() => setConfirming(true)}
            >
              Delete forever
            </Button>
          </>
        )}
      </div>
    </li>
  )
}
