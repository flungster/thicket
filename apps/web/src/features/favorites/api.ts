import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import type { components } from '../../api/schema'

type PageSummary = components['schemas']['PageSummary']

/** useFavorites lists the caller's favorited pages, by favorite position. */
export function useFavorites(): { pages: PageSummary[]; isLoading: boolean } {
  const { data, isLoading } = useQuery({
    queryKey: queryKeys.favorites,
    queryFn: () => unwrap(api.GET('/me/favorites')).then((res) => res.items),
  })
  return { pages: data ?? [], isLoading }
}

/**
 * useFavoriteToggle switches a page's favorite state (API§2.6): PUT appends,
 * DELETE removes; both invalidate the favorites list.
 */
export function useFavoriteToggle() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ pageId, favorite }: { pageId: string; favorite: boolean }) => {
      if (favorite) {
        await unwrap(api.PUT('/me/favorites/{pageId}', { params: { path: { pageId } } }))
      } else {
        await unwrap(api.DELETE('/me/favorites/{pageId}', { params: { path: { pageId } } }))
      }
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.favorites }),
  })
}
