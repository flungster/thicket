import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { PageLinkCell, PersonCell } from './link-cells'
import type { SchemaProperty } from './api'

const PG_ID = '11111111-2222-3333-4444-555555555555'

const calls = vi.hoisted(() => [] as { method: string; path: string; options?: unknown }[])
vi.mock('../../api/client', () => {
  // The component checks instanceof ApiError; both sides must share this class.
  class ApiError extends Error {
    readonly status: number
    readonly code: string
    constructor(status: number, code: string, message: string) {
      super(message)
      this.status = status
      this.code = code
    }
  }
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path, options })
    if (path === '/spaces/{spaceId}/members') {
      return {
        items: [
          { user: { id: 'u1', displayName: 'Ann', username: 'ann' }, role: 'OWNER' },
          { user: { id: 'u2', displayName: 'Bo', username: 'bo' }, role: 'EDITOR' },
        ],
      }
    }
    if (path === '/pages/suggest') {
      const qRaw = (options as { params?: { query?: Record<string, unknown> } })?.params?.query?.q
      const q = typeof qRaw === 'string' ? (qRaw as string) : ''
      if (q === 'fail') {
        return Promise.reject(new ApiError(503, 'SEARCH', 'The search index is down'))
      }
      return { items: [{ id: PG_ID, title: 'Switch docs' }] }
    }
    return {}
  }
  return {
    api: {
      GET: call('GET'),
      POST: call('POST'),
      PUT: call('PUT'),
      PATCH: call('PATCH'),
      DELETE: call('DELETE'),
    },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
    ApiError,
  }
})

// jsdom lays out nothing; Radix needs a measurable box.
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    value: 600,
  })
})

afterEach(() => {
  cleanup()
  calls.length = 0
})

const owner: SchemaProperty = { key: 'owner', name: 'Owner', type: 'PERSON' }
const related: SchemaProperty = { key: 'related', name: 'Related', type: 'PAGE_LINK' }

function rowOf(value: unknown) {
  return {
    id: 'r1',
    title: 'Row one',
    icon: null,
    position: 'a0',
    properties: { owner: undefined, related: value },
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 7,
  }
}

describe('PersonCell', () => {
  it('picks a member username from the space', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PersonCell property={owner} row={rowOf(null)} pageId="p1" spaceId="s1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Owner' }))
    fireEvent.click(await screen.findByTestId('person-bo'))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH')?.options).toMatchObject({
      params: { path: { pageId: 'r1' }, header: { 'If-Match': '"7"' } },
      body: { set: { owner: 'bo' } },
    })
  })

  it('clears when the set member is picked again', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PersonCell
            property={owner}
            row={{ ...rowOf(null), properties: { owner: 'bo' } }}
            pageId="p1"
            spaceId="s1"
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Owner' }))
    fireEvent.click(await screen.findByTestId('person-bo'))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH')?.options).toMatchObject({
      body: { unset: ['owner'] },
    })
  })
})

describe('PageLinkCell', () => {
  it('picks a suggested page and stores [[Title|uuid]]', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell property={related} row={rowOf(null)} titles={new Map()} pageId="p1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Related' }))
    const input = await screen.findByTestId('link-query')
    expect(input.className).toContain('focus-visible:ring-2')
    fireEvent.change(input, { target: { value: 'switch' } })
    fireEvent.click(await screen.findByTestId('link-Switch docs'))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    expect(calls.find((c) => c.method === 'PATCH')?.options).toMatchObject({
      body: { set: { related: `[[Switch docs|${PG_ID}]]` } },
    })
  })

  it('shows the current title, or No access when the target is gone', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const titles = new Map([[PG_ID, 'Renamed docs']])
    const { unmount } = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell
            property={related}
            row={rowOf(`[[Switch docs|${PG_ID}]]`)}
            titles={titles}
            pageId="p1"
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.getByRole('button', { name: 'Related' }).textContent).toBe('Renamed docs')
    unmount()

    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell
            property={related}
            row={rowOf(`[[Switch docs|99999999-9999-4999-8999-999999999999]]`)}
            titles={new Map()}
            pageId="p1"
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.getByRole('button', { name: 'Related' }).textContent).toBe('No access')
  })

  it('shows a title that contains [ ] or |', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const titles = new Map([[PG_ID, 'Notes [draft] | v2']])
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell
            property={related}
            row={rowOf(`[[Notes [draft] | v2|${PG_ID}]]`)}
            titles={titles}
            pageId="p1"
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.getByRole('button', { name: 'Related' }).textContent).toBe('Notes [draft] | v2')
  })

  it('clears the link through the popover', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell
            property={related}
            row={rowOf(`[[Switch docs|${PG_ID}]]`)}
            titles={new Map()}
            pageId="p1"
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Related' }))
    fireEvent.click(await screen.findByTestId('link-clear'))
    await waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const call = calls.find((c) => c.method === 'PATCH')
    expect(call?.options).toMatchObject({
      params: { path: { pageId: 'r1' }, header: { 'If-Match': '"7"' } },
      body: { unset: ['related'] },
    })
  })

  it('shows the server message when suggest fails', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <PageLinkCell property={related} row={rowOf(null)} titles={new Map()} pageId="p1" />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Related' }))
    const input = await screen.findByTestId('link-query')
    fireEvent.change(input, { target: { value: 'fail' } })
    expect((await screen.findByTestId('link-suggest-error')).textContent).toBe(
      'The search index is down',
    ) // the server message, not a generic "no results".
  })
})
