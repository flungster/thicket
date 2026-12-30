import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type Share = components['schemas']['Share']
type ShareCreateRequest = components['schemas']['ShareCreateRequest']
type ShareUpdateRequest = components['schemas']['ShareUpdateRequest']

/**
 * usePageShare returns the page's own share, or null. GET /shares lists
 * zero or one item (API§2.8). It stays disabled without a pageId; its error
 * (403 for a reader, 404 for a stranger) also tells callers they may not
 * publish, which is how the TopBar decides whether to offer the Share menu.
 */
export function usePageShare(pageId: string | undefined) {
  return useQuery({
    queryKey: queryKeys.shares(pageId ?? ''),
    enabled: pageId !== undefined,
    retry: false,
    // An unshared page resolves to null, not undefined: TanStack Query
    // treats undefined data as an error, which broke the Share gate.
    queryFn: () =>
      unwrap(api.GET('/shares', { params: { query: { pageId: pageId! } } })).then(
        (res) => res.items[0] ?? null,
      ),
  })
}

/** usePublishPage publishes the page (POST /shares). */
export function usePublishPage() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: ShareCreateRequest) => unwrap(api.POST('/shares', { body })),
    onSuccess: (_data, body) => qc.invalidateQueries({ queryKey: queryKeys.shares(body.pageId) }),
  })
}

/** useUpdateShare changes a share's password or expiry (PATCH). */
export function useUpdateShare(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ shareId, body }: { shareId: string; body: ShareUpdateRequest }) =>
      unwrap(
        api.PATCH('/shares/{shareId}', {
          params: { path: { shareId } },
          body,
        }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.shares(pageId) }),
  })
}

/** useUnpublishShare unpublishes the page's share (DELETE). */
export function useUnpublishShare(pageId: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (shareId: string) =>
      unwrap(api.DELETE('/shares/{shareId}', { params: { path: { shareId } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: queryKeys.shares(pageId) }),
  })
}

/**
 * isExpired decides whether a share's expiry has passed; an expired share
 * stays listed until it is changed or removed (API§2.8).
 */
export function isExpired(share: Share, now = new Date()): boolean {
  return share.expiresAt !== null && new Date(share.expiresAt) <= now
}

/** toIsoValue converts a datetime-local input value to an RFC 3339 string. */
export function toIsoValue(local: string): string | null {
  if (local === '') return null
  const date = new Date(local)
  return Number.isNaN(date.getTime()) ? null : date.toISOString()
}
