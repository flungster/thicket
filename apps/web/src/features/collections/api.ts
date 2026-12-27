import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { InfiniteData, QueryClient, QueryKey } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { ApiError, api, toApiError, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { useToast } from '../../components/ui/toast'
import { createPage } from '../pages/api'
import type { FilterNode } from './filter-menu' // type-only: filter-menu imports this file at runtime.

/** The latest version the server answered with, per record (R6-F24). */
const rowVersions = new Map<string, number>() // page id -> version
const viewVersions = new Map<string, number>() // view id -> version

/** rememberVersion keeps the highest server-answered version of one record. */
function rememberVersion(map: Map<string, number>, id: string, version: unknown): void {
  if (typeof version === 'number' && Number.isFinite(version)) {
    map.set(id, Math.max(map.get(id) ?? 0, version))
  }
}

/** sendVersion sends the higher of the caller's and the tracked version. */
function sendVersion(map: Map<string, number>, id: string, caller: number): number {
  return Math.max(caller, map.get(id) ?? 0)
}

/**
 * updateCachedRow writes one row's properties into every cached view query of a
 * page and returns an undo for it. A quick write lands in the cache at once, so
 * the next pick builds on the pending value; a failed write puts every copy back.
 */
function updateCachedRow(
  qc: QueryClient,
  pageId: string,
  rowId: string,
  nextProperties: (properties: Record<string, unknown>) => Record<string, unknown>,
): (() => void) | undefined {
  const root = queryKeys.collectionViews(pageId) // every view cache of this collection...
  const restored: { key: QueryKey; properties: Record<string, unknown> }[] = []
  for (const [key, data] of qc.getQueriesData({ queryKey: root })) {
    const infinite = data as InfiniteData<CollectionQueryResponse> | undefined // rows queries only...
    if (!infinite?.pages) continue
    let old: Record<string, unknown> | undefined // what the first copy held...
    const pages = infinite.pages.map((page) => ({
      ...page,
      items: page.items.map((row) => {
        if (row.id !== rowId) return row // every cached copy of the row...
        old = old ?? { ...row.properties } // remembers its value...
        return { ...row, properties: nextProperties(row.properties) } // gets the pending one...
      }),
    }))
    if (old === undefined) continue // this view does not show the row...
    restored.push({ key, properties: old }) // ... so a failure can undo it...
    qc.setQueryData(key, { ...infinite, pages }) // the pending value is published...
  }
  if (restored.length === 0) return undefined // nothing cached: nothing to undo...
  return () => {
    // a failure puts every copy back...
    for (const saved of restored) {
      const data = qc.getQueryData(saved.key) as InfiniteData<CollectionQueryResponse> | undefined
      if (!data?.pages) continue // it may be gone by then...
      qc.setQueryData(saved.key, {
        ...data,
        pages: data.pages.map((page) => ({
          ...page,
          items: page.items.map((row) =>
            row.id === rowId ? { ...row, properties: saved.properties } : row,
          ),
        })),
      })
    }
  }
}

/** The toast shown when a quick edit cannot be saved (R6-F24). */
const SAVE_ERROR_TOAST = 'Could not save the change'

/** The toast shown when a schema save hits a stale ETag (R6-F35). */
const SCHEMA_CONFLICT_TOAST = 'The collection changed since you loaded it; try again.'

type CollectionView = components['schemas']['CollectionView']
type ViewCreate = components['schemas']['CollectionViewCreateRequest']
type CollectionRow = components['schemas']['CollectionRow']
type CollectionQueryResponse = components['schemas']['CollectionQueryResponse']

/** The ten property types of ref_property_type (COL§2). */
export type PropertyType =
  | 'TEXT'
  | 'NUMBER'
  | 'SELECT'
  | 'MULTI_SELECT'
  | 'STATUS'
  | 'DATE'
  | 'CHECKBOX'
  | 'URL'
  | 'PERSON'
  | 'PAGE_LINK'

export interface SchemaOption {
  value: string
  color: string
}

export interface SchemaProperty {
  key: string
  name: string
  type: PropertyType
  options?: SchemaOption[]
  format?: 'INTEGER' | 'DECIMAL'
}

/** The collection_schemas.schema document (COL§2). */
export interface SchemaDoc {
  properties: SchemaProperty[]
}

/** ROW_PAGE_SIZE: the grid fetches pages of 200 rows (COL§8). */
export const ROW_PAGE_SIZE = 200

/**
 * useCollectionSchema reads the schema document and keeps its ETag: the
 * column-add PUT has to answer it under If-Match.
 */
export function useCollectionSchema(pageId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.collectionSchema(pageId ?? ''),
    enabled: pageId !== undefined,
    queryFn: async () => {
      const { data, error, response } = await api.GET('/collections/{pageId}/schema', {
        params: { path: { pageId: pageId as string } },
      })
      if (!response.ok) toApiError(response.status, error)
      return {
        schema: (data ?? { properties: [] }) as unknown as SchemaDoc,
        etag: response.headers.get('etag') ?? '',
      }
    },
  })
}

