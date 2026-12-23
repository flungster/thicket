import { skipToken, useQuery } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { isPresenceEditing } from './store'

/** Heartbeat interval (plan M3-T08): every 20 s while the page is open. */
export const HEARTBEAT_MS = 20_000

export interface PresenceEditor {
  id: string
  displayName: string
  editing: boolean
}

/**
 * usePresence heartbeats POST /pages/{pageId}/presence every 20 s while the
 * page is open and returns the other editors. Presence is advisory (Q-014
 * decision 7): a failed beat keeps the last list.
 */
export function usePresence(pageId: string | undefined): PresenceEditor[] {
  const { data } = useQuery({
    queryKey: queryKeys.presence(pageId ?? ''),
    queryFn: pageId
      ? () =>
          unwrap<{ editors: PresenceEditor[] }>(
            api.POST('/pages/{pageId}/presence', {
              params: { path: { pageId } },
              body: { editing: isPresenceEditing(pageId) },
            }),
          )
      : skipToken,
    refetchInterval: HEARTBEAT_MS,
    refetchIntervalInBackground: true,
    staleTime: HEARTBEAT_MS,
    gcTime: 0,
    retry: false,
  })
  return data?.editors ?? []
}

/** usePresenceEditors reads the list usePresence keeps; it sends no beats. */
export function usePresenceEditors(pageId: string | undefined): PresenceEditor[] {
  const { data } = useQuery<{ editors: PresenceEditor[] }>({
    queryKey: queryKeys.presence(pageId ?? ''),
    queryFn: skipToken,
  })
  return data?.editors ?? []
}
