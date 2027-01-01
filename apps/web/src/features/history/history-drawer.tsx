import { useEffect, useState } from 'react'
import { ApiError } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { useRestoreRevision, useRevision, useRevisions } from './api'
import { DiffView } from './diff-view'

/**
 * Page history drawer (M3-T05b, frontend.md §5 ⌘⇧H): the page's revisions,
 * newest first; selecting one previews a diff against the current content
 * and restores it (a normal save) after confirmation.
 */

function formatDate(iso: string): string {
  const date = new Date(iso)
  return date.toLocaleString(undefined, {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

function restoreErrorMessage(error: unknown): string {
  if (!(error instanceof ApiError)) return 'Could not restore.'
  if (error.status === 409) return 'This page was changed elsewhere. Reload it, then restore.'
  if (error.status === 403) return 'You can no longer edit this page.'
  return error.message
}

interface HistoryDrawerProps {
  pageId: string
  open: boolean
  onClose: () => void
  /** Current editor content; the diff previews restoring over it. */
  currentContent: string
  /** Current page version, the If-Match of the restore. */
  version: number
  /** Called after a successful restore so the screen reloads. */
  onRestored: () => void
  /** False for viewers: history can be read but not restored. */
  canRestore?: boolean
}

export function HistoryDrawer({
  pageId,
  open,
  onClose,
  currentContent,
  version,
  onRestored,
  canRestore = true,
}: HistoryDrawerProps) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [confirming, setConfirming] = useState(false)
  const list = useRevisions(pageId, open)
  const revisions = list.data?.pages.flatMap((page) => page.items) ?? null
  const selected = useRevision(pageId, selectedId).data ?? null
  const restoreRevision = useRestoreRevision(pageId)
  const restoring = restoreRevision.isPending

  // Each opening starts with nothing selected.
  useEffect(() => {
    if (!open) return
    setSelectedId(null)
    setConfirming(false)
  }, [open, pageId])

  const select = (revisionId: string) => {
    restoreRevision.reset()
    setSelectedId(revisionId)
    setConfirming(false)
  }

  const restore = () => {
    if (!selected) return
    restoreRevision.mutate(
      { revisionId: selected.id, version },
      {
        onSuccess: () => {
          onClose()
          onRestored()
        },
      },
    )
  }

  return (
    <Dialog open={open} onOpenChange={(next) => !next && onClose()}>
      <DialogContent className="max-w-3xl">
        <DialogTitle>Page history</DialogTitle>
        <DialogDescription className="sr-only">
          Restore an earlier version of this page.
        </DialogDescription>
        <div className="mt-3 grid max-h-[70vh] grid-cols-[220px_1fr] gap-3">
          <div className="overflow-y-auto" data-testid="history-list">
            {revisions === null && !list.isError && (
              <p className="text-sm text-text-muted">Loading…</p>
            )}
            {list.isError && revisions === null && (
              <p className="text-sm text-text-muted">Could not load history.</p>
            )}
            {revisions?.map((revision) => (
              <button
                key={revision.id}
                type="button"
                data-testid={`history-item-${revision.pageVersion}`}
                className={`w-full rounded-control px-2 py-1.5 text-left text-sm hover:bg-bg-hover ${
                  selected?.id === revision.id ? 'bg-bg-hover' : ''
                }`}
                onClick={() => select(revision.id)}
              >
                <span className="block">v{revision.pageVersion}</span>
                <span className="font-mono text-text-muted block text-xs">
                  {formatDate(revision.createdAt)}
                  {revision.author ? ` · ${revision.author.displayName}` : ''}
                </span>
              </button>
            ))}
            {list.hasNextPage && (
              <Button
                variant="ghost"
                disabled={list.isFetchingNextPage}
                onClick={() => void list.fetchNextPage()}
              >
                Load more
              </Button>
            )}
          </div>
          <div className="flex min-h-40 flex-col gap-2 overflow-y-auto">
            {selected === null && (
              <p className="text-sm text-text-muted">Select a version to preview it.</p>
            )}
            {selected !== null && (
              <>
                <DiffView oldText={currentContent} newText={selected.contentMd} />
                {restoreRevision.error && (
                  <p role="alert" className="text-xs text-danger">
                    {restoreErrorMessage(restoreRevision.error)}
                  </p>
                )}
                <div className="flex items-center justify-end gap-2">
                  {!canRestore ? null : confirming ? (
                    <>
                      <span className="text-sm" data-testid="history-confirm-text">
                        Replace the current content with v{selected.pageVersion}?
                      </span>
                      <Button variant="ghost" onClick={() => setConfirming(false)}>
                        Cancel
                      </Button>
                      <Button
                        data-testid="history-restore-confirm"
                        disabled={restoring}
                        onClick={restore}
                      >
                        Restore
                      </Button>
                    </>
                  ) : (
                    <Button
                      variant="ghost"
                      data-testid="history-restore"
                      onClick={() => setConfirming(true)}
                    >
                      Restore v{selected.pageVersion}
                    </Button>
                  )}
                </div>
              </>
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