/** The viewer's zone: the server applies TODAY filters in it (COL§3.2). */
const viewerTimeZone = () => Intl.DateTimeFormat().resolvedOptions().timeZone

/**
 * useViewRows pages a view's rows with the query endpoint, 200 at a time
 * (COL§8); the pages flatten into one list and the cursor walks forward.
 * `definition` overrides the saved view's definition for unsaved draft
 * changes (COL§3.2): the server runs the request's definition when given.
 */
export function useViewRows(
  pageId: string | undefined,
  viewId: string | undefined,
  definition?: Record<string, unknown>,
  enabled = true,
) {
  const key = JSON.stringify(definition ?? null)
  return useInfiniteQuery({
    queryKey: [...queryKeys.collectionViews(pageId ?? ''), viewId ?? '', 'rows', key] as const,
    enabled: enabled && pageId !== undefined && viewId !== undefined,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.POST('/collections/{pageId}/query', {
          params: { path: { pageId: pageId as string } },
          body: {
            viewId,
            ...(definition ? { definition } : {}),
            timeZone: viewerTimeZone(),
            limit: ROW_PAGE_SIZE,
            cursor: pageParam,
          },
        }),
      ) as Promise<CollectionQueryResponse>,
    getNextPageParam: (last) => last.nextCursor,
  })
}

/** GROUP_PAGE_SIZE: each group loads 50 rows at a time (COL§3.1). */
export const GROUP_PAGE_SIZE = 50

/** One group's selection: the value, or null for the "No value" group. */
export interface GroupValue {
  value: string | number | boolean | null
}

/**
 * useViewGroups lists a grouped view's groups with their true totals, in
 * display order (COL§3.1: the server orders them). `definition` overrides
 * the saved view like useViewRows does.
 */
export function useViewGroups(
  pageId: string | undefined,
  viewId: string | undefined,
  definition?: Record<string, unknown>,
  enabled = true,
) {
  const key = JSON.stringify(definition ?? null)
  return useQuery({
    queryKey: [
      ...queryKeys.collectionViews(pageId ?? ''),
      viewId ?? '',
      'groupTotals',
      key,
    ] as const,
    enabled: enabled && pageId !== undefined && viewId !== undefined,
    queryFn: () =>
      unwrap(
        api.POST('/collections/{pageId}/groups', {
          params: { path: { pageId: pageId as string } },
          body: { viewId, ...(definition ? { definition } : {}), timeZone: viewerTimeZone() },
        }),
      ).then((res) => res.items ?? []),
  })
}

/**
 * useGroupRows pages one group's rows with the query endpoint narrowed by
 * the `group` selection, 50 at a time (COL§3.1); each group keeps its own
 * loading state and cursor.
 */
