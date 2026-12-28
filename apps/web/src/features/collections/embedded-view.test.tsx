import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { act } from 'react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { EmbeddedCollectionView } from './embedded-view'

// queryTotal and spaceRole are hoisted below; the resets run after every test.
afterEach(() => {
  cleanup()
  queryTotal.value = null
  spaceRole.value = 'EDITOR'
})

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

// servedRows is what the view query returns; liveDb holds what still exists,
// so a created or edited-out row can be refreshed while parked. They share the
// same objects, like the grid mock does. Sixty rows: more than the embed's cap.
const db = vi.hoisted(() => {
  const rows: unknown[] = Array.from({ length: 60 }, (_, i) => ({
    id: `r${i}`,
    title: `Row ${i}`,
    icon: null,
    position: `a${i}`,
    properties: {},
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 1,
  }))
  return { servedRows: rows, liveDb: [...rows] }
})
const { servedRows, liveDb } = db
// The query response's total; null serves the row count.
const queryTotal = vi.hoisted(() => ({ value: null as number | null }))
// The bodies of rows created through the API; tests check their prefill.
const createdBodies = vi.hoisted(() => [] as Array<Record<string, unknown>>)
// The schema properties the mock serves; tests push an option property.
const schemaProps = vi.hoisted(() => [] as unknown[])
// The space role the mock serves; tests switch it to VIEWER.
const spaceRole = vi.hoisted(() => ({ value: 'EDITOR' }))

