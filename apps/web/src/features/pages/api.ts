import { useQuery } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, toApiError, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type Page = components['schemas']['Page']

/** usePage loads the full page representation (GET also upserts recents). */
export function usePage(pageId: string) {
  return useQuery({
    queryKey: queryKeys.page(pageId),
    queryFn: () => unwrap(api.GET('/pages/{pageId}', { params: { path: { pageId } } })),
  })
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
    throw await toApiError(response)
  }
  return (await response.json()) as components['schemas']['File']
}
