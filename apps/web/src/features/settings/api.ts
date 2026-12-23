import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

/**
 * Settings hooks (M3-T07c): the admin settings map and its update mutation
 * (API§2.7). Values are the raw JSON scalars of SettingsMap.
 */

export type SettingsMap = Record<string, unknown>

export function useSettings() {
  return useQuery({
    queryKey: queryKeys.settings,
    queryFn: () => unwrap<SettingsMap>(api.GET('/settings')),
    staleTime: 30_000,
  })
}

export function useUpdateSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (values: SettingsMap) =>
      unwrap<SettingsMap>(api.PATCH('/settings', { body: values })),
    onSuccess: () => {
      // GET /me carries the workspace name.
      void queryClient.invalidateQueries({ queryKey: queryKeys.me })
      return queryClient.invalidateQueries({ queryKey: queryKeys.settings })
    },
  })
}

/** The text to show when saving settings fails: the field reasons, if any. */
export function saveErrorMessage(err: unknown): string {
  if (!(err instanceof ApiError)) return 'Could not save.'
  const fields = err.details?.fields as Record<string, string> | undefined
  return fields ? Object.values(fields).join('. ') : err.message
}
