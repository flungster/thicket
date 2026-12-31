import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '../../api/query-key'
import {
  useChildren,
  useCreatePage,
  useDeletePage,
  undoMoveBody,
  useMovePage,
  useRenamePage,
} from './api'

const calls = vi.hoisted(() => [] as { method: string; path: string; options: unknown }[])
const respond = vi.hoisted(() => ({
  with: undefined as unknown,
}))
const toastActions = vi.hoisted(() => [] as { label?: string; onAction?: () => void }[])
vi.mock('../../components/ui/toast', () => ({
  useToast: () => ({
    toast: (
      _title?: string,
      _description?: unknown,
      action?: { label?: string; onAction?: () => void },
    ) => {
      if (action) toastActions.push(action)
    },
  }),
}))
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path, options })
    return respond.with
  }
  return {
    api: { GET: call('GET'), POST: call('POST'), PUT: call('PUT'), DELETE: call('DELETE') },
    unwrap: async (request: Promise<unknown>) => {
      const result = await request
      if (result instanceof Error) throw result
      return result
    },
  }
})

const node = (id: string) => ({ id, spaceId: 's', title: id })

function setup<T>(hook: () => T) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const invalidate = vi.spyOn(client, 'invalidateQueries')
  const rendered = renderHook(hook, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
  return { client, invalidate, ...rendered }
}

describe('tree hooks', () => {
  beforeEach(() => {
    calls.length = 0
    respond.with = {}
  })

  it('lists the children of a node', async () => {
    respond.with = { items: [node('a')] }
    const { result } = setup(() => useChildren('s', 'p'))
    await waitFor(() => expect(result.current.data).toEqual([node('a')]))
    expect(calls[0]?.options).toEqual({
      params: { path: { spaceId: 's' }, query: { parentId: 'p' } },
    })
  })

  it('refreshes the trees after creating and deleting', async () => {
    const { result, invalidate } = setup(() => ({
      create: useCreatePage(),
      remove: useDeletePage(),
    }))
    await act(() => result.current.create.mutateAsync({ spaceId: 's', title: 'New' }))
    await act(() => result.current.remove.mutateAsync('a'))
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'POST /pages',
      'DELETE /pages/{pageId}',
    ])
    // Deleting also refreshes the trash, whose Undo restores from (FE§8.5).
    expect(invalidate).toHaveBeenCalledTimes(3)
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.spaces })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.trash })
  })

  it('renames under the current version and caches the answer', async () => {
    respond.with = { id: 'a', version: 3, title: 'old', contentMd: 'body', frontmatterRaw: '' }
    const { result, client } = setup(() => useRenamePage())
    await act(() => result.current.mutateAsync({ id: 'a', title: 'new' }))
    expect(calls[1]?.options).toMatchObject({
      params: { header: { 'If-Match': '"3"' } },
      body: { title: 'new', contentMd: 'body' },
    })
    expect(client.getQueryData(queryKeys.page('a'))).toBe(respond.with)
  })

  it('puts the tree back when a move fails', async () => {
    respond.with = new Error('refused')
    const { result, client } = setup(() => useMovePage())
    const root = queryKeys.treeChildren('s')
    client.setQueryData(root, [node('a'), node('b')])
    await act(async () => {
      await result.current
        .mutateAsync({ id: 'b', spaceId: 's', body: { beforeId: 'a' } })
        .catch(() => undefined)
    })
    expect(client.getQueryData(root)).toEqual([node('a'), node('b')])
  })
})

describe('undo after a move (R9-F04, R9-F19)', () => {
  beforeEach(() => {
    calls.length = 0
    respond.with = {}
    toastActions.length = 0
  })

  it('targets the old parent even when the body named a new one', async () => {
    respond.with = {}
    const { result, client } = setup(() => useMovePage())
    // The old parent's children are cached with b between a and c.
    client.setQueryData(queryKeys.treeChildren('s', 'oldp'), [node('a'), node('b'), node('c')])
    // Move b into newp: the body names the destination.
    await act(() =>
      result.current.mutateAsync({
        id: 'b',
        spaceId: 's',
        fromParentId: 'oldp',
        toParentId: 'newp',
        body: { parentId: 'newp' },
      }),
    )
    // Click the toast's Undo and check where it sends the page.
    const undo = toastActions.at(-1)?.onAction
    expect(undo).toBeInstanceOf(Function)
    await act(async () => {
      undo?.()
      await Promise.resolve()
      await Promise.resolve()
    })
    const undoCalls = calls.filter((c) => c.method === 'POST' && c.path === '/pages/{pageId}/move')
    expect(undoCalls).toHaveLength(2) // the move, then its undo
    const body = (undoCalls.at(-1)?.options as { body: Record<string, unknown> }).body
    // The undo names the old parent and its old neighbour — never newp.
    expect(body).toEqual({ parentId: 'oldp', afterId: 'a' })
  })

  it('fetches the old parent when its children were never cached', async () => {
    respond.with = { items: [node('a'), node('b')] }
    const { result, client } = setup(() => useMovePage())
    // Nothing cached for oldp: a Move to from outside the tree.
    expect(client.getQueryData(queryKeys.treeChildren('s', 'oldp'))).toBeUndefined()
    await act(() =>
      result.current.mutateAsync({ id: 'b', spaceId: 's', fromParentId: 'oldp', body: {} }),
    )
    // The old list was fetched before the move ran.
    const treeCalls = calls.filter((c) => c.method === 'GET' && c.path === '/spaces/{spaceId}/tree')
    expect(treeCalls).toHaveLength(1)
  })

  it('does not fetch the old parent when it is already cached', async () => {
    respond.with = {}
    const { result, client } = setup(() => useMovePage())
    client.setQueryData(queryKeys.treeChildren('s', 'oldp'), [node('b')])
    await act(() =>
      result.current.mutateAsync({ id: 'b', spaceId: 's', fromParentId: 'oldp', body: {} }),
    )
    const treeCalls = calls.filter((c) => c.method === 'GET' && c.path === '/spaces/{spaceId}/tree')
    expect(treeCalls).toEqual([])
  })
})

describe('undoMoveBody', () => {
  const old = [node('a'), node('b'), node('c')]

  it('moves the page back after its old previous neighbour', () => {
    // The page sat between a and c; Undo anchors after a.
    expect(undoMoveBody(old, 'b', 'p')).toEqual({ parentId: 'p', afterId: 'a' })
  })

  it('moves a first page back before its old next neighbour', () => {
    expect(undoMoveBody(old, 'a', 'p')).toEqual({ parentId: 'p', beforeId: 'b' })
  })

  it('moves a last page back after its old previous neighbour', () => {
    expect(undoMoveBody(old, 'c', 'p')).toEqual({ parentId: 'p', afterId: 'b' })
  })

  it('moves a lone page back to the parent without an anchor', () => {
    expect(undoMoveBody([node('x')], 'x', 'p')).toEqual({ parentId: 'p' })
  })

  it('names the destination space for a root move', () => {
    expect(undoMoveBody(undefined, 'x', null, 's')).toEqual({
      parentId: null,
      spaceId: 's',
    })
    // In-space moves need no spaceId, even at the root.
    expect(undoMoveBody(undefined, 'x', null)).toEqual({ parentId: null })
  })
})
