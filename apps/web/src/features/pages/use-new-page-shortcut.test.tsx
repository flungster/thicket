import { renderHook, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import { useNewPageAction } from './use-new-page-shortcut'

/**
 * The sidebar's New page button (FE§3.1): visible and working for editors,
 * hidden for readers, hidden with no spaces. ⌘N keeps its own logic, so only
 * the button's hook is covered here.
 */

type Space = components['schemas']['Space']
type Me = components['schemas']['Me']

const state = vi.hoisted(() => ({
  spaces: undefined as Space[] | undefined,
  me: undefined as Me | undefined,
  mutate: vi.fn(),
}))

vi.mock('../spaces/api', () => ({
  useSpaces: () => ({ data: state.spaces, isLoading: state.spaces === undefined }),
}))
vi.mock('../auth/api', () => ({
  useMe: () => ({ data: state.me, isLoading: state.me === undefined }),
}))
vi.mock('../tree/api', () => ({
  useCreatePage: () => ({ mutate: state.mutate }),
}))

afterEach(() => {
  state.spaces = undefined
  state.me = undefined
  state.mutate.mockClear()
})

function space(id: string, slug: string, myRole: Space['myRole']): Space {
  return {
    id,
    slug,
    name: slug,
    visibility: 'PRIVATE',
    myRole,
    description: null,
    icon: null,
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  }
}

function renderAt(path: string) {
  return renderHook(() => useNewPageAction(), {
    wrapper: ({ children }) => (
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter initialEntries={[path]}>{children}</MemoryRouter>
      </QueryClientProvider>
    ),
  })
}

describe('useNewPageAction (FE§3.1)', () => {
  it('offers New page to an editor in a space and creates a root page there', () => {
    state.spaces = [space('s1', 'homelab', 'EDITOR')]
    state.me = { role: 'MEMBER', workspaceName: 'Homelab' } as Me
    const { result } = renderAt('/s/homelab')
    expect(result.current.canCreate).toBe(true)
    act(() => result.current.createRoot())
    expect(state.mutate).toHaveBeenCalledWith(
      { spaceId: 's1', parentId: null, title: 'Untitled' },
      expect.anything(),
    )
  })

  it('falls back to the first editable space outside a space route', () => {
    state.spaces = [space('s1', 'reader', 'VIEWER'), space('s2', 'editor', 'EDITOR')]
    state.me = { role: 'MEMBER', workspaceName: 'Homelab' } as Me
    const { result } = renderAt('/')
    expect(result.current.canCreate).toBe(true)
    act(() => result.current.createRoot())
    expect(state.mutate.mock.calls[0][0]).toMatchObject({ spaceId: 's2' })
  })

  it('hides New page from a reader with no editable space', () => {
    state.spaces = [space('s1', 'homelab', 'VIEWER')]
    state.me = { role: 'MEMBER', workspaceName: 'Homelab' } as Me
    const { result } = renderAt('/s/homelab')
    expect(result.current.canCreate).toBe(false)
  })

  it('hides New page when there are no spaces', () => {
    state.spaces = []
    state.me = { role: 'MEMBER', workspaceName: 'Homelab' } as Me
    const { result } = renderAt('/')
    expect(result.current.canCreate).toBe(false)
  })
})
