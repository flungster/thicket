import { useEffect, useState } from 'react'
import type { components } from '../../api/schema'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { SkeletonBlock } from '../../components/ui/skeleton'
import { Input } from '../../components/ui/input'
import { PageIcon } from '../../components/page-icon'
import { useSuggest } from '../search/api'
import { useCollectionViews } from './api'

type PageSummary = components['schemas']['PageSummary']
type CollectionView = components['schemas']['CollectionView']

/** What the picker resolves to: the collection and the view to embed. */
export interface CollectionViewPick {
  collectionId: string
  viewId: string
}

/**
 * The "Collection view" slash item's picker (M5-T08b, FE§6): search for a
 * collection, then pick one of its views. Suggestions come from
 * GET /pages/suggest, filtered to collections; the second step lists the
 * collection's views in tab order. Cancelling resolves to null.
 */
export function CollectionViewPickerDialog({
  open,
  onOpenChange,
  onPick,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onPick: (picked: CollectionViewPick | null) => void
}) {
  const [query, setQuery] = useState('')
  const [collection, setCollection] = useState<PageSummary | null>(null)
  const { data: suggestions } = useSuggest(query)
  const collections = (suggestions ?? []).filter((page) => page.isCollection)
  const viewsQuery = useCollectionViews(collection?.id)

  // A fresh open starts from the search step.
  useEffect(() => {
    if (!open) {
      setQuery('')
      setCollection(null)
    }
  }, [open])

  const close = (picked: CollectionViewPick | null) => {
    onPick(picked)
    onOpenChange(false)
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md" data-testid="embed-picker">
        <DialogTitle>
          {collection ? `Insert view of ${collection.title}` : 'Insert collection view'}
        </DialogTitle>
        <DialogDescription>
          {collection ? 'Pick a view of the collection.' : 'Pick a collection to embed.'}
        </DialogDescription>
        {collection ? (
          <ViewStep
            views={viewsQuery.data ?? []}
            isLoading={viewsQuery.isLoading}
            onPick={(viewId) => close({ collectionId: collection.id, viewId })}
            onBack={() => setCollection(null)}
          />
        ) : (
          <CollectionStep
            query={query}
            onQueryChange={setQuery}
            collections={collections}
            onPick={setCollection}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function CollectionStep({
  query,
  onQueryChange,
  collections,
  onPick,
}: {
  query: string
  onQueryChange: (query: string) => void
  collections: PageSummary[]
  onPick: (collection: PageSummary) => void
}) {
  return (
    <div className="flex flex-col gap-2">
      <Input
        placeholder="Search collections"
        value={query}
        onChange={(event) => onQueryChange(event.target.value)}
        data-testid="embed-pick-search"
        autoFocus
      />
      <div className="flex max-h-60 flex-col gap-1 overflow-y-auto">
        {query && collections.length === 0 && (
          <p className="px-1 py-2 text-sm text-text-muted" data-testid="embed-pick-empty">
            No collections found
          </p>
        )}
        {collections.map((page) => (
          <button
            key={page.id}
            type="button"
            className="flex items-center gap-1.5 rounded-control px-2 py-1 text-left text-sm hover:bg-bg-subtle"
            data-testid="embed-pick-collection"
            onClick={() => onPick(page)}
          >
            <PageIcon icon={page.icon} isCollection={page.isCollection} />
            <span className="truncate">{page.title || 'Untitled'}</span>
          </button>
        ))}
      </div>
    </div>
  )
}

function ViewStep({
  views,
  isLoading,
  onPick,
  onBack,
}: {
  views: CollectionView[]
  isLoading: boolean
  onPick: (viewId: string) => void
  onBack: () => void
}) {
  return (
    <div className="flex flex-col gap-2">
      <div className="flex max-h-60 flex-col gap-1 overflow-y-auto">
        {isLoading ? (
          <div className="px-1 py-2" role="status" aria-label="Loading">
            <span className="sr-only">Loading…</span>
            <SkeletonBlock className="h-4 w-1/2" />
          </div>
        ) : views.length === 0 ? (
          <p className="px-1 py-2 text-sm text-text-muted" data-testid="embed-pick-no-views">
            This collection has no views
          </p>
        ) : (
          views.map((view) => (
            <button
              key={view.id}
              type="button"
              className="rounded-control px-2 py-1 text-left text-sm hover:bg-bg-subtle"
              data-testid="embed-pick-view"
              data-view-id={view.id}
              onClick={() => onPick(view.id)}
            >
              {view.name}
            </button>
          ))
        )}
      </div>
      <button
        type="button"
        className="self-start text-xs text-text-muted hover:text-text"
        onClick={onBack}
        data-testid="embed-pick-back"
      >
        Back
      </button>
    </div>
  )
}
