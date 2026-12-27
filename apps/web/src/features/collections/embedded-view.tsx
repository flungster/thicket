import { useMemo } from 'react'
import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { useToast } from '../../components/ui/toast'
import { usePage } from '../pages/api'
import { useCanEdit } from '../spaces/api'
import {
  flattenRows,
  linkTitles,
  useCollectionSchema,
  useCollectionViews,
  useCreateRow,
  useViewRows,
  type SchemaProperty,
  type ViewDefinition,
} from './api'
import { columnsFromDefinition } from './columns'
import { PropertyValue, TitleCell } from './cells'
import type { FilterNode } from './filter-menu'
import { ParkedRow, useRowParking } from './parking'
import { prefillFromFilter } from './prefill'

type CollectionRow = components['schemas']['CollectionRow']
type CollectionView = components['schemas']['CollectionView']

/** COL§9: an embedded view shows up to 50 rows. */
export const EMBED_MAX_ROWS = 50

const unavailable = (
  <p className="p-2 text-sm text-text-muted" data-testid="embed-unavailable">
    This collection isn't available
  </p>
)

/**
 * EmbeddedCollectionView renders one `thicket_view` block (M5-T08b, COL§9):
 * permissions come from the collection, never from the page holding the
 * embed. A gone, trashed or unreadable collection always shows the same
 * text, without its name. The collection page carries the space id, so the
 * cells' editors and the member pickers keep working from the collection's
 * space.
 */
export function EmbeddedCollectionView({
  collectionId,
  viewId,
}: {
  collectionId: string
  viewId: string
}) {
  const pageQuery = usePage(collectionId)
  // Every failure reads the same: gone, trashed or not readable (COL§9).
  if (pageQuery.isError) return unavailable
  if (!pageQuery.data) {
    return (
      <p className="p-2 text-sm text-text-muted" data-testid="embed-loading">
        Loading…
      </p>
    )
  }
  return (
    <EmbeddedGrid
      collectionId={collectionId}
      spaceId={pageQuery.data.spaceId}
      collectionTitle={pageQuery.data.title}
      viewId={viewId}
    />
  )
}

/**
 * EmbeddedGrid resolves the view: the requested one when it exists, the
 * collection's first view otherwise with a note (COL§9 "view gone"). A
 * collection with no views has nothing to embed and reads as unavailable.
 */
function EmbeddedGrid({
  collectionId,
  spaceId,
  collectionTitle,
  viewId,
}: {
  collectionId: string
  spaceId: string
  collectionTitle: string
  viewId: string
}) {
  const viewsQuery = useCollectionViews(collectionId)
  // The views endpoint only answers collections: a plain page or a failed
  // read lands here and reads unavailable, like a gone collection.
  if (viewsQuery.isError) return unavailable
  if (viewsQuery.isLoading || !viewsQuery.data) {
    return (
      <p className="p-2 text-sm text-text-muted" data-testid="embed-loading">
        Loading…
      </p>
    )
  }
  const views = viewsQuery.data
  const requested = viewId ? views.find((view) => view.id === viewId) : undefined
  const view = requested ?? views[0]
  if (!view) return unavailable
  return (
    <EmbedBody
      key={view.id}
      collectionId={collectionId}
      spaceId={spaceId}
      collectionTitle={collectionTitle}
      view={view}
      fellBack={Boolean(viewId) && !requested}
    />
  )
}

/**
 * The compact table itself: the fixed Title column plus the view's columns,
 * at most EMBED_MAX_ROWS rows and a link to the full collection (COL§9).
 * Editing happens here; changing properties or saving the view does not, so
 * there is no column chrome. A grouped view renders its rows flat; grouping
 * is a full-collection concern.
 */
