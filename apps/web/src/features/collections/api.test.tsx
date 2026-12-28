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
  useViewGroups,
  useViewRows,
  refreshAfterJob,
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
    // A function responder answers per request; a value is returned for all.
    return typeof respond.with === 'function'
      ? await (respond.with as (m: string, p: string) => unknown)(method, path)
      : respond.with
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

  it('sends the viewer time zone with query and groups requests', async () => {
    respond.with = (_method: string, path: string) => {
      // Both endpoints answer empty lists.
      if (path.endsWith('/groups')) return { items: [] } // groups...
      return { items: [], pageLinks: [] } // ... and rows.
    }
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone
    setup(() => useViewRows('p1', 'v1')) // the grid pages rows...
    setup(() => useViewGroups('p1', 'v1')) // and lists groups.

    await waitFor(() => expect(calls.length).toBeGreaterThanOrEqual(2))
    for (const call of calls) {
      expect((call.options as { body?: Record<string, unknown> }).body).toMatchObject({
        timeZone: zone, // the viewer's own zone (COL§3.2 TODAY filter).
      })
    }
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
    await act(() => result.current.mutateAsync({ version: 4, key: 'status', value: 'Doing' }))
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
    await act(() => result.current.mutateAsync({ version: 2, key: 'due' }))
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

  it('invalidates the views when job polling fails', async () => {
    const schema = { properties: [{ key: 'a', name: 'A', type: 'TEXT' as const }] }
    respond.with = (_method: string, path: string) => {
      // the save succeeds...
      if (path.startsWith('/jobs/')) return new Error('gone') // ... but the job poll fails...
      return { jobIds: ['j1'] } // ... and reports one rename job.
    }
    const { result, invalidate } = setup(() => useSaveSchema('p1'))
    await act(async () => {
      await result.current.mutateAsync({ schema, etag: '"3"' })
    })
    // The failed poll still refreshes the rows, so nothing is left stale.
    await waitFor(() =>
      expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') }),
    )
  })

  it.each(['SUCCEEDED', 'gone'])('refreshes the schema too after a job (%s)', async (status) => {
    respond.with = status === 'gone' ? new Error('gone') : { id: 'j1', status }
    const client = new QueryClient()
    const invalidate = vi.spyOn(client, 'invalidateQueries')
    await refreshAfterJob(client, 'p1', 'j1')
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionViews('p1') })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.collectionSchema('p1') })
  })

  it('creates a row', async () => {
    respond.with = { id: 'r9' }
    const track = vi.fn()
    const { result } = setup(() => useCreateRow('p1', track))
    await act(() => result.current.mutateAsync({ title: 'New row' }))
    expect(track).toHaveBeenCalledWith('r9')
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

describe('quick edits keep the server version', () => {
  it('sends the tracked response version after a quick edit', async () => {
    respond.with = { version: 7 } // the server bumps the row on every write...
    const { result } = setup(() => useSetProperty('p1', 'r1'))
    await act(async () => {
      // The text commit sends the caller's version...
      await result.current.mutateAsync({ version: 4, key: 'title', value: 'Text' })
    })
    expect(ifMatch(calls[0])).toBe('"4"') // the query data said 4...
    await act(async () => {
      // ... and the checkbox click sends 7, not the stale 4...
      await result.current.mutateAsync({ version: 4, key: 'done', value: true })
    })
    expect(ifMatch(calls[1])).toBe('"7"') // ... the tracked response version...
    expect(calls[1]?.options).toMatchObject({ body: { set: { done: true } } }) // ... with the checkbox value.
  })

  it('never sends a version lower than what was tracked', async () => {
    respond.with = { version: 9 } // ... even when the caller knows a newer one...
    const { result } = setup(() => useSetProperty('p1', 'r2'))
    await act(async () => {
      await result.current.mutateAsync({ version: 10, key: 'a', value: 1 })
    })
    expect(ifMatch(calls[0])).toBe('"10"') // the higher of 9 and 10 is sent...
    await act(async () => {
      await result.current.mutateAsync({ version: 8, key: 'b', value: 2 })
    })
    expect(ifMatch(calls[1])).toBe('"9"') // ... and the stale 8 is rejected.
  })

  it('toasts and invalidates rows when a write fails', async () => {
    respond.with = new Error('version conflict') // forced 409/412...
    const { result, invalidate } = setup(() => useSetProperty('p1', 'r3'))
    let error: unknown = null
    await act(async () => {
      try {
        await result.current.mutateAsync({ version: 4, key: 'a', value: true })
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

/** The rows query key a grid uses for one view with no draft override. */
const ROWS_KEY = [...queryKeys.collectionViews('p1'), 'v1', 'rows', JSON.stringify(null)] as const

/** cachedProps reads one row's properties out of the seeded rows cache. */
function cachedProps(client: QueryClient, rowId: string): Record<string, unknown> | undefined {
  const data = client.getQueryData(ROWS_KEY) as
    | { pages?: Array<{ items?: Array<{ id: string; properties?: Record<string, unknown> }> }> }
    | undefined
  const row = data?.pages?.flatMap((p) => p.items ?? []).find((r) => r.id === rowId)
  return row?.properties
}

function seedRows(client: QueryClient, properties: Record<string, unknown>): void {
  act(() => {
    client.setQueryData(ROWS_KEY, {
      pages: [{ items: [{ id: 'r1', title: 'Row one', properties }], pageLinks: [], total: 1 }],
      pageParams: [undefined],
    })
  })
}

describe('quick picks build on the pending value', () => {
  it('updates the cache at once so a second pick keeps the first value', async () => {
    let resolve!: (value: unknown) => void // both writes wait for the server...
    respond.with = new Promise((r) => {
      resolve = r
    }) // ... so nothing refetches in between.
    const { result, client } = setup(() => useSetProperty('p1', 'r1'))
    seedRows(client, {})

    const first = result.current.mutateAsync({ version: 4, key: 'tags', value: ['a'] })
    first.catch(() => {}) // its failure is not expected, but only the cache matters here...
    await act(async () => {}) // flush: write one is in flight, cache updated...

    const pending = cachedProps(client, 'r1') ?? {} // the second toggle reads that value...
    const next = [...((pending.tags as string[]) ?? []), 'b'] // and builds on it...
    const second = result.current.mutateAsync({ version: 4, key: 'tags', value: next })
    second.catch(() => {}) // queued behind the first...

    await act(async () => {
      resolve({})
    }) // the server answers both, in order...
    await act(async () => {
      await Promise.all([first, second])
    }) // both writes finish...

    expect(calls[1]?.options).toMatchObject({ body: { set: { tags: ['a', 'b'] } } }) // the last request holds both values
  })

  it('updates a parked row, which is cached outside the paged results', async () => {
    respond.with = new Promise(() => {}) // the write hangs: nothing refetches.
    const { result, client } = setup(() => useSetProperty('p1', 'r1'))
    const key = [...queryKeys.collectionViews('p1'), 'parked', 'r1']
    client.setQueryData(key, { items: [{ id: 'r1', properties: {} }], pageLinks: [], total: 1 })

    await act(async () => {
      result.current.mutate({ version: 4, key: 'tags', value: ['a'] })
    })

    // The next pick reads this row; without the pending value it would send only its own.
    expect(client.getQueryData(key)).toMatchObject({ items: [{ properties: { tags: ['a'] } }] })
  })

  it('restores a parked row when a write fails', async () => {
    respond.with = new Error('version conflict')
    const { result, client } = setup(() => useSetProperty('p1', 'r1'))
    const key = [...queryKeys.collectionViews('p1'), 'parked', 'r1']
    client.setQueryData(key, { items: [{ id: 'r1', properties: { tags: ['x'] } }], pageLinks: [] })

    await act(async () => {
      await result.current.mutateAsync({ version: 4, key: 'tags', value: ['y'] }).catch(() => {})
    })

    expect(client.getQueryData(key)).toMatchObject({ items: [{ properties: { tags: ['x'] } }] })
  })

  it('updates the cache for unsets too', async () => {
    respond.with = new Promise(() => {}) // still no refetch...
    const { result, client } = setup(() => useUnsetProperty('p1', 'r1'))
    seedRows(client, { tags: ['a'] })

    await act(async () => {
      result.current.mutate({ version: 4, key: 'tags' })
    })
    expect(cachedProps(client, 'r1')).toEqual({}) // the cleared value is out of the cache...
  })

  it('restores the cached row when a write fails', async () => {
    let reject!: (error: Error) => void // the write hangs until refused...
    respond.with = new Promise((_resolve, r) => {
      reject = r
    }) // ... so nothing refetches...
    const { result, client } = setup(() => useSetProperty('p1', 'r1'))
    seedRows(client, { tags: ['x'] })

    const pending = result.current.mutateAsync({
      version: 4,
      key: 'tags',
      value: ['y'],
    })
    const settled = pending.catch(() => {}) // the failure is expected; only the cache matters here...
    await act(async () => {}) // flush the optimistic update...
    expect(cachedProps(client, 'r1')).toEqual({ tags: ['y'] }) // the pending value is in...

    await act(async () => {
      reject(new Error('version conflict'))
    }) // then it fails...
    await act(async () => {
      await settled
    }) // ... and the old value comes back.
    expect(cachedProps(client, 'r1')).toEqual({ tags: ['x'] }) // the cache is restored.
  })

  it('restores a failed unset', async () => {
    let reject!: (error: Error) => void // ... like for unsets...
    respond.with = new Promise((_resolve, r) => {
      reject = r
    }) // ... nothing refetches...
    const { result, client } = setup(() => useUnsetProperty('p1', 'r1'))
    seedRows(client, { tags: ['x'] })

    const pending = result.current.mutateAsync({ version: 4, key: 'tags' })
    const settled = pending.catch(() => {}) // the failure is expected; only the cache matters here...
    await act(async () => {}) // flush the optimistic update...
    expect(cachedProps(client, 'r1')).toEqual({}) // the cleared value is out...

    await act(async () => {
      reject(new Error('version conflict'))
    }) // then it fails...
    await act(async () => {
      await settled
    }) // ... and the value comes back.
    expect(cachedProps(client, 'r1')).toEqual({ tags: ['x'] }) // the cache is restored.
  })
})

describe('refetches around pending picks', () => {
  /** A server with one row; each response waits until the test releases it. */
  function heldServer() {
    let tags: string[] = []
    const held: { kind: string; release: (fail?: boolean) => Promise<void> }[] = []
    respond.with = (method: string) =>
      new Promise((resolve) => {
        const answer = method === 'PATCH' ? {} : { items: [row(tags)], pageLinks: [], total: 1 }
        held.push({
          kind: method === 'PATCH' ? 'write' : 'query',
          release: (fail) =>
            act(async () => {
              if (method === 'PATCH' && !fail) {
                const patch = calls.filter((c) => c.method === 'PATCH')[written++]
                tags = (patch.options as { body: { set: { tags: string[] } } }).body.set.tags
              }
              resolve(fail ? new Error('refused') : answer)
              await new Promise((done) => setTimeout(done))
            }),
        })
      })
    let written = 0
    const row = (value: string[]) => ({ id: 'r1', properties: { tags: value } })
    const take = (kind: string) => {
      const index = held.findIndex((entry) => entry.kind === kind)
      expect(index).toBeGreaterThanOrEqual(0)
      return held.splice(index, 1)[0].release
    }
    return { take, waiting: () => held.map((entry) => entry.kind) }
  }

  async function picker() {
    const server = heldServer()
    const { result, client } = setup(() => ({
      rows: useViewRows('p1', 'v1'),
      write: useSetProperty('p1', 'r1'),
    }))
    await server.take('query')()
    const pick = (tags: string[]) =>
      act(async () => {
        result.current.write.mutate({ version: 4, key: 'tags', value: tags })
      })
    return { server, client, pick, shown: () => cachedProps(client, 'r1')?.tags }
  }

  it('drops a refetch that started before the pick', async () => {
    const { server, client, pick, shown } = await picker()
    act(() => void client.invalidateQueries())
    const stale = server.take('query')
    await pick(['a'])
    await stale()
    expect(shown()).toEqual(['a'])
  })

  it('refetches only after the last pending write', async () => {
    const { server, pick, shown } = await picker()
    await pick(['a'])
    await pick(['a', 'b'])
    await server.take('write')()
    expect(server.waiting()).toEqual(['write']) // no refetch that would answer ['a'].
    expect(shown()).toEqual(['a', 'b'])
    await server.take('write')()
    expect(server.waiting()).toEqual(['query'])
  })

  it('keeps a later pick when an earlier write fails', async () => {
    const { server, pick, shown } = await picker()
    await pick(['a'])
    await pick(['a', 'b'])
    await server.take('write')(true)
    expect(shown()).toEqual(['a', 'b'])
  })
})

/** The views cache of one collection, as an array of saved views. */
const VIEWS_KEY = queryKeys.collectionViews('p1')

/** cachedView reads one saved view out of the seeded views cache. */
function cachedView(client: QueryClient, id: string) {
  const views = client.getQueryData(VIEWS_KEY) as
    Array<{ id: string; definition: Record<string, unknown> }> | undefined
  return views?.find((view) => view.id === id)
}

describe('a quick layout save keeps the saved filter', () => {
  it('updates the cached view definition at once', async () => {
    let resolve!: (value: unknown) => void // both saves wait for the server...
    respond.with = new Promise((r) => {
      resolve = r
    }) // ... so nothing refetches in between.
    const viewData = { id: 'v8', name: 'All', type: 'TABLE' as const, definition: {}, version: 2 }
    const { result, client } = setup(() => useSaveViewDefinition('p1', 'v8'))
    act(() => {
      client.setQueryData(VIEWS_KEY, [viewData])
    })

    const filter = { property: 'status', op: 'EQ', value: 'Todo' } // the draft's filter...
    const first = result.current.mutateAsync({ view: viewData as never, definition: { filter } })
    first.catch(() => {}) // its failure is not expected; only the cache matters here...
    await act(async () => {}) // flush: save one is in flight, cache updated...

    const cached = cachedView(client, 'v8') // the resize reads that definition...
    expect(cached?.definition).toEqual({ filter }) // ... and starts from the saved filter...
    const layoutSave = { ...(cached?.definition ?? {}), columns: [{ key: 'status' }] } // ... plus its layout.
    const second = result.current.mutateAsync({ view: cached as never, definition: layoutSave })
    second.catch(() => {}) // queued behind the first...

    await act(async () => {
      resolve({ ...viewData, version: 3 })
    }) // the server answers both...
    await act(async () => {
      await second
    }) // ... and they finish in order.

    expect((calls[1]?.options as { body: unknown }).body).toEqual({ definition: layoutSave }) // the request keeps both
  })

  it('restores the cached view when a save fails', async () => {
    let reject!: (error: Error) => void // the save hangs until refused...
    respond.with = new Promise((_resolve, r) => {
      reject = r
    }) // ... so nothing refetches...
    const viewData = {
      id: 'v8',
      name: 'All',
      type: 'TABLE' as const,
      definition: { columns: [{ key: 'a' }] },
      version: 2,
    }
    const { result, client } = setup(() => useSaveViewDefinition('p1', 'v8'))
    act(() => {
      client.setQueryData(VIEWS_KEY, [viewData])
    })

    const pending = result.current.mutateAsync({
      view: viewData as never,
      definition: { filter: {} },
    })
    const settled = pending.catch(() => {}) // the failure is expected; only the cache matters here...
    await act(async () => {}) // flush the optimistic update...
    expect(cachedView(client, 'v8')?.definition).toEqual({ filter: {} }) // the pending definition is in...

    await act(async () => {
      reject(new Error('version conflict'))
    }) // then it fails...
    await act(async () => {
      await settled
    }) // ... and the old one comes back.
    expect(cachedView(client, 'v8')?.definition).toEqual({ columns: [{ key: 'a' }] }) // the cache is restored.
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

  it('keeps names sharing their first 64 characters apart', () => {
    const base = 'a'.repeat(64)
    // The suffix has to fit the limit too; otherwise this never returns.
    expect(deriveKey('a'.repeat(70), new Set([base]))).toBe(`${'a'.repeat(62)}_2`)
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
