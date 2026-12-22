import { useEffect, useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { api, unwrap } from '../../api/client'
import { DiffView } from './diff-view'

/**
 * Page history drawer (M3-T05b, frontend.md §5 ⌘⇧H): the page's revisions,
 * newest first; selecting one previews a diff against the current content
 * and restores it (a normal save) after confirmation.
 */

interface RevisionSummary {
  id: string
  pageVersion: number
  title: string
  author: { id: string; displayName: string } | null
  createdAt: string
}

interface Revision extends RevisionSummary {
  frontmatterRaw: string
  contentMd: string
}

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
}

export function HistoryDrawer({
  pageId,
  open,
  onClose,
  currentContent,
  version,
  onRestored,
}: HistoryDrawerProps) {
  const [revisions, setRevisions] = useState<RevisionSummary[] | null>(null)
  const [error, setError] = useState(false)
  const [selected, setSelected] = useState<Revision | null>(null)
  const [confirming, setConfirming] = useState(false)
  const [restoring, setRestoring] = useState(false)

  // Load the list each time the drawer opens.
  useEffect(() => {
    if (!open) return
    setRevisions(null)
    setSelected(null)
    setConfirming(false)
    setError(false)
    void unwrap(api.GET('/pages/{pageId}/revisions', { params: { path: { pageId } } }))
      .then((list) => setRevisions(list.items))
      .catch(() => setError(true))
  }, [open, pageId])

  const select = (revisionId: string) => {
    setSelected(null)
    setConfirming(false)
    void unwrap(
      api.GET('/pages/{pageId}/revisions/{revisionId}', {
        params: { path: { pageId, revisionId } },
      }),
    ).then(setSelected)
  }

  const restore = () => {
    if (!selected) return
    setRestoring(true)
    void unwrap(
      api.POST('/pages/{pageId}/revisions/{revisionId}/restore', {
        params: {
          path: { pageId, revisionId: selected.id },
          header: { 'If-Match': `"${version}"` },
        },
      }),
    )
      .then(() => {
        setRestoring(false)
        onClose()
        onRestored()
      })
      .catch(() => {
        setRestoring(false)
        setError(true)
      })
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
            {revisions === null && !error && <p className="text-sm text-text-muted">Loading…</p>}
            {error && revisions === null && (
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
                <span className="text-text-muted block text-xs">
                  {formatDate(revision.createdAt)}
                  {revision.author ? ` · ${revision.author.displayName}` : ''}
                </span>
              </button>
            ))}
          </div>
          <div className="flex min-h-40 flex-col gap-2 overflow-y-auto">
            {selected === null && (
              <p className="text-sm text-text-muted">Select a version to preview it.</p>
            )}
            {selected !== null && (
              <>
                <DiffView oldText={currentContent} newText={selected.contentMd} />
                <div className="flex items-center justify-end gap-2">
                  {confirming ? (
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
