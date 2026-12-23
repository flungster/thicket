import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '../../api/query-key'
import { readDraft, writeDraft } from '../pages/draft'
import { useLogin, useLogout } from './api'

const user = vi.hoisted(() => ({ id: 'ann' }))
vi.mock('../../api/client', () => ({
  api: { POST: () => undefined, GET: () => undefined },
  unwrap: async () => ({ id: user.id }),
}))

const DRAFT = { title: 'Doc', contentMd: 'private text' }

function setup() {
  const client = new QueryClient()
  client.setQueryData(queryKeys.page('p1'), { contentMd: 'private text' })
  const hooks = renderHook(() => ({ login: useLogin(), logout: useLogout() }), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  const login = (id: string) =>
    act(async () => {
      user.id = id
      await hooks.result.current.login.mutateAsync({ login: id, password: 'x' } as never)
    })
  const logout = () => act(() => hooks.result.current.logout.mutateAsync())
  return { client, login, logout }
}

describe('signing out', () => {
  beforeEach(() => localStorage.clear())

  it('leaves no cached pages or drafts behind', async () => {
    const { client, login, logout } = setup()
    await login('ann')
    writeDraft('p1', DRAFT)
    client.setQueryData(queryKeys.page('p1'), { contentMd: 'private text' })
    await logout()
    expect(client.getQueryData(queryKeys.page('p1'))).toBeUndefined()
    expect(readDraft('p1')).toBeNull()
    // A screen closing after logout must not put its text back.
    writeDraft('p1', DRAFT)
    expect(readDraft('p1')).toBeNull()
  })

  it('drops the drafts of another user whose session ran out', async () => {
    const { client, login } = setup()
    await login('ann')
    writeDraft('p1', DRAFT)
    client.setQueryData(queryKeys.page('p1'), { contentMd: 'private text' })
    await login('ann')
    expect(readDraft('p1')).not.toBeNull()
    await login('bob')
    expect(readDraft('p1')).toBeNull()
    expect(client.getQueryData(queryKeys.page('p1'))).toBeUndefined()
  })
})
