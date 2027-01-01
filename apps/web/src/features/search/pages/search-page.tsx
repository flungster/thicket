import { useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router'
import { Input } from '../../../components/ui/input'
import { PageIcon } from '../../../components/page-icon'
import { useSearch } from '../api'
import { useSpaces } from '../../spaces/api'
import { useTags } from '../../tags/api'
import { readFilters, updatedAfterFor } from './filters'
import { Snippet } from '../../../components/snippet'

const selectClass =
  'rounded-control border border-border-strong bg-raised px-2 py-1.5 text-sm text-text'

/**
 * SearchPage shows the full-text results for /search?q= (frontend.md §2,
 * specs/api.md §2.6): ranked hits with space name and <mark>-only
 * snippets, plus cursor paging via "Load more". The space, tag and updated
 * filters (V1.2-T12) live in the address, so a filtered search survives a
 * reload and combines with the query.
 */
export function SearchPage() {
  const [params, setParams] = useSearchParams()
  const q = params.get('q') ?? ''
  const filters = readFilters(params)
  // Fixed when the filter is chosen: it is part of the query key, so a time
  // taken on every render would never let the search settle.
  const updatedAfter = useMemo(
    () => updatedAfterFor(filters.updated, new Date()),
    [filters.updated],
  )
  const { data, isLoading, isFetchingNextPage, hasNextPage, fetchNextPage } = useSearch(q, {
    spaceId: filters.spaceId,
    tag: filters.tag,
    updatedAfter,
  })
  const spaces = useSpaces().data ?? []
  const tags = useTags().data ?? []

  const items = data?.pages.flatMap((page) => page.items) ?? []

  /** Changes one filter, keeping the query and the other filters. The live
   * address is the base, not the hook's params: react-router computes a
   * functional update against the params snapshot of the current render, so
   * two changes before a re-render would both start from the same state and
   * the second would silently drop the first. */
  function setFilter(key: 'spaceId' | 'tag' | 'updated', value: string) {
    const next = new URLSearchParams(window.location.search)
    if (value === '') next.delete(key)
    else next.set(key, value)
    setParams(next)
  }

  return (
    <div className="mx-auto w-full max-w-3xl p-6" data-testid="search-page">
      <h1 className="mb-4 text-xl font-semibold text-text">Search</h1>
      {/* Keyed so a new query from ⌘K fills the box. */}
      <SearchBox
        key={q}
        initial={q}
        onSearch={(next) => {
          // The live address, not the render's params: see setFilter.
          const params = new URLSearchParams(window.location.search)
          params.set('q', next)
          setParams(params)
        }}
      />
      {q !== '' && (
        <div className="mb-4 flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1.5 text-sm text-text-muted">
            Space
            <select
              aria-label="Space filter"
              className={selectClass}
              data-testid="filter-space"
              value={filters.spaceId ?? ''}
              onChange={(event) => setFilter('spaceId', event.target.value)}
            >
              <option value="">Any space</option>
              {spaces.map((space) => (
                <option key={space.id} value={space.id}>
                  {space.name}
                </option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-1.5 text-sm text-text-muted">
            Tag
            <select
              aria-label="Tag filter"
              className={selectClass}
              data-testid="filter-tag"
              value={filters.tag ?? ''}
              onChange={(event) => setFilter('tag', event.target.value)}
            >
              <option value="">Any tag</option>
              {tags.map((tag) => (
                <option key={tag.name} value={tag.name}>
                  {tag.name} ({tag.pageCount})
                </option>
              ))}
            </select>
          </label>
          <label className="flex items-center gap-1.5 text-sm text-text-muted">
            Updated
            <select
              aria-label="Updated filter"
              className={selectClass}
              data-testid="filter-updated"
              value={filters.updated}
              onChange={(event) => setFilter('updated', event.target.value)}
            >
              <option value="">Any time</option>
              <option value="today">Today</option>
              <option value="week">Past week</option>
              <option value="month">Past month</option>
            </select>
          </label>
        </div>
      )}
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