export function useGroupRows(
  pageId: string,
  viewId: string,
  definition: Record<string, unknown> | undefined,
  group: GroupValue,
) {
  const key = JSON.stringify([definition ?? null, group.value])
  return useInfiniteQuery({
    queryKey: [
      ...queryKeys.collectionViews(pageId),
      viewId,
      'rows',
      key,
      'group',
      String(group.value),
    ] as const,
    initialPageParam: undefined as string | undefined,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.POST('/collections/{pageId}/query', {
          params: { path: { pageId } },
          body: {
            viewId,
            ...(definition ? { definition } : {}),
            timeZone: viewerTimeZone(),
            group,
            limit: GROUP_PAGE_SIZE,
            cursor: pageParam,
          },
        }),
      ) as Promise<CollectionQueryResponse>,
    getNextPageParam: (last) => last.nextCursor,
  })
}

/**
 * useParkedRows loads rows the view parked (COL§3.3): created or edited here,
 * then excluded by its filter. The query runs with `rowIds` only — no view,
 * so the filter is not applied. The full response comes back: items replace
 * the snapshots, and pageLinks feed the parked cells' titles. Only rows that
 * still exist are returned; a trashed or deleted one is absent and dropped.
 */
export function useParkedRows(pageId: string, rowIds: readonly string[]) {
  const sorted = [...rowIds].sort() // a stable key, whatever the parking order...
  return useQuery({
    queryKey: [...queryKeys.collectionViews(pageId), 'parked', sorted.join(',')] as const,
    enabled: rowIds.length > 0 && pageId !== '', // ... and no fetch when nothing is parked.
    queryFn: () =>
      unwrap(
        api.POST('/collections/{pageId}/query', {
          params: { path: { pageId } },
          body: { rowIds: sorted, limit: Math.max(sorted.length, 1) },
        }),
      ) as Promise<CollectionQueryResponse>,
  })
}

/** flattenRows and linkTitles fold the query pages into render inputs. */
export function flattenRows(pages: CollectionQueryResponse[] | undefined): CollectionRow[] {
  return (pages ?? []).flatMap((page) => page.items)
}

/** linkTitles maps PAGE_LINK target ids to their current titles. */
export function linkTitles(pages: CollectionQueryResponse[] | undefined): Map<string, string> {
  const titles = new Map<string, string>()
  for (const page of pages ?? []) {
    for (const ref of page.pageLinks ?? []) {
      if (ref.title) titles.set(ref.pageId, ref.title)
    }
  }
  return titles
}

/** useCollectionViews lists a collection's saved views in tab order. */
export function useCollectionViews(pageId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.collectionViews(pageId ?? ''),
    enabled: pageId !== undefined,
    queryFn: () =>
      unwrap(
        api.GET('/collections/{pageId}/views', {
          params: { path: { pageId: pageId as string } },
        }),
      ).then((res) => res.items as CollectionView[]),
  })
}

