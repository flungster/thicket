import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { queryKeys } from '../../api/query-key'
import {
  deriveKey,
  useCollectionViews,
  useConvertToCollection,
  useCreateCollection,
  useCreateRow,
  useCreateView,
  useDeleteView,
  useRenameView,
  useSaveSchema,
  useSetProperty,
  useTurnBackIntoPage,
  useUnsetProperty,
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
    api: {
      GET: call('GET'),
      POST: call('POST'),
      PUT: call('PUT'),
      PATCH: call('PATCH'),
      DELETE: call('DELETE'),
    },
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

  it('sets a property under the row version', async () => {
    const { result } = setup(() => useSetProperty('p1'))
    await act(() =>
      result.current.mutateAsync({ rowId: 'r1', version: 4, key: 'status', value: 'Doing' }),
    )
    expect(calls[0]).toMatchObject({
      method: 'PATCH',
      path: '/pages/{pageId}/properties',
      options: {
        params: { path: { pageId: 'r1' }, header: { 'If-Match': '"4"' } },
        body: { set: { status: 'Doing' } },
      },
    })
  })

  it('unsets a property', async () => {
    const { result } = setup(() => useUnsetProperty('p1'))
    await act(() => result.current.mutateAsync({ rowId: 'r1', version: 2, key: 'due' }))
    expect(calls[0]).toMatchObject({
      method: 'PATCH',
      options: { body: { unset: ['due'] } },
    })
  })

  it('saves the schema under its ETag', async () => {
    const { result } = setup(() => useSaveSchema('p1'))
    const schema = { properties: [{ key: 'a', name: 'A', type: 'TEXT' as const }] }
    await act(() => result.current.mutateAsync({ schema, etag: '"3"' }))
    expect(calls[0]).toMatchObject({
      method: 'PUT',
      path: '/collections/{pageId}/schema',
      options: {
        params: { path: { pageId: 'p1' }, header: { 'If-Match': '"3"' } },
        body: { schema },
      },
    })
  })

  it('creates a row', async () => {
    const { result } = setup(() => useCreateRow('p1'))
    await act(() => result.current.mutateAsync({ title: 'New row' }))
    expect(calls[0]).toMatchObject({
      method: 'POST',
      path: '/collections/{pageId}/rows',
      options: { body: { title: 'New row', properties: undefined } },
    })
  })
})

describe('deriveKey', () => {
  it('lowercases and replaces anything unusable', () => {
    expect(deriveKey('Due Date', new Set())).toBe('due_date')
    expect(deriveKey('Hello, World!', new Set())).toBe('hello_world')
  })

  it('suffixes numbers on clashes with taken keys', () => {
    const taken = new Set(['due_date', 'due_date_2'])
    expect(deriveKey('Due Date', taken)).toBe('due_date_3')
  })

  it('avoids the reserved keys title and thicket', () => {
    expect(deriveKey('Title', new Set())).toBe('title_2')
    expect(deriveKey('Thicket', new Set())).toBe('thicket_2')
  })

  it('falls back to property when nothing usable is left', () => {
    expect(deriveKey('123', new Set())).toBe('property')
    expect(deriveKey('***', new Set())).toBe('property')
  })
})
