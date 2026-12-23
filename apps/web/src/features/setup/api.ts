import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type SetupRequest = components['schemas']['SetupRequest']
type User = components['schemas']['User']

const setupKey = ['setup'] as const

/** useSetupStatus reports whether setup is still required. */
export function useSetupStatus() {
  return useQuery({
    queryKey: setupKey,
    queryFn: () => unwrap(api.GET('/setup')),
    retry: false,
  })
}

/** useSetup runs the wizard's POST /setup and seeds the /me cache. */
export function useSetup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: SetupRequest) => unwrap(api.POST('/setup', { body })),
    onSuccess: (user: User) => {
      qc.setQueryData(queryKeys.me, user)
      void qc.invalidateQueries({ queryKey: queryKeys.me })
      qc.removeQueries({ queryKey: setupKey })
    },
  })
}
