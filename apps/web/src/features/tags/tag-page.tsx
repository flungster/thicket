import { Link, useParams } from 'react-router'
import { useInfiniteQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/**
 * TagPage (/tags/:name, FE§3): the pages carrying a tag, with a "Load
 * more" button that follows the cursor (API§1.3).
 */
export function TagPage() {
  const { name = '' } = useParams<{ name: string }>()
  const query = useInfiniteQuery({
    queryKey: queryKeys.tagPages(name),
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/tags/{name}/pages', {
          params: { path: { name }, query: pageParam ? { cursor: pageParam } : {} },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor,
  })

  const pages = query.data?.pages.flatMap((page) => page.items) ?? []

  return (
    <main className="mx-auto flex max-w-3xl flex-col gap-3 p-6" data-testid="tag-page">
      <h1 className="text-2xl font-semibold text-text" data-testid="tag-title">
        #{name}
      </h1>
      {pages.length === 0 && !query.isFetching && (
        <p className="text-sm text-text-muted">No pages with this tag.</p>
      )}
      <ul className="flex flex-col gap-1">
        {pages.map((page) => (
          <li key={page.id}>
            <Link to={`/p/${page.id}`} className="text-accent hover:underline">
              {page.title || 'Untitled'}
            </Link>
          </li>
        ))}
      </ul>
      {query.hasNextPage && (
        <button
          type="button"
          data-testid="tag-load-more"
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