function EmbedBody({
  collectionId,
  spaceId,
  collectionTitle,
  view,
  fellBack,
}: {
  collectionId: string
  spaceId: string
  collectionTitle: string
  view: CollectionView
  fellBack: boolean
}) {
  const { canEdit } = useCanEdit(spaceId)
  const { data: schemaData } = useCollectionSchema(collectionId)
  const rowsQuery = useViewRows(collectionId, view.id)
  const { toast } = useToast()
  const createRow = useCreateRow(collectionId)

  // COL§9 caps the embed at 50 rows even when the page fetches 200; parking
  // must see every result, not only those displayed.
  const allRows = useMemo(() => flattenRows(rowsQuery.data?.pages), [rowsQuery.data])
  const rows = useMemo(() => allRows.slice(0, EMBED_MAX_ROWS), [allRows])
  const titles = useMemo(() => linkTitles(rowsQuery.data?.pages), [rowsQuery.data])
  const total = rowsQuery.data?.pages[0]?.total
  const properties = schemaData?.schema.properties ?? []
  const byKey = useMemo(() => new Map(properties.map((p) => [p.key, p])), [properties])
  const visible = columnsFromDefinition(view.definition.columns, properties)
  const visibleProperties = useMemo(
    () =>
      visible.map((column) => byKey.get(column.key)).filter((p): p is SchemaProperty => Boolean(p)),
    [visible, byKey],
  )

  // COL§3.3: an embed has no draft, so the view's saved filter rules parking;
  // rows created or edited here that miss it stay parked with live cells.
  const filterDoc = view.definition.filter as FilterNode | null | undefined
  // R6-F41: the saved form (filter, sort and groupBy) that shaped these rows.
  const definition: ViewDefinition = view.definition as ViewDefinition
  const formKey = JSON.stringify({
    filter: definition.filter ?? null,
    sort: definition.sort ?? null,
  })
  const parking = useRowParking({
    pageId: collectionId,
    rows: allRows,
    filterDoc: filterDoc ?? null,
    viewKey: view.id,
    formKey,
    loading: rowsQuery.isLoading, // R6-F41: an empty loading state is not "rows vanished".
  })
  // The parked refresh carries page links the main query no longer returns.
  const rowTitles = useMemo(() => {
    const merged = new Map(titles)
    for (const [id, name] of parking.extraTitles) if (!merged.has(id)) merged.set(id, name)
    return merged
  }, [titles, parking.extraTitles])

  return (
    <div className="flex flex-col gap-1" data-testid="embedded-view">
      {fellBack && (
        <p className="text-xs text-text-muted" data-testid="embed-view-note">
          This view no longer exists, showing the first view
        </p>
      )}
      {rowsQuery.isError ? (
        <p className="p-2 text-sm text-text-muted">Could not load rows.</p>
      ) : rowsQuery.isLoading ? (
        <p className="p-2 text-sm text-text-muted" data-testid="embed-rows-loading">
          Loading…
        </p>
      ) : (
        <>
          {canEdit && (
            <button
              type="button"
              className="self-start rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
              data-testid="embed-new-row-button"
              onClick={() => {
                // COL§3.3: the view's filter prefills the new row...
                const prefill = prefillFromFilter(filterDoc ?? null, byKey)
                createRow.mutate(
                  {
                    title: prefill.title ?? 'Untitled',
                    properties:
                      Object.keys(prefill.properties).length > 0 ? prefill.properties : undefined,
                  },
                  {
                    onError: () => toast('Could not add row'),
                    // ... and remembers the live copy so it can be parked right away.
                    onSuccess: (row) => parking.trackCreated(row as CollectionRow),
                  },
                )
              }}
            >
              + New row
            </button>
          )}
          <div className="overflow-x-auto rounded-control border border-border">
            <table className="w-full border-collapse text-left">
              <thead className="bg-bg-subtle">
                <tr>
                  <th className="border-b border-border px-2 py-1 text-xs font-semibold text-text-muted">
                    Title
                  </th>
                  {visible.map((column) => (
                    <th
                      key={column.key}
                      className="border-b border-border px-2 py-1 text-xs font-semibold text-text-muted"
                    >
                      {byKey.get(column.key)?.name ?? column.key}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.length === 0 && parking.parkedRows.length === 0 ? (
                  <tr>
                    <td
                      colSpan={visible.length + 1}
                      className="px-2 py-3 text-sm text-text-muted"
                      data-testid="embed-empty"
                    >
                      No rows yet
                    </td>
                  </tr>
                ) : (
                  <>
                    {rows.map((row) => (
                      <tr key={row.id} className="border-b border-border" data-row-id={row.id}>
                        <td className="max-w-0 truncate p-0">
                          <TitleCell row={row} />
                        </td>
                        {visible.map((column) => {
                          const property = byKey.get(column.key)
                          return (
                            <td key={column.key} className="max-w-0 truncate p-0">
                              {property ? (
                                <PropertyValue
                                  property={property}
                                  row={row}
                                  titles={rowTitles}
                                  pageId={collectionId}
                                  spaceId={spaceId}
                                  canEdit={canEdit} // COL§9: embed editing follows the collection...
                                  canManageOptions={false} // ... but option schemas are managed in place.
                                />
                              ) : null}
                            </td>
                          )
                        })}
                      </tr>
                    ))}
                    {parking.parkedRows.map((row) => (
                      <ParkedRow
                        key={row.id}
                        row={row}
                        properties={visibleProperties}
                        titles={rowTitles}
                        pageId={collectionId}
                        spaceId={spaceId}
                        canEdit={canEdit}
                        canManageOptions={false} // COL§9: embeds do not manage option schemas.
                        widthOf={() => 160} // the grid's default column width.
                      />
                    ))}
                  </>
                )}
              </tbody>
            </table>
          </div>
          <div className="flex items-center justify-between text-xs text-text-muted">
            <span className="flex items-center gap-2">
              <span data-testid="embed-row-count">
                {typeof total === 'number' && total > rows.length
                  ? `${rows.length} of ${total} rows`
                  : `${rows.length} ${rows.length === 1 ? 'row' : 'rows'}`}
              </span>
              {typeof total === 'number' && total > 10_000 && (
                <span data-testid="embed-row-count-warning">Over 10,000 rows</span>
              )}
            </span>
            <Link
              to={`/p/${collectionId}`}
              className="hover:underline"
              data-testid="embed-collection-link"
            >
              Open {collectionTitle}
            </Link>
          </div>
        </>
      )}
    </div>
  )
}
