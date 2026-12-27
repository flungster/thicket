import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { components } from '../../api/schema'
import { linkTitles, useParkedRows, type SchemaProperty } from './api'
import { PropertyValue, TitleCell } from './cells'
import type { FilterNode } from './filter-menu'

type CollectionRow = components['schemas']['CollectionRow']

/**
 * useRowParking implements COL§3.3 for one rows query (a flat view or a
 * group section): a row that was seen — or created via trackCreated — and then
 * stops matching the filter stays parked with a note until a reload or a view
 * change. The snapshots are refreshed by an unfiltered rowIds query, so the
 * cells stay live; a parked row that is trashed or deleted drops out once that
 * refresh has loaded. `extraTitles` carries the refresh's page links, which
 * the caller merges into its own titles. `formKey` is the caller's serialized
 * {filter, sort, groupBy}: changing any of them resets what is parked. While
 * `loading` the results are empty or stale, so they are never read as "rows
 * vanished" (R6-F41).
 */
export function useRowParking({
  pageId,
  rows,
  filterDoc,
  viewKey,
  formKey,
  loading = false,
}: {
  /** The collection the parked refresh reads from. */
  pageId: string | undefined
  /** This view or section's current results, flat and ordered. */
  rows: CollectionRow[]
  /** The effective filter (draft wins); null or undefined parks nothing. */
  filterDoc: FilterNode | null
  /** Changes when the view — or, for sections, its group key — changes. */
  viewKey: string | undefined
  /** The serialized form (filter, sort and groupBy) the rows were queried with. */
  formKey: string | undefined
  /** True while this query's results are loading; the effect waits. */
  loading?: boolean
}) {
  const [parked, setParked] = useState<CollectionRow[]>([])
  // Rows created here: when the filter excludes them they never reach `rows`,
  // so state holds their live copy and reruns the effect right away.
  const [created, setCreated] = useState<CollectionRow[]>([])
  const seenRef = useRef(new Map<string, CollectionRow>())

  const formRef = useRef(formKey)
  // The view (or group) the previous run evaluated; a change clears everything.
  const lastViewRef = useRef(viewKey)

  useEffect(() => {
    if (viewKey !== undefined && viewKey !== lastViewRef.current) {
      // A new view (or group): forget the lot and do not evaluate stale rows.
      lastViewRef.current = viewKey
      seenRef.current = new Map()
      setParked((prev) => (prev.length === 0 ? prev : []))
      setCreated([])
      return
    }
    if (formKey !== formRef.current) {
      // The filter, sort or grouping changed: old rows are not "edited out";
      // they belong to the previous form, so nothing is parked and seenRef
      // starts fresh. Created rows were pre-filled for the old form; forget them too.
      formRef.current = formKey
      seenRef.current = new Map()
      setParked((prev) => (prev.length === 0 ? prev : []))
      setCreated([])
      return
    }
    // While the results load, rows is empty or stale: never read it as vanished.
    if (loading) return
    const currentIds = new Set(rows.map((r) => r.id))
    if (filterDoc) {
      // Computed here, not in the updater: it runs after seenRef below has been
      // replaced. Edited-out rows come from seenRef; created ones never entered it.
      const vanished = [...seenRef.current.values()].filter((r) => !currentIds.has(r.id))
      const createdMissing = created.filter((r) => !currentIds.has(r.id))
      setParked((prev) => {
        // Parked rows stay parked until they match again; an edited-out row can sit in both
        // vanished and createdMissing, so dedupe by id across the merge.
        const kept = prev.filter((p) => !currentIds.has(p.id))
        const known = new Set(kept.map((p) => p.id)) // skipped if already kept or added...
        const fresh: CollectionRow[] = []
        for (const v of [...vanished, ...createdMissing]) {
          if (!known.has(v.id)) known.add(v.id)
          else continue // ... by an earlier copy.
          fresh.push(v)
        }
        if (fresh.length === 0 && kept.length === prev.length) return prev
        return [...kept, ...fresh]
      })
    } else {
      // Without a filter nothing is parked.
      setParked((prev) => (prev.length === 0 ? prev : []))
    }
    const seen = new Map<string, CollectionRow>()
    for (const r of rows) seen.set(r.id, r)
    seenRef.current = seen
  }, [rows, loading, formKey, filterDoc, created, viewKey])

  const parkedIds = useMemo(() => parked.map((r) => r.id), [parked])
  const refreshQuery = useParkedRows(pageId ?? '', parkedIds)

  // The snapshots stand until the refresh arrives; then live rows replace them
  // and a row the server no longer returns (trashed or deleted) is dropped.
  const parkedRows = useMemo(() => {
    const data = refreshQuery.data
    if (!data) return parked
    const byId = new Map((data.items ?? []).map((r) => [r.id, r]))
    return parked.filter((p) => byId.has(p.id)).map((p) => byId.get(p.id)!)
  }, [parked, refreshQuery.data])

  // Page links of the parked rows: the main query no longer carries them.
  const extraTitles = useMemo(
    () => linkTitles(refreshQuery.data ? [refreshQuery.data] : undefined),
    [refreshQuery.data],
  )

  const trackCreated = useCallback((row: CollectionRow) => {
    setCreated((prev) => [...prev, row]) // COL§3.3: keep the live copy...
  }, [])

  return { parkedRows, extraTitles, trackCreated }
}

/** One parked row (COL§3.3): every cell stays editable, with the note under
 *  the title in the first column. */
export function ParkedRow({
  row,
  properties,
  titles,
  pageId,
  spaceId,
  canEdit,
  widthOf,
  canManageOptions = true,
}: {
  row: CollectionRow
  properties: SchemaProperty[]
  titles: Map<string, string>
  pageId: string | undefined
  spaceId: string
  canEdit: boolean
  widthOf: (key: string) => number
  /** Without it option cells pick values but cannot manage options (COL§9). */
  canManageOptions?: boolean
}) {
  return (
    <tr data-row-id={row.id} data-parked="true" className="border-b border-border opacity-70">
      <td className="max-w-0 truncate p-0" style={{ width: 280, minWidth: 280 }}>
        <TitleCell row={row} />
        {/* The note lives in the first cell, under the title (COL§3.3). */}
        <p className="px-2 pb-1 text-xs text-text-muted" data-testid="row-filter-note">
          This row doesn't match the current filter
        </p>
      </td>
      {properties.map((property) => (
        <td
          key={property.key}
          className="max-w-0 truncate p-0"
          style={{ width: widthOf(property.key) }}
        >
          <PropertyValue
            property={property}
            row={row}
            titles={titles}
            pageId={pageId ?? ''}
            spaceId={spaceId}
            canEdit={canEdit}
            canManageOptions={canManageOptions} // COL§9: embeds pass false.
          />
        </td>
      ))}
    </tr>
  )
}
