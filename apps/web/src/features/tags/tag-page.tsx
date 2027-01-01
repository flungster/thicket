import { Link, useParams } from 'react-router'
import { PageIcon } from '../../components/page-icon'
import { useTagPages } from './api'

/**
 * TagPage (/tags/:name, FE§3): the pages carrying a tag, with a "Load
 * more" button that follows the cursor (API§1.3).
 */
export function TagPage() {
  const { name = '' } = useParams<{ name: string }>()
  const query = useTagPages(name)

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
            <Link
              to={`/p/${page.id}`}
              className="flex items-center gap-1.5 text-accent hover:underline"
            >
              <PageIcon icon={page.icon} isCollection={page.isCollection} />
              <span>{page.title || 'Untitled'}</span>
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
