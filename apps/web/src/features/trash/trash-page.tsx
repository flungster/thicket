import { useTrash } from './api'
import { TrashRow } from './trash-row'

/**
 * TrashPage (/trash, FE§2): deleted pages grouped by space, each with
 * restore and delete-forever (click confirmation, API§2.7).
 */

export function TrashPage() {
  const query = useTrash()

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
