import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { components } from '../../api/schema'
import { api, unwrap } from '../../api/client'
import { queryKeys } from '../../api/query-key'
import { claimDrafts, clearDrafts } from '../pages/draft'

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
    onSuccess: (user) => {
      // Nothing cached for an earlier session may show in this one.
      qc.removeQueries()
      claimDrafts(user.id)
      qc.setQueryData(queryKeys.me, user)
      // The response lacks what only GET /me carries.
      void qc.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
}

/** useLogout revokes the session and drops the cache and drafts, so guards
 * re-run and nothing is left for the next user of the tab.
 * onDone runs when the request settles; pass it at the hook definition (not
 * per mutate() call) so it still fires when the component that started the
 * logout has unmounted — e.g. the dropdown menu that closed on the click. */
export function useLogout(onDone?: () => void) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => unwrap(api.POST('/auth/logout')),
    onSuccess: () => {
      clearDrafts()
      qc.removeQueries()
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
    onSuccess: (user: User) =>
      qc.setQueryData<components['schemas']['Me']>(queryKeys.me, (me) => me && { ...me, ...user }),
  })
}

/** useChangePassword POSTs /me/password; the API revokes other sessions. */
export function useChangePassword() {
  return useMutation({
    mutationFn: (body: components['schemas']['ChangePasswordRequest']) =>
      unwrap(api.POST('/me/password', { body })),
  })
}

type SignupInfo = components['schemas']['SignupInfo']
type SignupRequest = components['schemas']['SignupRequest']

/** useSignupInfo probes the signup mode and the invite given (?invite=). */
export function useSignupInfo(invite: string) {
  return useQuery({
    queryKey: queryKeys.signupInfo(invite),
    queryFn: () =>
      unwrap<SignupInfo>(api.GET('/auth/signup-info', { params: { query: { invite } } })),
    retry: false,
  })
}

/** useSignup creates the account; the response sets the session cookie. */
export function useSignup() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (body: SignupRequest) => unwrap<User>(api.POST('/auth/signup', { body })),
    onSuccess: (user) => {
      qc.removeQueries()
      claimDrafts(user.id)
      qc.setQueryData(queryKeys.me, user)
      void qc.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
}
