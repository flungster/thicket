import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EmbeddedCollectionView } from './embedded-view'

afterEach(cleanup)

/**
 * M5-T08b (COL§9): the embedded view takes its permissions from the
 * collection. A collection that is gone, trashed or not readable always shows
 * the same text, without its name; a missing view falls back to the
 * collection's first view with a note; and the embed caps at 50 rows.
 */

const PAGE = {
  id: 'c1',
  spaceId: 's1',
  title: 'Secret plan',
  icon: null,
  position: 'a0',
  hasChildren: true,
  isCollection: true,
  updatedAt: '2026-01-01T00:00:00Z',
}

const VIEWS = [
  { id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 1 },
  { id: 'v2', name: 'By site', type: 'TABLE', definition: {}, version: 1 },
]

/** 60 rows: more than the embed's 50-row cap (COL§9). */
const ROWS = Array.from({ length: 60 }, (_, i) => ({
  id: `r${i}`,
  title: `Row ${i}`,
  icon: null,
  position: `a${i}`,
  properties: {},
  invalid: [],
  updatedAt: '2026-01-01T00:00:00Z',
  version: 1,
}))

vi.mock('../../api/client', () => {
  const ok = (data: unknown) => ({
    data,
    error: undefined,
    response: { ok: true, headers: { get: () => '"1"' } },
  })
  // openapi-fetch passes the path template; the real id rides in options.
  type Opts = { params?: { path?: Record<string, string> } }
  const idOf = (opts?: Opts) => opts?.params?.path?.pageId ?? ''
  const GET = (path: string, opts?: Opts) => {
    // gone: does not exist; trashed: soft-deleted; noread: not readable.
    // All reject, like the API's 404/403 answers.
    if (path.includes('/pages/') && idOf(opts) !== 'c1') {
      return Promise.reject(new Error('not found'))
    }
    if (path.includes('/pages/')) return ok(PAGE)
    if (path.endsWith('/views')) return Promise.resolve(ok({ items: VIEWS }))
    if (path.endsWith('/schema')) return ok({ properties: [] })
    if (path === '/spaces') return ok({ items: [{ id: 's1', myRole: 'EDITOR' }] })
    if (path === '/me') return ok({ role: 'USER' })
    return ok({})
  }
  const POST = (path: string) => {
    if (path.endsWith('/query')) {
      return Promise.resolve(ok({ items: ROWS, pageLinks: [], total: ROWS.length }))
    }
    return Promise.resolve(ok({}))
  }
  return {
    api: { GET, POST, PUT: async () => ok({}), DELETE: async () => ok({}) },
    unwrap: async (request: Promise<unknown>) => {
      const result = (await request) as { data?: unknown; error?: unknown }
      if (result?.error) throw new Error('api error')
      return result?.data
    },
    toApiError: () => undefined,
  }
})

function renderEmbed(collectionId: string, viewId: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <EmbeddedCollectionView collectionId={collectionId} viewId={viewId} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('EmbeddedCollectionView', () => {
  it('shows the same message without the name for a collection with no access', async () => {
    renderEmbed('noread', 'v1')
    const notice = await screen.findByTestId('embed-unavailable')
    expect(notice.textContent).toBe("This collection isn't available")
    expect(document.body.textContent).not.toContain('Secret plan')
  })

  it('shows the same message for a trashed collection', async () => {
    renderEmbed('trashed', 'v1')
    const notice = await screen.findByTestId('embed-unavailable')
    expect(notice.textContent).toBe("This collection isn't available")
  })

  it('shows the same message for a collection that is gone', async () => {
    renderEmbed('gone', 'v1')
    expect((await screen.findByTestId('embed-unavailable')).textContent).toBe(
      "This collection isn't available",
    )
  })

  it('falls back to the first view with a note when the view is gone', async () => {
    renderEmbed('c1', 'v-deleted')
    expect(await screen.findByTestId('embed-view-note')).toBeTruthy()
    // The first view's rows render: the embed is not empty.
    await vi.waitFor(() => {
      expect(screen.getAllByTestId('embed-row-count').length).toBe(1)
    })
  })

  it('renders the requested view without a note', async () => {
    renderEmbed('c1', 'v2')
    expect(await screen.findByTestId('embedded-view')).toBeTruthy()
    expect(screen.queryByTestId('embed-view-note')).toBeNull()
  })

  it('caps at 50 rows and links to the full collection', async () => {
    renderEmbed('c1', 'v1')
    const grid = await screen.findByTestId('embedded-view')
    // Wait for the rows to land, then check the cap.
    await vi.waitFor(() => {
      expect(grid.querySelectorAll('[data-row-id]').length).toBe(50)
    })
    expect(screen.getByTestId('embed-row-count').textContent).toBe('50 of 60 rows')
    const link = screen.getByTestId('embed-collection-link')
    expect(link.textContent).toContain('Secret plan')
    expect(link.getAttribute('href')).toBe('/p/c1')
  })
})
