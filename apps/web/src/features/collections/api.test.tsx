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
  useSaveViewDefinition,
  useSetProperty,
  useTurnBackIntoPage,
  useUnsetProperty,
} from './api'

const calls = vi.hoisted(() => [] as { method: string; path: string; options: unknown }[])
const respond = vi.hoisted(() => ({
  with: undefined as unknown,
}))
const toastSpy = vi.hoisted(() => ({
  fn: undefined as ((t: string, d?: string) => void) | undefined,
}))
vi.mock('../../components/ui/toast', () => ({
  useToast: () => ({
    toast: (title: string, description?: string) => toastSpy.fn?.(title, description),
  }),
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
    const { result } = setup(() => useSetProperty('p1', 'r1'))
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
    const { result } = setup(() => useUnsetProperty('p1', 'r1'))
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

/** Reads the If-Match header a hook sent for one call. */
function ifMatch(call: { options?: unknown } | undefined): string | undefined {
  const params = (call?.options as { params?: unknown } | undefined)?.params
  return (params as { header?: Record<string, string> })?.header?.['If-Match'] ?? undefined
}

beforeEach(() => {
  calls.length = 0 // a fresh call log for every test...
  respond.with = {} // ... a neutral response...
  toastSpy.fn = vi.fn() // ... and a fresh toast spy.
})

describe('quick edits keep the server version (R6-F24)', () => {
  it('sends the tracked response version after a quick edit', async () => {
    respond.with = { version: 7 } // the server bumps the row on every write...
    const { result } = setup(() => useSetProperty('p1', 'r1'))
    await act(async () => {
      // The text commit sends the caller's version...
      await result.current.mutateAsync({ rowId: 'r1', version: 4, key: 'title', value: 'Text' })
    })
    expect(ifMatch(calls[0])).toBe('"4"') // the query data said 4...
    await act(async () => {
      // ... and the checkbox click sends 7, not the stale 4...
      await result.current.mutateAsync({ rowId: 'r1', version: 4, key: 'done', value: true })
    })
    expect(ifMatch(calls[1])).toBe('"7"') // ... the tracked response version...
    expect(calls[1]?.options).toMatchObject({ body: { set: { done: true } } }) // ... with the checkbox value.
  })

  it('never sends a version lower than what was tracked', async () => {
    respond.with = { version: 9 } // ... even when the caller knows a newer one...
    const { result } = setup(() => useSetProperty('p1', 'r2'))
    await act(async () => {
      await result.current.mutateAsync({ rowId: 'r2', version: 10, key: 'a', value: 1 })
    })
    expect(ifMatch(calls[0])).toBe('"10"') // the higher of 9 and 10 is sent...
    await act(async () => {
      await result.current.mutateAsync({ rowId: 'r2', version: 8, key: 'b', value: 2 })
    })
    expect(ifMatch(calls[1])).toBe('"9"') // ... and the stale 8 is rejected.
  })

  it('toasts and invalidates rows when a write fails', async () => {
    respond.with = new Error('version conflict') // forced 409/412...
    const { result, invalidate } = setup(() => useSetProperty('p1', 'r3'))
    let error: unknown = null
    await act(async () => {
      try {
        await result.current.mutateAsync({ rowId: 'r3', version: 4, key: 'a', value: true })
      } catch (e) {
        error = e // ... is surfaced...
      }
    })
    expect(error).toBeInstanceOf(Error)
    // ... with a toast (description is undefined)...
    expect(toastSpy.fn).toHaveBeenCalledWith('Could not save the change', undefined)
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') }) // ... and the rows are invalidated.
  })

  it('tracks view versions for definition saves', async () => {
    respond.with = { ...view, version: 3 } // the PUT answers with a bumped view...
    const { result } = setup(() => useSaveViewDefinition('p1', 'v1'))
    await act(async () => {
      await result.current.mutateAsync({ view: view as never, definition: {} })
    })
    expect(ifMatch(calls[0])).toBe('"2"') // the view's own version...
    await act(async () => {
      await result.current.mutateAsync({ view: view as never, definition: {} })
    })
    expect(ifMatch(calls[1])).toBe('"3"') // ... then the tracked response version.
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
