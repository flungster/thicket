import { useEffect, useState } from 'react'
import type { components } from '../../api/schema'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { cn } from '../../lib/cn'
import { CollectionGrid } from './grid'
import { FilterMenu, pruneFilter, type FilterNode } from './filter-menu'
import { CsvImportDialog } from './import-dialog'
import { GroupMenu, SortMenu, type SortKey } from './view-toolbar'
import {
  exportViewCsv,
  useCollectionSchema,
  useCollectionViews,
  useCreateView,
  useDeleteView,
  useRenameView,
  useSaveViewDefinition,
} from './api'
import { useCanEdit } from '../spaces/api'

type CollectionView = components['schemas']['CollectionView']

/**
 * The view tab strip of a collection page (FE§3): tabs pick the view, "+"
 * creates one (its type is fixed at creation), a double click renames the
 * tab and the active tab's ✕ deletes it after confirming. The panel renders
 * the view's content; the table grid arrives with M5-T05b, so for now it is
 * an empty framed area.
 */
export function ViewTabs({ pageId, spaceId }: { pageId: string; spaceId: string }) {
  const { data: views, isLoading } = useCollectionViews(pageId)
  const { data: schemaData } = useCollectionSchema(pageId) // types for pruneFilter.
  const { canEdit } = useCanEdit(spaceId)
  const { toast } = useToast()
  const [activeId, setActiveId] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameDraft, setRenameDraft] = useState('')
  const [deleting, setDeleting] = useState<CollectionView | null>(null)
  const [importing, setImporting] = useState(false)

  const createView = useCreateView(pageId)
  const renameView = useRenameView(pageId)
  const deleteView = useDeleteView(pageId)

  const active = views?.find((view) => view.id === activeId) ?? views?.[0]

  // Draft of the view's filter/sort/groupBy: null until an editor or viewer
  // changes one, then a partial definition the grid queries with (COL§3.2).
  const [draft, setDraft] = useState<Record<string, unknown> | null>(null)
  useEffect(() => setDraft(null), [active?.id])
  const effective = active ? { ...active.definition, ...(draft ?? {}) } : null
  // The menu edits the unpruned draft; queries, groups and saves get a filter
  // without dead conditions or empty groups (R6-F33).
  const queried = effective
    ? {
        ...effective,
        filter: pruneFilter(effective.filter as FilterNode | null, schemaData?.schema.properties),
      }
    : null
  const saveView = useSaveViewDefinition(pageId, active?.id ?? '') // one queue per view (R6-F24).

  const submitRename = (view: CollectionView) => {
    setRenamingId(null)
    const name = renameDraft.trim()
    if (!name || name === view.name) return
    renameView.mutate({ view, name }, { onError: () => toast('Could not rename view') })
  }

  return (
    <div className="flex flex-col gap-3" data-testid="view-tabs">
      <div
        role="tablist"
        aria-label="Views"
        className="flex items-center gap-1 border-b border-border"
      >
        {isLoading && <span className="px-2 py-1 text-sm text-text-muted">Loading…</span>}
        {views?.map((view) =>
          renamingId === view.id ? (
            <Input
              key={view.id}
              className="w-40"
              value={renameDraft}
              aria-label="View name"
              data-testid="view-rename-input"
              autoFocus
              onChange={(event) => setRenameDraft(event.target.value)}
              onBlur={() => submitRename(view)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') submitRename(view)
                if (event.key === 'Escape') setRenamingId(null)
              }}
            />
          ) : (
            <button
              key={view.id}
              type="button"
              role="tab"
              aria-selected={view.id === active?.id}
              title={canEdit ? 'Double-click to rename' : undefined} // viewers cannot rename (R6-F26).
              data-testid={`view-tab-${view.name}`}
              className={cn(
                'rounded-t-control px-3 py-1.5 text-sm',
                view.id === active?.id
                  ? 'border border-b-0 border-border bg-bg text-text'
                  : 'text-text-muted hover:text-text',
              )}
              onClick={() => setActiveId(view.id)}
              onDoubleClick={
                // renaming needs edit rights too (R6-F26).
                canEdit
                  ? () => {
                      setRenameDraft(view.name)
                      setRenamingId(view.id)
                    }
                  : undefined
              }
            >
              {view.name}
            </button>
          ),
        )}
        {canEdit && ( // view management is hidden for viewers (R6-F26)...
          <button
            type="button"
            className="rounded px-1.5 py-1 text-text-muted hover:text-text"
            aria-label="New view"
            data-testid="new-view-button"
            onClick={() => setCreating(true)}
          >
            +
          </button>
        )}
        {active && canEdit && (views?.length ?? 0) > 1 && (
          <button
            type="button"
            className="rounded px-1.5 py-1 text-text-muted hover:text-danger"
            aria-label={`Delete view ${active.name}`}
            data-testid="delete-view-button"
            onClick={() => setDeleting(active)}
          >
            ✕
          </button>
        )}
        {active && (
          <div className="ml-auto flex items-center gap-1">
            {canEdit && (
              <button
                type="button"
                className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
                aria-label="Import CSV"
                data-testid="import-csv-button"
                onClick={() => setImporting(true)}
              >
                Import CSV
              </button>
            )}
            <button
              type="button"
              className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
              aria-label="Export CSV"
              data-testid="export-csv-button"
              onClick={() => {
                exportViewCsv(active).catch(() => toast('Could not export view'))
              }}
            >
              Export CSV
            </button>
          </div>
        )}
      </div>

      <div role="tabpanel" data-testid="view-panel" className="min-h-24">
        {active &&
          (active.type === 'TABLE' ? (
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-2">
                <FilterMenu
                  pageId={pageId}
                  spaceId={spaceId}
                  filter={effective?.filter as FilterNode | null | undefined}
                  onChange={(filter) => {
                    // An emptied filter is set to null, not dropped: the
                    // override replaces the whole definition, so a missing
                    // key would fall back to the saved view's filter.
                    setDraft({ ...(draft ?? {}), filter: filter ?? null })
                  }}
                />
                <GroupMenu
                  pageId={pageId}
                  groupBy={(effective?.groupBy as string | null | undefined) ?? null}
                  onChange={(groupBy) => setDraft({ ...(draft ?? {}), groupBy: groupBy ?? null })}
                />
                <SortMenu
                  pageId={pageId}
                  sort={(effective?.sort as SortKey[] | undefined) ?? []}
                  onChange={(sort) => setDraft({ ...(draft ?? {}), sort })}
                />
                {draft && (
                  <>
                    <span className="text-xs text-text-muted" data-testid="unsaved-indicator">
                      Unsaved changes
                    </span>
                    {canEdit && (
                      <button
                        type="button"
                        className="rounded-control border border-border px-2 py-1 text-xs hover:text-text"
                        data-testid="save-view-button"
                        onClick={() =>
                          saveView.mutate(
                            { view: active, definition: queried ?? {} }, // pruned (R6-F33).
                            {
                              onSuccess: () => setDraft(null),
                              onError: () => toast('Could not save the view'),
                            },
                          )
                        }
                      >
                        Save to view
                      </button>
                    )}
                    <button
                      type="button"
                      className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
                      data-testid="reset-view-button"
                      onClick={() => setDraft(null)}
                    >
                      Reset
                    </button>
                  </>
                )}
              </div>
              <CollectionGrid
                pageId={pageId}
                spaceId={spaceId}
                view={active}
                canEdit={canEdit}
                override={draft ? queried : undefined} // pruned for query/groups (R6-F33).
              />
            </div>
          ) : (
            // Board rendering arrives with the board view task.
            <p className="rounded-control border border-border p-4 text-sm text-text-muted">
              {active.name}
            </p>
          ))}
      </div>

      {importing && <CsvImportDialog pageId={pageId} onClose={() => setImporting(false)} />}

      {creating && (
        <NewViewDialog
          defaultName={`View ${(views?.length ?? 0) + 1}`}
          onClose={() => setCreating(false)}
          onCreate={(body) =>
            createView.mutate(body, {
              onSuccess: (view) => {
                setCreating(false)
                setActiveId(view.id)
              },
              onError: () => toast('Could not create view'),
            })
          }
        />
      )}

      <Dialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <DialogContent>
          <DialogTitle>Delete view?</DialogTitle>
          <DialogDescription>
            The view "{deleting?.name}" is removed. Its rows stay in the collection.
          </DialogDescription>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setDeleting(null)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              data-testid="confirm-delete-view"
              onClick={() => {
                if (!deleting) return
                deleteView.mutate(deleting.id, {
                  onSuccess: () => {
                    setDeleting(null)
                    if (activeId === deleting.id) setActiveId(null)
                  },
                  onError: () => toast('Could not delete view'),
                })
              }}
            >
              Delete view
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </div>
  )
}

