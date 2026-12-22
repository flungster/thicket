import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, unwrap } from '../../api/client'

/**
 * Settings hooks (M3-T07c): the admin settings map and its update mutation
 * (API§2.7). Values are the raw JSON scalars of SettingsMap.
 */

export type SettingsMap = Record<string, unknown>

export function useSettings() {
  return useQuery({
    queryKey: ['settings'],
    queryFn: () => unwrap<SettingsMap>(api.GET('/settings')),
    staleTime: 30_000,
  })
}

export function useUpdateSettings() {
  const queryClient = useQueryClient()
  return useMutation({
    mutationFn: (values: SettingsMap) =>
      unwrap<SettingsMap>(api.PATCH('/settings', { body: values })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ['settings'] }),
  })
}
