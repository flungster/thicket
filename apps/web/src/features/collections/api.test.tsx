import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '../../api/query-key'
import {
  useCollectionViews,
  useConvertToCollection,
  useCreateCollection,
  useCreateView,
  useDeleteView,
  useRenameView,
  useTurnBackIntoPage,
} from './api'

const calls = vi.hoisted(() => [] as { method: string; path: string; options: unknown }[])
const respond = vi.hoisted(() => ({
  with: undefined as unknown,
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

const view = { id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 2 }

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

describe('collection hooks', () => {
  beforeEach(() => {
    calls.length = 0
    respond.with = {}
  })

  it('lists the views of a collection', async () => {
    respond.with = { items: [view] }
    const { result } = setup(() => useCollectionViews('p1'))
    await waitFor(() => expect(result.current.data).toEqual([view]))
    expect(calls[0]?.path).toBe('/collections/{pageId}/views')
    expect(calls[0]?.options).toEqual({ params: { path: { pageId: 'p1' } } })
  })

  it('creates a view and refreshes the tabs', async () => {
    const { result, invalidate } = setup(() => useCreateView('p1'))
    await act(() => result.current.mutateAsync({ name: 'Board', type: 'BOARD' } as never))
    expect(calls[0]).toMatchObject({
      method: 'POST',
      path: '/collections/{pageId}/views',
      options: { body: { name: 'Board', type: 'BOARD' } },
    })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') })
  })

  it('renames a view under its version', async () => {
    const { result } = setup(() => useRenameView('p1'))
    await act(() => result.current.mutateAsync({ view: view as never, name: 'Tasks' }))
    expect(calls[0]).toMatchObject({
      method: 'PUT',
      path: '/views/{viewId}',
      options: {
        params: { path: { viewId: 'v1' }, header: { 'If-Match': '"2"' } },
        body: { name: 'Tasks' },
      },
    })
  })

  it('deletes a view', async () => {
    const { result } = setup(() => useDeleteView('p1'))
    await act(() => result.current.mutateAsync('v1'))
    expect(calls[0]).toMatchObject({ method: 'DELETE', path: '/views/{viewId}' })
  })

  it('converts a page and refreshes it everywhere', async () => {
    const { result, invalidate } = setup(() => useConvertToCollection())
    await act(() => result.current.mutateAsync({ pageId: 'p1' }))
    expect(calls[0]).toMatchObject({ method: 'POST', path: '/pages/{pageId}/collection' })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.page('p1') })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.spaces })
  })

  it('turns a collection back and drops its views', async () => {
    const { result, client } = setup(() => useTurnBackIntoPage())
    const remove = vi.spyOn(client, 'removeQueries')
    await act(() => result.current.mutateAsync({ pageId: 'p1' }))
    expect(calls[0]).toMatchObject({
      method: 'DELETE',
      path: '/pages/{pageId}/collection',
    })
    expect(remove).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') })
  })

  it('creates a page and converts it in one go', async () => {
    respond.with = { id: 'p9' }
    const { result, invalidate } = setup(() => useCreateCollection())
    await act(() => result.current.mutateAsync({ spaceId: 's1' }))
    expect(calls.map((c) => `${c.method} ${c.path}`)).toEqual([
      'POST /pages',
      'POST /pages/{pageId}/collection',
    ])
    expect(calls[0]?.options).toEqual({
      body: { spaceId: 's1', parentId: null, title: 'Untitled' },
    })
    expect(calls[1]?.options).toEqual({ params: { path: { pageId: 'p9' } } })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.spaces })
  })
})
