import { useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { Input } from '../../../components/ui/input'
import { PageIcon } from '../../../components/page-icon'
import { useSearch } from '../api'
import { Snippet } from '../../../components/snippet'

/**
 * SearchPage shows the full-text results for /search?q= (frontend.md §2,
 * specs/api.md §2.6): ranked hits with space name and <mark>-only
 * snippets, plus cursor paging via "Load more".
 */
export function SearchPage() {
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const spaceId = params.get('spaceId') ?? undefined
  const { data, isLoading, isFetchingNextPage, hasNextPage, fetchNextPage } = useSearch(q, spaceId)

  const items = data?.pages.flatMap((page) => page.items) ?? []

  return (
    <div className="mx-auto w-full max-w-3xl p-6" data-testid="search-page">
      <h1 className="mb-4 text-xl font-semibold text-text">Search</h1>
      {/* Keyed so a new query from ⌘K fills the box. */}
      <SearchBox key={q} initial={q} onSearch={(next) => setParams({ q: next })} />
      {q === '' ? (
        <p className="text-sm text-text-muted">
          Type a query in the search box or press ⌘K to search pages.
        </p>
      ) : (
        <>
          <p className="mb-4 text-sm text-text-muted" data-testid="search-summary">
            {isLoading
              ? 'Searching…'
              : `${items.length} result${items.length === 1 ? '' : 's'} for “${q}”`}
          </p>
          <ol className="flex flex-col gap-4">
            {items.map((hit) => (
              <li key={hit.page.id} className="flex flex-col gap-1">
                <Link
                  to={`/p/${hit.page.id}`}
                  className="flex items-center gap-1.5 text-base text-accent hover:underline"
                >
                  <PageIcon icon={hit.page.icon} isCollection={hit.page.isCollection} />
                  <span>{hit.page.title || 'Untitled'}</span>
                </Link>
                <span className="text-xs text-text-muted">{hit.spaceName}</span>
                {hit.snippet !== '' && (
                  <span className="text-sm text-text-muted">
                    <Snippet text={hit.snippet} />
                  </span>
                )}
              </li>
            ))}
          </ol>
          {!isLoading && items.length === 0 && (
            <p className="text-sm text-text-muted">No pages match “{q}”.</p>
          )}
          {hasNextPage && (
            <button
              type="button"
              className="mt-6 rounded-control border border-border px-3 py-1.5 text-sm text-text hover:bg-bg-hover disabled:opacity-50"
              disabled={isFetchingNextPage}
              onClick={() => void fetchNextPage()}
            >
              Load more
            </button>
          )}
        </>
      )}
    </div>
  )
}

function SearchBox({ initial, onSearch }: { initial: string; onSearch: (q: string) => void }) {
  const [value, setValue] = useState(initial)
  return (
    <form
      role="search"
      className="mb-4"
      onSubmit={(event) => {
        event.preventDefault()
        onSearch(value.trim())
      }}
    >
      <Input
        type="search"
        aria-label="Search"
        className="w-full"
        value={value}
        onChange={(event) => setValue(event.target.value)}
      />
    </form>
  )
}
