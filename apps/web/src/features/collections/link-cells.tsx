import { useState } from 'react'
import type { components } from '../../api/schema'
import { ApiError } from '../../api/client'
import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import { cn } from '../../lib/cn'
import { useSuggest } from '../search/api'
import { useSpaceMembers } from '../spaces/api'
import { parsePageLink } from './page-link'
import { useSetProperty, useUnsetProperty, type SchemaProperty } from './api'

type CollectionRow = components['schemas']['CollectionRow']
type PageSummary = components['schemas']['PageSummary']

/**
 * PersonCell is the PERSON cell (M5-T05c-3): a popover lists the space's
 * members by username; picking stores the username (COL§2.1 — the UI writes
 * a single username), picking the set one again clears it.
 */
export function PersonCell({
  property,
  row,
  pageId,
  spaceId,
  canEdit = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  pageId: string
  spaceId: string
  canEdit?: boolean
}) {
  const value = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)
  const members = useSpaceMembers(spaceId)
  const setProperty = useSetProperty(pageId, row.id) // per-row scope (R6-F24)...
  const unsetProperty = useUnsetProperty(pageId, row.id) // ... like every other cell.
  const [open, setOpen] = useState(false)

  const current = typeof value === 'string' ? value : null

  const pick = (username: string) => {
    setOpen(false)
    if (username === current) {
      void unsetProperty.mutate({ rowId: row.id, version: row.version, key: property.key })
      return
    }
    void setProperty.mutate({
      rowId: row.id,
      version: row.version,
      key: property.key,
      value: username,
    })
  }

  if (!canEdit) {
    // Viewers see the username but no picker (R6-F26).
    return (
      <div data-testid={`cell-${property.key}`} data-invalid={invalid || undefined}>
        <span className="block truncate px-2 py-1 text-sm text-text">
          {invalid && (
            <span aria-label="invalid value" className="mr-1">
              ⚠
            </span>
          )}
          {current ?? (value == null ? '' : String(value))}
        </span>
      </div>
    )
  }

  return (
    <div data-testid={`cell-${property.key}`} data-invalid={invalid || undefined}>
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger asChild>
          <button
            type="button"
            className={cn(
              'w-full truncate px-2 py-1 text-left text-sm text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
              invalid && 'outline outline-1 -outline-offset-1 outline-danger',
            )}
            aria-label={property.name}
          >
            {invalid && (
              <span aria-label="invalid value" className="mr-1">
                ⚠
              </span>
            )}
            {current ?? (value == null ? '' : String(value))}
          </button>
        </PopoverTrigger>
        <PopoverContent className="w-48 p-1">
          {members.isLoading && <p className="px-2 py-1 text-sm text-text-muted">Loading…</p>}
          {(members.data ?? []).map((member) => {
            const username = member.user.username
            if (!username) return null
            return (
              <button
                key={member.user.id}
                type="button"
                className={cn(
                  'flex w-full items-center gap-2 rounded px-2 py-1 text-left text-sm hover:bg-bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                  username === current && 'text-accent',
                )}
                data-testid={`person-${username}`}
                onClick={() => pick(username)}
              >
                <span className="w-3 text-xs">{username === current ? '✓' : ''}</span>
                {username}
              </button>
            )
          })}
        </PopoverContent>
      </Popover>
    </div>
  )
}

/**
 * PageLinkCell is the PAGE_LINK cell (M5-T05c-3): typing filters
 * GET /pages/suggest and picking stores `[[Title|uuid]]` (COL§2.1); the
 * display resolves the id through the query's pageLinks and shows the
 * target's current title, or "No access" when it is gone or unreadable.
 */
