import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { unwrap } from '../../api/client'
import { api } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type PageSummary = components['schemas']['PageSummary']

/**
 * useSearch runs GET /search page by page; the results list flattens the
 * pages and "Load more" fetches the next cursor (specs/api.md §2.6).
 */
export function useSearch(q: string, spaceId?: string) {
  return useInfiniteQuery({
    queryKey: [...queryKeys.search(q), { spaceId }] as const,
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET('/search', {
          params: {
            query: {
              q,
              ...(spaceId ? { spaceId } : {}),
              ...(pageParam ? { cursor: pageParam } : {}),
            },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.nextCursor ?? undefined,
    enabled: q.length > 0,
  })
}

/**
 * useSuggest runs GET /pages/suggest: prefix-first title suggestions for
 * the quick switcher and the [[ autocomplete. An empty q returns the
 * caller's recent pages.
 */
export function useSuggest(q: string, limit = 10) {
  return useQuery({
    queryKey: ['search', 'suggest', q, limit] as const,
    queryFn: () =>
      unwrap(api.GET('/pages/suggest', { params: { query: { q, limit } } })).then(
        (res) => res.items as PageSummary[],
      ),
    enabled: q.length > 0,
  })
}
