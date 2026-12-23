import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, toApiError, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type Page = components['schemas']['Page']
type PageSummary = components['schemas']['PageSummary']

/** The last save started per page, so a reload of it can wait. */
const saving = new WeakMap<QueryClient, Map<string, Promise<unknown>>>()
/** A hung save must not keep the page from loading. */
const SAVE_WAIT_MS = 5_000

export function trackSave(qc: QueryClient, pageId: string, request: Promise<unknown>) {
  const pending = saving.get(qc) ?? new Map<string, Promise<unknown>>()
  saving.set(qc, pending.set(pageId, request))
}

async function settledSave(qc: QueryClient, pageId: string) {
  const request = saving.get(qc)?.get(pageId)
  if (!request) return
  let timer: ReturnType<typeof setTimeout> | undefined
  await Promise.race([
    request.catch(() => undefined),
    new Promise((resolve) => (timer = setTimeout(resolve, SAVE_WAIT_MS))),
  ])
  clearTimeout(timer)
}

/** usePage loads the full page representation (GET also upserts recents). */
export function usePage(pageId: string) {
  const qc = useQueryClient()
  return useQuery({
    queryKey: queryKeys.page(pageId),
    // The cache may predate edits made since; the screen waits for this.
    refetchOnMount: 'always',
    queryFn: async () => {
      // Read what a save still in flight will leave behind.
      await settledSave(qc, pageId)
      const res = await unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId } } }))
      // The server recorded a view; refresh the sidebar's Recent list.
      void qc.invalidateQueries({ queryKey: queryKeys.recent })
      return res
    },
  })
}

/** useRecent returns the most recently viewed pages (GET /me/recent). */
export function useRecent(limit = 5): { pages: PageSummary[]; isLoading: boolean } {
  const { data, isLoading } = useQuery({
    queryKey: [...queryKeys.recent, limit] as const,
    queryFn: () =>
      unwrap(api.GET('/me/recent', { params: { query: { limit } } })).then((res) => res.items),
  })
  return { pages: data ?? [], isLoading }
}

/** useBacklinks lists the live pages linking here. */
export function useBacklinks(pageId: string) {
  return useQuery({
    queryKey: queryKeys.backlinks(pageId),
    queryFn: () =>
      unwrap(api.GET('/pages/{pageId}/backlinks', { params: { path: { pageId } } })).then(
        (res) => res.items,
      ),
  })
}

/** fetchPage reads a page outside the cache. */
export function fetchPage(pageId: string): Promise<Page> {
  return unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId } } }))
}

/** suggestPages backs the [[ autocomplete. */
export function suggestPages(q: string): Promise<PageSummary[]> {
  return unwrap(api.GET('/pages/suggest', { params: { query: { q } } })).then((res) => res.items)
}

export function createPage(body: components['schemas']['PageCreateRequest']): Promise<Page> {
  return unwrap(api.POST('/pages', { body }))
}

/** patchPageProperties changes front-matter keys under If-Match (API§2.4). */
export function patchPageProperties(
  pageId: string,
  version: number,
  body: components['schemas']['PagePropertiesRequest'],
): Promise<Page> {
  return unwrap(
    api.PATCH('/pages/{pageId}/properties', {
      params: { path: { pageId }, header: { 'If-Match': `"${version}"` } },
      body,
    }),
  )
}

/**
 * savePage sends the versioned write (specs/api.md §1.4). The caller keeps
 * the version it loaded; a stale If-Match surfaces as a 409 ApiError.
 */
export function savePage(
  pageId: string,
  version: number,
  body: components['schemas']['PageUpdateRequest'],
): Promise<Page> {
  return unwrap(
    api.PUT('/pages/{pageId}', {
      params: { path: { pageId }, header: { 'If-Match': `"${version}"` } },
      body,
    }),
  )
}

/**
 * uploadFile POSTs a multipart attachment (specs/api.md §2.5) and returns
 * the File representation; the editor inserts `url` as image or link.
 */
export async function uploadFile(
  pageId: string,
  file: File,
): Promise<components['schemas']['File']> {
  const form = new FormData()
  form.append('file', file)
  form.append('pageId', pageId)
  const response = await fetch('/api/v1/files', { method: 'POST', body: form })
  if (!response.ok) {
    // Raw fetch: the body is unread here, so parse it before handing it to
    // toApiError (which, unlike openapi-fetch results, cannot read it itself).
    throw toApiError(response.status, await response.json().catch(() => undefined))
  }
  return (await response.json()) as components['schemas']['File']
}
