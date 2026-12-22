import { useState } from 'react'
import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { Button } from '../../components/ui/button'

/**
 * TrashPage (/trash, FE§2): deleted pages grouped by space, each with
 * restore and delete-forever (click confirmation, API§2.7).
 */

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
function TrashRow({ id, title, deletedAt }: { id: string; title: string; deletedAt: string }) {
  const queryClient = useQueryClient()
  const [confirming, setConfirming] = useState(false)
  const [busy, setBusy] = useState(false)

  const restore = () => {
    setBusy(true)
    void unwrap(api.POST('/trash/{pageId}/restore', { params: { path: { pageId: id } } }))
      .then(() => queryClient.invalidateQueries({ queryKey: queryKeys.trash }))
      .catch(() => setBusy(false))
  }
  const purge = () => {
    setBusy(true)
    void unwrap(api.DELETE('/trash/{pageId}', { params: { path: { pageId: id } } }))
      .then(() => queryClient.invalidateQueries({ queryKey: queryKeys.trash }))
      .catch(() => setBusy(false))
  }

  return (
    <li className="border-border flex items-center justify-between gap-3 border-b py-2 last:border-b-0">
      <div className="min-w-0">
        <p className="truncate text-sm text-text">{title || 'Untitled'}</p>
        <p className="text-xs text-text-muted">Deleted {formatDate(deletedAt)}</p>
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

export function TrashPage() {
  const query = useInfiniteQuery({
    queryKey: queryKeys.trash,
    queryFn: ({ pageParam }) =>
      unwrap(api.GET('/trash', { params: { query: pageParam ? { cursor: pageParam } : {} } })),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
  })

  const items = query.data?.pages.flatMap((page) => page.items) ?? []
  // Group per space, keeping the API's newest-deletion-first order.
  const groups: { spaceName: string; items: typeof items }[] = []
  for (const item of items) {
    const last = groups[groups.length - 1]
    if (last && last.spaceName === item.spaceName) last.items.push(item)
    else groups.push({ spaceName: item.spaceName, items: [item] })
  }

  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-4 p-6" data-testid="trash-page">
      <h1 className="text-2xl font-semibold text-text">Trash</h1>
      {items.length === 0 && !query.isFetching && (
        <p className="text-sm text-text-muted">Trash is empty.</p>
      )}
      {groups.map((group) => (
        <section key={group.spaceName} className="flex flex-col gap-1">
          <h2 className="text-sm font-medium text-text-muted" data-testid="trash-space">
            {group.spaceName}
          </h2>
          <ul>
            {group.items.map((item) => (
              <TrashRow key={item.id} id={item.id} title={item.title} deletedAt={item.deletedAt} />
            ))}
          </ul>
        </section>
      ))}
      {query.hasNextPage && (
        <button
          type="button"
          data-testid="trash-load-more"
          className="self-start text-sm text-accent hover:underline disabled:text-text-muted"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          Load more
        </button>
      )}
    </main>
  )
}