export function PageLinkCell({
  property,
  row,
  titles,
  pageId,
  canEdit = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  titles: Map<string, string>
  pageId: string
  canEdit?: boolean
}) {
  const value = row.properties[property.key]
  const invalid = row.invalid.includes(property.key)
  const setProperty = useSetProperty(pageId, row.id) // per-row scope (R6-F24)...
  const unsetProperty = useUnsetProperty(pageId, row.id) // ... shared with "Clear" (R6-F44).

  const link = parsePageLink(value) // [[Title|uuid]] (COL§2.1).
  const currentTitle = link ? (titles.get(link.pageId) ?? 'No access') : null

  const [query, setQuery] = useState<string | null>(null)
  // Suggest runs through TanStack Query; it retries and caches per term. (R6-F52)
  const suggest = useSuggest(query?.trim() ?? '')
  const results = suggest.data ?? []
  const [open, setOpen] = useState(false)

  const pick = (page: PageSummary) => {
    setOpen(false)
    setQuery(null)
    void setProperty.mutate({
      rowId: row.id,
      version: row.version,
      key: property.key,
      value: `[[${page.title}|${page.id}]]`,
    })
  }

  if (!canEdit) {
    // Viewers see the linked title but no search picker (R6-F26).
    return (
      <div data-testid={`cell-${property.key}`} data-invalid={invalid || undefined}>
        <span className="block truncate px-2 py-1 text-sm text-text">
          {invalid && (
            <span aria-label="invalid value" className="mr-1">
              ⚠
            </span>
          )}
          {currentTitle ?? (link === null && value == null ? '' : String(value ?? ''))}
        </span>
      </div>
    )
  }

  return (
    // The trigger is a plain button: Radix owns open/close, and the query
    // resets whenever the popover closes. The search input lives in the
    // content, so nothing swaps under the anchor while it is open.
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) setQuery(null) // the query resets whenever the popover closes.
      }}
    >
      <div
        data-testid={`cell-${property.key}`}
        data-invalid={invalid || undefined}
        className={cn(
          'px-1 py-0.5',
          invalid && 'outline outline-1 -outline-offset-1 outline-danger',
        )}
      >
        <PopoverTrigger asChild>
          <button
            type="button"
            className="w-full truncate px-1 py-0.5 text-left text-sm text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            aria-label={property.name}
          >
            {invalid && (
              <span aria-label="invalid value" className="mr-1">
                ⚠
              </span>
            )}
            {currentTitle ?? (link === null && value == null ? '' : String(value ?? ''))}
          </button>
        </PopoverTrigger>
      </div>
      <PopoverContent className="w-56 p-1">
        <input
          className="w-full rounded-sm border border-accent bg-bg px-1 py-0.5 text-sm outline-none"
          aria-label={`${property.name} search`}
          autoFocus
          data-testid="link-query"
          value={query ?? ''}
          placeholder="Search pages"
          onChange={(event) => setQuery(event.target.value)}
        />
        {suggest.isError ? ( // the server message explains why nothing came back. (R6-F52)
          <p className="px-2 py-1 text-sm text-danger" data-testid="link-suggest-error">
            {suggest.error instanceof ApiError ? suggest.error.message : 'Search failed'}
          </p>
        ) : (
          results.length === 0 && (
            <p className="px-2 py-1 text-sm text-text-muted">No pages found</p>
          )
        )}
        {results.map((page) => (
          <button
            key={page.id}
            type="button"
            className="block w-full truncate rounded px-2 py-1 text-left text-sm hover:bg-bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid={`link-${page.title}`}
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => pick(page)}
          >
            {page.title || 'Untitled'}
          </button>
        ))}
        {/* The stored link can be cleared without picking another (R6-F44). */}
        {link && (
          <button
            type="button"
            className="block w-full truncate rounded px-2 py-1 text-left text-sm text-text-muted hover:text-danger focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid="link-clear"
            onMouseDown={(event) => event.preventDefault()} // Radix would close on blur first.
            onClick={() => {
              setOpen(false)
              void unsetProperty.mutate({ rowId: row.id, version: row.version, key: property.key })
            }}
          >
            Clear
          </button>
        )}
      </PopoverContent>
    </Popover>
  )
}
