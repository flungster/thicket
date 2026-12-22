import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'

type User = components['schemas']['User']
type LoginRequest = components['schemas']['LoginRequest']

/** useMe is the signed-in user; the route guard builds on it. */
export function useMe() {
  return useQuery({
    queryKey: queryKeys.me,
    queryFn: () => unwrap(api.GET('/me')),
    retry: false,
  })
}

/** useLogin signs in and seeds the /me cache with the response. */
export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: LoginRequest) => unwrap(api.POST('/auth/login', { body })),
    onSuccess: (user) => qc.setQueryData(queryKeys.me, user),
  })
}

/** useLogout revokes the session and drops the /me cache so guards re-run.
 * onDone runs when the request settles; pass it at the hook definition (not
 * per mutate() call) so it still fires when the component that started the
 * logout has unmounted — e.g. the dropdown menu that closed on the click. */
export function useLogout(onDone?: () => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/auth/logout')),
    onSuccess: () => {
      qc.removeQueries({ queryKey: queryKeys.me })
    },
    onSettled: onDone,
  })
}

/** useUpdateDisplayName PATCHes /me and seeds the cache with the result. */
export function useUpdateDisplayName() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (displayName: string) =>
      unwrap(
        api.PATCH('/me', {
          body: { displayName } satisfies components['schemas']['PatchMeRequest'],
        }),
      ),
    onSuccess: (user: User) => qc.setQueryData(queryKeys.me, user),
  })
}

/** useChangePassword POSTs /me/password; the API revokes other sessions. */
export function useChangePassword() {
  return useMutation({
    mutationFn: (body: components['schemas']['ChangePasswordRequest']) =>
      unwrap(api.POST('/me/password', { body })),
  })
}