/** NewViewDialog names a view and fixes its type; the type never changes later. */
function NewViewDialog({
  defaultName,
  onClose,
  onCreate,
}: {
  defaultName: string
  onClose: () => void
  onCreate: (body: components['schemas']['CollectionViewCreateRequest']) => void
}) {
  const [name, setName] = useState(defaultName)
  const [type, setType] = useState<'TABLE' | 'BOARD'>('TABLE')

  const submit = () => {
    const trimmed = name.trim()
    if (!trimmed) return
    onCreate({ name: trimmed, type })
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogTitle>New view</DialogTitle>
        <DialogDescription>The view type is fixed once the view is created.</DialogDescription>
        <div className="mt-4 flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="new-view-name">Name</Label>
            <Input
              id="new-view-name"
              value={name}
              data-testid="new-view-name"
              autoFocus
              onChange={(event) => setName(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') submit()
              }}
            />
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="new-view-type">Type</Label>
            <select
              id="new-view-type"
              className="rounded-control border border-border bg-bg px-2 py-1.5 text-sm"
              data-testid="new-view-type"
              value={type}
              onChange={(event) => setType(event.target.value as 'TABLE' | 'BOARD')}
            >
              <option value="TABLE">Table</option>
              <option value="BOARD">Board</option>
            </select>
          </div>
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={onClose}>
            Cancel
          </Button>
          <Button data-testid="create-view-submit" onClick={submit}>
            Create view
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