// jsdom lays out nothing; Radix needs a measurable box.
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    value: 600,
  })
})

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
    if (path.endsWith('/schema')) return ok({ properties: [...schemaProps] })
    if (path === '/spaces') return ok({ items: [{ id: 's1', myRole: spaceRole.value }] })
    if (path === '/me') return ok({ role: 'USER' })
    return ok({})
  }
  const POST = (path: string, opts?: Opts & { body?: unknown }) => {
    if (path.endsWith('/query')) {
      const body = (opts?.body ?? {}) as Record<string, unknown>
      if (Array.isArray(body.rowIds)) {
        // The parked refresh: only rows that still exist come back.
        const live = (liveDb as Array<{ id: string }>).filter((r) =>
          (body.rowIds as string[]).includes(r.id),
        )
        return Promise.resolve(ok({ items: live, pageLinks: [], total: live.length }))
      }
      // A copy per response: the cache must not share arrays with this fixture.
      return Promise.resolve(
        ok({ items: [...servedRows], pageLinks: [], total: queryTotal.value ?? servedRows.length }),
      )
    }
    if (path.endsWith('/rows')) {
      // The created row, as the API returns it (201). It exists for refreshes,
      // but the view's filter keeps it out of servedRows.
      const body = (opts?.body ?? {}) as Record<string, unknown>
      createdBodies.push(body)
      const row = {
        id: `n${createdBodies.length}`,
        title: (body.title as string) ?? 'Untitled',
        icon: null,
        position: `z${createdBodies.length}`,
        properties: (body.properties as Record<string, unknown>) ?? {},
        invalid: [],
        updatedAt: '2026-01-01T00:00:00Z',
        version: 1,
      }
      liveDb.push(row)
      return Promise.resolve(ok(row))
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
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <EmbeddedCollectionView collectionId={collectionId} viewId={viewId} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { ...view, client }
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

  it('warns when the collection is over 10,000 rows (COL§8)', async () => {
    queryTotal.value = 30_000
    renderEmbed('c1', 'v1')
    expect((await screen.findByTestId('embed-row-count-warning')).textContent).toBe(
      'Over 10,000 rows',
    )
  })

  it('prefills a new row from the filter and parks it when it misses', async () => {
    const originalDefinition = VIEWS[1].definition
    // COL§3.3: the view filters on name, and its results are empty...
    VIEWS[1].definition = { filter: { property: 'name', op: 'EQ', value: 'Ann' } }
    const keptRows = [...servedRows]
    servedRows.length = 0
    try {
      renderEmbed('c1', 'v2')

      fireEvent.click(await screen.findByTestId('embed-new-row-button'))
      // The row misses the filter, so it stays parked with its note...
      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()
    } finally {
      servedRows.length = 0
      servedRows.push(...keptRows)
      VIEWS[1].definition = originalDefinition
    }

    // ... and the request carried the filter's value, not an empty row.
    expect(createdBodies[createdBodies.length - 1]).toMatchObject({
      title: 'Untitled',
      properties: { name: 'Ann' },
    })
  })

  it('parks a row edited out of the filter, then brings it back', async () => {
    const originalDefinition = VIEWS[1].definition
    VIEWS[1].definition = { filter: { property: 'name', op: 'EQ', value: 'Ann' } }
    const keptRows = [...servedRows] // the default sixty, restored at the end...
    const liveLen = liveDb.length // ... and dropped again.
    servedRows.length = 0
    const row = { id: 'r1', title: 'Row one' } as never
    servedRows.push(row) // the view serves exactly this row...
    liveDb.push(row) // ... and it exists for refreshes.

    const { client } = renderEmbed('c1', 'v2')
    try {
      await screen.findByTestId('row-title-Row one')

      // The edit lands and the query no longer returns the row...
      servedRows.length = 0
      await act(async () => {
        await client.invalidateQueries()
      })
      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()

      // ... and editing it back into the filter brings it home, unparked. The
      // refetch delivers asynchronously: wait for the live row to replace it.
      servedRows.push(row)
      await act(async () => {
        await client.invalidateQueries()
      })
      await vi.waitFor(() => expect(screen.queryByTestId('row-filter-note')).toBeNull())
    } finally {
      servedRows.length = 0
      servedRows.push(...keptRows)
      liveDb.length = liveLen
      VIEWS[1].definition = originalDefinition
    }
  })

  it('lets embed cells pick options but not manage them', async () => {
    // COL§9: the embed follows the collection for editing, but option schemas are managed in place.
    schemaProps.push({
      key: 'status',
      name: 'Status',
      type: 'STATUS',
      options: [
        { value: 'Todo', color: 'GRAY' },
        { value: 'Done', color: 'GREEN' },
      ],
    })
    try {
      renderEmbed('c1', 'v1')
      const cells = await screen.findAllByTestId('cell-status') // one per shown row.
      fireEvent.click(cells[0])

      // Picking still works...
      expect(screen.getByTestId('option-Todo')).toBeTruthy()
      // ... but create, rename and delete are hidden in the embed.
      expect(screen.queryByTestId('option-create')).toBeNull()
      expect(screen.queryByTestId('option-new-name')).toBeNull()
      expect(screen.queryAllByTestId(/^option-rename-/)).toHaveLength(0)
      expect(screen.queryAllByTestId(/^option-delete-/)).toHaveLength(0)
    } finally {
      schemaProps.length = 0 // the other tests expect an empty schema.
    }
  })

  it('hides editing from viewers, following the collection (COL§9)', async () => {
    spaceRole.value = 'VIEWER' // the embed takes its role from the collection's space.
    schemaProps.push({
      key: 'status',
      name: 'Status',
      type: 'STATUS',
      options: [{ value: 'Todo', color: 'GRAY' }],
    })
    try {
      renderEmbed('c1', 'v1')

      // The rows still load with their chips...
      await vi.waitFor(() => {
        expect(screen.getAllByTestId('cell-status').length).toBe(50)
      })
      // ... but there is no new row...
      expect(screen.queryByTestId('embed-new-row-button')).toBeNull() // ... and the cell is display only.
      expect(screen.getAllByTestId('cell-status')[0].tagName).not.toBe('BUTTON')
    } finally {
      schemaProps.length = 0 // the other tests expect an empty schema.
    }
  })
})
