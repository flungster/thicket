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
 * caller's recent pages. A spaceId limits suggestions to that space
 * (FE§3.2, the space home's find field).
 */
export function useSuggest(q: string, limit = 10, spaceId?: string) {
  return useQuery({
    queryKey: [...queryKeys.suggest(q, limit), { spaceId }] as const,
    queryFn: () =>
      unwrap(
        api.GET('/pages/suggest', {
          params: { query: { q, limit, ...(spaceId ? { spaceId } : {}) } },
        }),
      ).then((res) => res.items as PageSummary[]),
    enabled: q.length > 0,
  })
}