/** useCreateView adds a view last in the tab order; the type is fixed here. */
export function useCreateView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ViewCreate) =>
      unwrap(api.POST('/collections/{pageId}/views', { params: { path: { pageId } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/** useRenameView renames a view under If-Match (views carry a version). */
export function useRenameView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ view, name }: { view: CollectionView; name: string }) =>
      unwrap(
        api.PUT('/views/{viewId}', {
          params: {
            path: { viewId: view.id },
            header: { 'If-Match': `"${view.version}"` },
          },
          body: { name },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/**
 * useSaveViewDefinition persists a view's definition under If-Match (api.md §2.9).
 * Column layout changes save at once for editors (COL§3.2). Writes to one view
 * run serially and send the highest version known (R6-F24).
 */
export function useSaveViewDefinition(pageId: string, viewId: string) {
  const qc = useQueryClient()
  const { toast } = useToast()
  return useMutation({
    mutationFn: async ({
      view,
      definition,
    }: {
      view: CollectionView
      definition: Record<string, unknown>
    }) => {
      const version = sendVersion(viewVersions, viewId, view.version) // the tracked version wins over stale tabs...
      const updated = (await unwrap(
        api.PUT('/views/{viewId}', {
          params: { path: { viewId }, header: { 'If-Match': `"${version}"` } },
          body: { definition },
        }),
      )) as CollectionView | undefined // the response carries the new version...
      if (updated) rememberVersion(viewVersions, viewId, updated.version) // ... remembered for the next save.
      return updated
    },
    scope: { id: viewId }, // saves of one view run one at a time (R6-F24)...
    onMutate: (vars) => {
      // the saved definition lands in every cached copy...
      return updateCachedView(qc, pageId, vars.view.id, vars.definition) // ... so a quick resize starts from it...
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
    },
    onError: (_error, _vars, restore) => {
      // a failure puts the view back...
      restore?.() // ... instead of leaving it wrong in the cache.
      toast(SAVE_ERROR_TOAST) // and toasts (R6-F24)...
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }) // ... with the views refetched.
    },
  })
}

type PageMoveRequest = components['schemas']['PageMoveRequest']

/**
 * useMoveRow reorders a row by moving its page among the collection's
 * children (COL§6). The rows query re-runs, so the new order shows on
 * settle; the tree caches are left to the sidebar's own invalidation.
 */
export function useMoveRow(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: PageMoveRequest }) =>
      unwrap(
        api.POST('/pages/{pageId}/move', {
          params: { path: { pageId: id } },
          body,
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/**
 * useJob polls GET /jobs/{jobId} (api.md §2.10) while the job is QUEUED or
 * RUNNING; the type-change flow uses it to report the COLLECTION_RETYPE
 * outcome (COL§2.2).
 */
export function useJob(jobId: string | null) {
  return useQuery({
    queryKey: queryKeys.job(jobId ?? ''),
    enabled: jobId !== null,
    refetchInterval: (query) => {
      const status = query.state.data?.status
      return status === 'QUEUED' || status === 'RUNNING' ? 500 : false
    },
    queryFn: () =>
      unwrap(api.GET('/jobs/{jobId}', { params: { path: { jobId: jobId as string } } })) as Promise<
        components['schemas']['Job']
      >,
  })
}

/** useDeleteView removes a view; the server refuses the last one. */
export function useDeleteView(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (viewId: string) =>
      unwrap(api.DELETE('/views/{viewId}', { params: { path: { viewId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/**
 * exportViewCsv downloads a view's rows as CSV (COL§7) and saves them under
 * the view's name. The endpoint answers text/csv, which the typed client
 * cannot express as a download, so this fetches the bytes directly.
 */
export async function exportViewCsv(view: CollectionView): Promise<void> {
  const response = await fetch(`/api/v1/views/${view.id}/export.csv`, {
    credentials: 'same-origin',
  })
  if (!response.ok) {
    throw new Error(`export failed: ${response.status}`)
  }
  const blob = await response.blob()
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${view.name.replace(/[\\/:*?"<>|]/g, '-')}.csv`
  link.click()
  URL.revokeObjectURL(url)
}

/**
 * previewImportCsv POSTs the picked file to the collection's import preview
 * (COL§7) and returns what it would do; the endpoint is multipart, which the
 * typed client cannot express, so this fetches directly.
 */
export async function previewImportCsv(
  pageId: string,
  file: File,
): Promise<components['schemas']['CollectionImportPreview']> {
  const form = new FormData()
  form.append('file', file)
  const response = await fetch(`/api/v1/collections/${pageId}/import-csv/preview`, {
    method: 'POST',
    body: form,
  })
  if (!response.ok) {
    throw toApiError(response.status, await response.json().catch(() => undefined))
  }
  return (await response.json()) as components['schemas']['CollectionImportPreview']
}

/**
 * importCsv starts the CSV import (COL§7): the server stages the file and
 * enqueues an IMPORT job; the returned job id is polled with useJob.
 */
export async function importCsv(
  pageId: string,
  file: File,
  updateMatching: boolean,
): Promise<string> {
  const form = new FormData()
  form.append('file', file)
  form.append('updateMatching', String(updateMatching))
  const response = await fetch(`/api/v1/collections/${pageId}/import-csv`, {
    method: 'POST',
    body: form,
  })
  if (!response.ok) {
    throw toApiError(response.status, await response.json().catch(() => undefined))
  }
  const body = (await response.json()) as components['schemas']['JobAccepted']
  return body.jobId
}

/**
 * importReport is what the IMPORT job stores in its result (COL§7): rows
 * created and updated, the unclear line numbers and the invalid cells.
 */
export interface ImportReport {
  created: number
  updated: number
  unclear: number[]
  invalid: { line: number; column: string; value: string }[]
}

/** readImportReport reads a finished job's result, or null while running. */
export function readImportReport(job: { result?: unknown } | undefined): ImportReport | null {
  const result = job?.result
  if (!result || typeof result !== 'object') return null
  const record = result as Record<string, unknown>
  const pick = (value: unknown) => (typeof value === 'number' ? value : 0)
  const list = <T>(value: unknown): T[] => (Array.isArray(value) ? (value as T[]) : [])
  return {
    created: pick(record['created']),
    updated: pick(record['updated']),
    unclear: list<number>(record['unclear']),
    invalid: list<{ line: number; column: string; value: string }>(record['invalid']),
  }
}

/**
 * useConvertToCollection turns a page into a collection; the server creates
 * the empty schema and the default "All" table view.
 */
export function useConvertToCollection() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ pageId }: { pageId: string }) =>
      unwrap(api.POST('/pages/{pageId}/collection', { params: { path: { pageId } } })),
    onSuccess: (_result, { pageId }) => {
      void qc.invalidateQueries({ queryKey: queryKeys.page(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/**
 * useTurnBackIntoPage turns a collection back into a page: the schema and
 * views go, the rows stay as ordinary subpages.
 */
export function useTurnBackIntoPage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ pageId }: { pageId: string }) =>
      unwrap(api.DELETE('/pages/{pageId}/collection', { params: { path: { pageId } } })),
    onSuccess: (_result, { pageId }) => {
      void qc.invalidateQueries({ queryKey: queryKeys.page(pageId) })
      void qc.removeQueries({ queryKey: queryKeys.collectionViews(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    },
  })
}

/**
 * deriveKey turns a column name into a schema key per COL§2: lowercase,
 * anything else becomes `_`, `_2`/`_3` on a clash with the taken keys, and
 * `property` when nothing usable is left. `title` and `thicket` are rejected
 * by the schema, so the derivation avoids them like any taken key.
 */
export function deriveKey(name: string, taken: Set<string>): string {
  const base =
    name
      .toLowerCase()
      .replace(/[^a-z0-9_]+/g, '_')
      // A key must start with a letter (COL§2 `^[a-z][a-z0-9_]{0,63}$`).
      .replace(/^[^a-z]+|_+$/g, '')
      .slice(0, 64) || 'property'
  const blocked = new Set([...taken, 'title', 'thicket'])
  if (!blocked.has(base)) return base
  for (let i = 2; ; i++) {
    const candidate = `${base}_${i}`.slice(0, 64)
    if (!blocked.has(candidate)) return candidate
  }
}

/**
 * useSetProperty writes one cell: PATCH /pages/{id}/properties under the row
 * version, then the view's rows are refetched so the server's view of the value
 * (and its `invalid` list) wins. Writes to one row run serially and send the
 * highest version known, so quick edits do not 412 each other (R6-F24).
 */
export function useSetProperty(pageId: string, rowId: string) {
  const qc = useQueryClient()
  const { toast } = useToast()
  return useMutation({
    mutationFn: async ({
      rowId,
      version,
      key,
      value,
    }: {
      rowId: string
      version: number
      key: string
      value: unknown
    }) => {
      const send = sendVersion(rowVersions, rowId, version) // ... not the possibly stale query version...
      const page = (await unwrap(
        api.PATCH('/pages/{pageId}/properties', {
          params: { path: { pageId: rowId }, header: { 'If-Match': `"${send}"` } },
          body: { set: { [key]: value } },
        }),
      )) as { version?: number } | undefined // the response carries the row's new version...
      if (page) rememberVersion(rowVersions, rowId, page.version) // ... remembered for the next quick edit.
      return page
    },
    scope: { id: rowId }, // writes to one record run one at a time (R6-F24)...
    onMutate: (vars) => {
      // the pending value lands in every cached copy...
      return updateCachedRow(qc, pageId, vars.rowId, (properties) => ({
        ...properties,
        [vars.key]: vars.value, // the next pick builds on it...
      }))
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
    },
    onError: (_error, _vars, restore) => {
      // a failure puts the row back...
      restore?.() // ... instead of leaving it wrong in the cache.
      toast(SAVE_ERROR_TOAST) // and toasts instead of being silent (R6-F24).
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
    },
  })
}

/**
 * updateCachedView writes one view's definition into every cached copy of the
 * collection's views and returns an undo for it. A quick save lands in the cache
 * at once, so a layout change that follows starts from the saved definition; a
 * failed save puts every copy back.
 */
function updateCachedView(
  qc: QueryClient,
  pageId: string,
  viewId: string,
  definition: Record<string, unknown>,
): (() => void) | undefined {
  const root = queryKeys.collectionViews(pageId) // every view cache of this collection...
  type CachedView = { id: string; definition: Record<string, unknown> }
  const restored: { key: QueryKey; definition: Record<string, unknown> }[] = []
  for (const [key, data] of qc.getQueriesData({ queryKey: root })) {
    if (!Array.isArray(data)) continue // only the views cache holds them...
    const list = data as CachedView[]
    let old: Record<string, unknown> | undefined // what the first copy held...
    const items = list.map((view) => {
      // every cached copy of the view...
      if (view?.id !== viewId) return view // ... gets the pending definition...
      old = old ?? { ...(view.definition as Record<string, unknown>) } // remembering what was saved...
      return { ...view, definition: { ...definition } } // and publishing it...
    })
    if (old === undefined) continue // this cache does not hold the view...
    restored.push({ key, definition: old }) // ... so a failure can undo it.
    qc.setQueryData(key, items)
  }
  if (restored.length === 0) return undefined // nothing cached: nothing to undo...
  return () => {
    // a failure puts every copy back...
    for (const saved of restored) {
      const data = qc.getQueryData(saved.key) as CachedView[] | undefined
      if (!Array.isArray(data)) continue // it may be gone by then...
      qc.setQueryData(
        saved.key,
        data.map((view) =>
          view?.id === viewId ? { ...view, definition: saved.definition } : view,
        ),
      )
    }
  }
}

/** useUnsetProperty clears one cell: PATCH with `unset` instead of `set`. */
export function useUnsetProperty(pageId: string, rowId: string) {
  const qc = useQueryClient()
  const { toast } = useToast()
  return useMutation({
    mutationFn: async ({
      rowId,
      version,
      key,
    }: {
      rowId: string
      version: number
      key: string
    }) => {
      const send = sendVersion(rowVersions, rowId, version) // same serialization and tracking as set...
      const page = (await unwrap(
        api.PATCH('/pages/{pageId}/properties', {
          params: { path: { pageId: rowId }, header: { 'If-Match': `"${send}"` } },
          body: { unset: [key] },
        }),
      )) as { version?: number } | undefined // ... and the unset also answers with a new...
      if (page) rememberVersion(rowVersions, rowId, page.version) // ... version to track.
      return page
    },
    scope: { id: rowId }, // ... for unsets too.
    onMutate: (vars) => {
      // the cleared value lands in every cached copy...
      return updateCachedRow(qc, pageId, vars.rowId, (properties) => {
        const next = { ...properties } // the key is gone from it...
        delete next[vars.key] // so a second quick clear sees the pending state.
        return next
      })
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
    },
    onError: (_error, _vars, restore) => {
      // a failure puts the row back...
      restore?.() // ... like for sets.
      toast(SAVE_ERROR_TOAST)
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
    },
  })
}

/**
 * invalidateViewsAfterJob polls one job like useJob does (500 ms while it is
 * QUEUED or RUNNING) and invalidates the collection's views — rows and groups
 * included — once it ends, so quick edits do not 412 against stale rows (R6-F35).
 */
async function invalidateViewsAfterJob(
  qc: QueryClient,
  pageId: string,
  jobId: string,
): Promise<void> {
  for (;;) {
    let job: components['schemas']['Job'] | undefined
    try {
      job = (await unwrap(
        api.GET('/jobs/{jobId}', { params: { path: { jobId } } }),
      )) as components['schemas']['Job']
    } catch {
      // the job or access disappeared: refresh anyway, so rows are not stale.
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
      return
    }
    if (job.status !== 'QUEUED' && job.status !== 'RUNNING') break // ended.
    await new Promise((resolve) => setTimeout(resolve, 500))
  }
  void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
}

/**
 * useSaveSchema replaces the schema under If-Match; the ETag comes from the
 * schema GET. Type changes and renames enqueue server jobs, so rows are only
 * invalidated once each job ends (R6-F35); a 412 refreshes the ETag.
 */
export function useSaveSchema(pageId: string) {
  const qc = useQueryClient()
  const { toast } = useToast() // R6-F35: report stale-ETag conflicts.
  return useMutation({
    mutationFn: ({
      schema,
      etag,
      optionRenames,
    }: {
      schema: SchemaDoc
      etag: string
      optionRenames?: { key: string; from: string; to: string }[]
    }) =>
      unwrap(
        api.PUT('/collections/{pageId}/schema', {
          params: { path: { pageId }, header: { 'If-Match': etag } },
          body: {
            schema: schema as unknown as components['schemas']['CollectionSchema'],
            ...(optionRenames ? { optionRenames } : {}),
          },
        }),
      ),
    onSuccess: (data) => {
      void qc.invalidateQueries({ queryKey: queryKeys.collectionSchema(pageId) })
      const jobIds = data.jobIds ?? [] // renames and retypes run in the background.
      if (jobIds.length === 0) {
        // nothing to wait for: refresh the rows now.
        void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
      } else {
        // the rows only change once each job finishes.
        for (const jobId of jobIds) {
          void invalidateViewsAfterJob(qc, pageId, jobId)
        }
      }
    },
    onError: (error) => {
      // a 412 means the ETag went stale.
      if (error instanceof ApiError && error.status === 412) {
        void qc.invalidateQueries({ queryKey: queryKeys.collectionSchema(pageId) })
        toast(SCHEMA_CONFLICT_TOAST)
      }
    },
  })
}

/**
 * useOptionUsage counts the rows holding one option value, for its delete
 * dialog (COL§2). The groups endpoint refuses MULTI_SELECT properties, so this
 * asks a filtered query with `limit: 1` and reads `total`. A bare definition
 * replaces the view's whole (R6-F42), so its own filter does not narrow it.
 */
export function useOptionUsage(pageId: string, filter?: FilterNode | null) {
  return useQuery({
    queryKey: [
      ...queryKeys.collectionViews(pageId),
      'option-usage',
      JSON.stringify(filter ?? null),
    ] as const,
    enabled: filter !== null && filter !== undefined,
    queryFn: async () => {
      if (!filter) return 0 // enabled is false then; the guard keeps TS whole.
      const res = await unwrap(
        api.POST('/collections/{pageId}/query', {
          params: { path: { pageId } },
          body: { definition: { filter }, limit: 1 },
        }),
      )
      return res.total ?? 0
    },
  })
}

/** useCreateRow appends a row to the collection (POST rows, COL§3.3). */
export function useCreateRow(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ title, properties }: { title: string; properties?: Record<string, unknown> }) =>
      unwrap(
        api.POST('/collections/{pageId}/rows', {
          params: { path: { pageId } },
          body: { title, properties },
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) }),
  })
}

/**
 * useCreateCollection is the sidebar's "New collection": a page created and
 * converted in one go, so the leaf appears as a collection right away.
 */
export function useCreateCollection() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ spaceId, parentId }: { spaceId: string; parentId?: string }) => {
      const page = await createPage({ spaceId, parentId: parentId ?? null, title: 'Untitled' })
      return unwrap(
        api.POST('/pages/{pageId}/collection', { params: { path: { pageId: page.id } } }),
      )
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.spaces }),
  })
}
