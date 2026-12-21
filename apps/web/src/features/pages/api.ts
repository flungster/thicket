import { useQuery } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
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
