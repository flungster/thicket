import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const get = vi.hoisted(() => vi.fn())
vi.mock('../../api/client', () => ({
  api: { GET: (...args: unknown[]) => get(...args) },
  // The real unwrap awaits and checks the envelope; here the response is the
  // payload itself.
  unwrap: async (promise: Promise<unknown>) => promise,
}))

import { useSearch } from './api'

const RESPONSE = { items: [], nextCursor: null }

function renderSearch(filters: Parameters<typeof useSearch>[1] = {}) {
  const client = new QueryClient()
  const hook = renderHook((props: Parameters<typeof useSearch>[1]) => useSearch('cat', props), {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
    initialProps: filters,
  })
  return { client, hook }
}

function lastQuery() {
  return get.mock.calls.at(-1)?.[1]?.params?.query as Record<string, string>
}

beforeEach(() => {
  get.mockReset()
  get.mockResolvedValue(RESPONSE)
})

describe('useSearch filters (V1.2-T12)', () => {
  it('sends no filter parameters by default', async () => {
    renderSearch()
    await waitFor(() => expect(get).toHaveBeenCalled())
    expect(lastQuery()).toEqual({ q: 'cat' })
  })

  it('sends spaceId, tag and updatedAfter when set', async () => {
    renderSearch({ spaceId: 's1', tag: 'guides', updatedAfter: '2026-06-08T00:00:00.000Z' })
    await waitFor(() => expect(get).toHaveBeenCalled())
    expect(lastQuery()).toEqual({
      q: 'cat',
      spaceId: 's1',
      tag: 'guides',
      updatedAfter: '2026-06-08T00:00:00.000Z',
    })
  })

  it('keys each filter combination separately so switching refetches', async () => {
    const { client, hook } = renderSearch()
    await waitFor(() => expect(get).toHaveBeenCalledTimes(1))
    hook.rerender({ spaceId: 's1' })
    await waitFor(() => expect(get).toHaveBeenCalledTimes(2))
    hook.rerender({ tag: 'guides' })
    await waitFor(() => expect(get).toHaveBeenCalledTimes(3))
    // One cached query per combination: the filters are part of the key.
    expect(client.getQueryCache().findAll()).toHaveLength(3)
  })
})
