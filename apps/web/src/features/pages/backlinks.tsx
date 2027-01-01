import { ChevronDown, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import { useBacklinks } from './api'
import { PageIcon } from '../../components/page-icon'
import { Snippet } from '../../components/snippet'

/**
 * BacklinksSection (FE§3): a collapsed "Backlinks (N)" toggle below the
 * page body that expands into the list of linking pages with their
 * snippets. The snippet is server-escaped HTML with only <mark> tags; the
 * shared Snippet component decodes it to literal text.
 */
export function BacklinksSection({ pageId }: { pageId: string }) {
  const [open, setOpen] = useState(false)
  const { data } = useBacklinks(pageId)
  const items = data ?? []
  if (items.length === 0) return null

  return (
    <section className="mt-6 border-t border-border pt-3" data-testid="backlinks-section">
      <button
        type="button"
        data-testid="backlinks-toggle"
        className="flex items-center gap-1 text-sm text-text-muted hover:text-text"
        aria-expanded={open}
        onClick={() => setOpen((value) => !value)}
      >
        Backlinks ({items.length})
        {open ? (
          <ChevronDown className="h-3.5 w-3.5" aria-hidden />
        ) : (
          <ChevronRight className="h-3.5 w-3.5" aria-hidden />
        )}
      </button>
      {open && (
        <ul className="mt-2 flex flex-col gap-2" data-testid="backlinks-list">
          {items.map((item) => (
            <li key={item.page.id}>
              <Link
                to={`/p/${item.page.id}`}
                className="flex items-center gap-1.5 text-sm text-accent hover:underline"
                data-testid={`backlink-${item.page.id}`}
              >
                <PageIcon icon={item.page.icon} isCollection={item.page.isCollection} />
                <span>{item.page.title || 'Untitled'}</span>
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
