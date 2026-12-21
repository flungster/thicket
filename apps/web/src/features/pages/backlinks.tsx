import { useState } from 'react'
import { Link } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { Snippet } from '../../components/snippet'

/**
 * BacklinksSection (FE§3): a collapsed "Backlinks (N)" toggle below the
 * page body that expands into the list of linking pages with their
 * snippets. The snippet is server-escaped HTML with only <mark> tags; the
 * shared Snippet component decodes it to literal text.
 */
export function BacklinksSection({ pageId }: { pageId: string }) {
  const [open, setOpen] = useState(false)
  const { data } = useQuery({
    queryKey: queryKeys.backlinks(pageId),
    queryFn: () =>
      unwrap(api.GET('/pages/{pageId}/backlinks', { params: { path: { pageId } } })).then(
        (res) => res.items,
      ),
  })
  const items = data ?? []
  if (items.length === 0) return null

  return (
    <section className="mt-6 border-t border-border pt-3" data-testid="backlinks-section">
      <button
        type="button"
        data-testid="backlinks-toggle"
        className="text-sm text-text-muted hover:text-text"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
      >
        Backlinks ({items.length}) {open ? '▾' : '▸'}
      </button>
      {open && (
        <ul className="mt-2 flex flex-col gap-2" data-testid="backlinks-list">
          {items.map((item) => (
            <li key={item.page.id}>
              <Link
                to={`/p/${item.page.id}`}
                className="text-sm text-accent hover:underline"
                data-testid={`backlink-${item.page.id}`}
              >
                {item.page.title || 'Untitled'}
              </Link>
              {item.snippet && (
                <p className="text-sm text-text-muted">
                  <Snippet text={item.snippet} testId="backlink-snippet" />
                </p>
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
