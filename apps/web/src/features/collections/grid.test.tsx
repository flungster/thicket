import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { act } from 'react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { CollectionGrid } from './grid'
import type { ViewDefinition } from './api'

// jsdom lays out nothing: the virtualizer measures the scroll container with
// clientHeight (0 in jsdom) and renders an empty window. Give elements a
// height so the first page's rows are rendered like they are in a browser.
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    value: 600,
  })
})

afterEach(() => {
  cleanup()
  queryTotal.value = null
})

const calls = vi.hoisted(() => [] as { method: string; path: string }[])
// The bodies sent to the query endpoint, for rowIds assertions.
const queryBodies = vi.hoisted(() => [] as Record<string, unknown>[])
// The rows the mock serves; tests that empty it simulate a row edited out of
// the filter. liveDb holds what still exists: parked refreshes read it, and a
// row is "trashed" by removing it from both. They share the same objects, so
// editing a served row is visible to the refresh too.
type MockRow = { id: string; title: string; properties: Record<string, unknown> }
const db = vi.hoisted(() => {
  const rows: unknown[] = [
    {
      id: 'r1',
      title: 'Row one',
      icon: null,
      position: 'a0',
      properties: { name: 'Ann', estimate: 'not a number', done: true, site: 'https://x.io' },
      invalid: ['estimate'],
      updatedAt: '2026-01-01T00:00:00Z',
      version: 1,
    },
  ]
  return { servedRows: rows, liveDb: [...rows] }
})
const { servedRows, liveDb } = db
// The query response's total; null serves the row count.
const queryTotal = vi.hoisted(() => ({ value: null as number | null }))
// The page-link target every refresh response knows about.
const LINK_ID = vi.hoisted(() => 'aaaaaaaa-bbbb-cccc-dddd-eeeeffff0001')
// The schema properties the mock serves; tests swap one to PAGE_LINK.
const schemaProps = vi.hoisted(() => [
  { key: 'name', name: 'Name', type: 'TEXT' },
  { key: 'estimate', name: 'Estimate', type: 'NUMBER' },
  { key: 'done', name: 'Done', type: 'CHECKBOX' },
  { key: 'site', name: 'Site', type: 'URL' },
])
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path })
    if (method === 'POST' && path.endsWith('/query')) {
      const body = ((options as { body?: unknown })?.body ?? {}) as Record<string, unknown>
      queryBodies.push(body)
      if (Array.isArray(body.rowIds)) {
        // The parked refresh: only rows that still exist come back, with links.
        const live = (liveDb as MockRow[]).filter((r) => (body.rowIds as string[]).includes(r.id))
        return {
          items: live,
          pageLinks: [{ pageId: LINK_ID, title: 'Linked doc' }],
          total: live.length,
        }
      }
      const def = body.definition as Record<string, unknown> | undefined
      // Hold a draft-sort response open so its loading state is observable (R6-F41).
      if (def?.sort) await new Promise((release) => setTimeout(release, 80))
    }
    if (method === 'POST' && path.endsWith('/rows')) {
      // The created row, as the API returns it (201); it exists for refreshes.
      const row = {
        id: 'r2',
        title: 'Untitled',
        icon: null,
        position: 'a1',
        properties: {},
        invalid: [],
        updatedAt: '2026-01-01T00:00:00Z',
        version: 1,
      } as MockRow & Record<string, unknown>
      ;(liveDb as MockRow[]).push(row)
      return row as never
    }
    if (method === 'GET') {
      // The schema hook reads the ETag from the response headers.
      return {
        data: { properties: [...schemaProps] },
        error: undefined,
        response: { ok: true, headers: { get: () => '"1"' } },
      }
    }
    if (path.endsWith('/groups')) {
      // grouped views load sections separately.
      return [] as unknown[]
    }
    // A copy per response: the cache must not share arrays with this fixture, or
    // structural sharing sees mutated "old" data and skips the update.
    return { items: [...servedRows], pageLinks: [], total: queryTotal.value ?? servedRows.length }
  }
  return {
    api: { GET: call('GET'), POST: call('POST'), PUT: call('PUT'), DELETE: call('DELETE') },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
  }
})

function setup(definition: Partial<ViewDefinition> = {}, canEdit = true) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <CollectionGrid
          pageId="p1"
          spaceId="s1"
          canEdit={canEdit}
          view={{
            id: 'v1',
            name: 'All',
            type: 'TABLE',
            definition,
            version: 1,
          }}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function setupWithOverride(override: Partial<ViewDefinition>) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <CollectionGrid
          pageId="p1"
          spaceId="s1"
          canEdit
          override={override}
          view={{
            id: 'v1',
            name: 'All',
            type: 'TABLE',
            definition: {},
            version: 1,
          }}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** The grid with a replaceable override, for rerender tests. */
function ParkingHarness({ override }: { override?: Partial<ViewDefinition> }) {
  return (
    <CollectionGrid
      pageId="p1"
      spaceId="s1"
      canEdit
      override={override}
      view={{ id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 1 }}
    />
  )
}

describe('CollectionGrid', () => {
  it('renders one column per schema property and the rows', async () => {
    setup()
    // Columns: the fixed Title plus the four fixture properties.
    for (const name of ['Title', 'Name', 'Estimate', 'Done', 'Site']) {
      expect(await screen.findByRole('columnheader', { name })).toBeTruthy()
    }
    expect(screen.getByTestId('row-title-Row one').getAttribute('href')).toBe('/p/r1')
    expect(screen.getByTestId('cell-name').textContent).toBe('Ann')
    expect(screen.getByTestId('cell-done').textContent).toBe('☑')
    expect(screen.getByRole('link', { name: 'https://x.io' })).toBeTruthy()
    expect(screen.getByTestId('row-count').textContent).toBe('1 row')
  })

  it('outlines values the schema rejects and keeps them as stored', async () => {
    setup()
    const cell = await screen.findByTestId('cell-estimate')
    expect(cell.getAttribute('data-invalid')).toBe('true')
    expect(cell.textContent).toBe('⚠not a number')
  })

  it('queries the rows of the view', async () => {
    setup()
    await screen.findByTestId('row-count')
    expect(calls).toContainEqual({ method: 'GET', path: '/collections/{pageId}/schema' })
    expect(calls).toContainEqual({ method: 'POST', path: '/collections/{pageId}/query' })
  })

  it('warns that the collection is over 10,000 rows (COL§8)', async () => {
    queryTotal.value = 42_000
    setup()
    expect((await screen.findByTestId('row-count-warning')).textContent).toBe('Over 10,000 rows')
    expect(screen.getByTestId('row-count').textContent).toBe('1 of 42000 rows')
  })

  it('shows no row warning below the limit', async () => {
    setup()
    await screen.findByTestId('row-count')
    expect(screen.queryByTestId('row-count-warning')).toBeNull()
  })

  it('a draft "no grouping" replaces the saved groupBy (R6-F32)', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          {/* The saved view groups by the checkbox column; the local draft —
              made by a viewer, who keeps drafts local (COL§3.2) — clears it. */}
          <CollectionGrid
            pageId="p1"
            spaceId="s1"
            canEdit={false}
            override={{ groupBy: null }}
            view={{
              id: 'v1',
              name: 'All',
              type: 'TABLE',
              definition: { groupBy: 'done' },
              version: 1,
            }}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    // Flat grid: the rows render directly and no group section appears.
    expect(await screen.findByTestId('row-title-Row one')).toBeTruthy()
    expect(screen.queryByTestId(/group-section-/)).toBeNull()
  })

  it('orders columns by the view definition and hides absent ones', async () => {
    setup({ columns: [{ key: 'site' }, { key: 'name', width: 220 }] })
    await screen.findByTestId('row-count')
    await screen.findByRole('columnheader', { name: /Site/ })
    const headers = screen.getAllByRole('columnheader')
    // Title first, then the definition's order; unlisted columns are hidden.
    // The ⋯ column-menu button adds a glyph to the header text.
    expect(headers.map((h) => h.textContent?.trim().replace('⋯', ''))).toEqual([
      'Title',
      'Site',
      'Name',
    ])
    expect(screen.queryByRole('columnheader', { name: /Estimate|Done/ })).toBeNull()
  })

  it('hides a column from the Columns menu and offers it again', async () => {
    setup()
    await screen.findByTestId('row-count')
    fireEvent.click(screen.getByTestId('columns-button'))
    fireEvent.click(await screen.findByTestId('column-toggle-estimate'))
    expect(screen.queryByRole('columnheader', { name: /Estimate/ })).toBeNull()
    fireEvent.click(screen.getByTestId('column-toggle-estimate'))
    expect(await screen.findByRole('columnheader', { name: /Estimate/ })).toBeTruthy()
  })

  // Arrow keys on the resize handle step the width by 20px (FE§7).
  it('resizes a column with arrow keys on its handle', async () => {
    setup()
    const header = await screen.findByTestId('column-header-name') // the default 160px...
    expect(header.style.width).toBe('160px')
    const handle = screen.getByTestId('column-resize-name') // ... +20px per step...
    fireEvent.keyDown(handle, { key: 'ArrowRight' })
    expect(header.style.width).toBe('180px') // ... and back.
    fireEvent.keyDown(handle, { key: 'ArrowLeft' })
    expect(header.style.width).toBe('160px')
  })

  // Focused headers are draggable for keyboard reordering (FE§7).
  it('keeps column headers focusable so the keyboard sensor can drag them', async () => {
    setup()
    const header = await screen.findByTestId('column-header-name')
    expect(header.getAttribute('tabindex')).toBe('0') // focused headers lift with Space...
  })

  it('enables row drag only for editors on an unsorted view', async () => {
    setup()
    const row = await screen.findByTestId('row-title-Row one')
    // data-row-drag marks a draggable row (COL§6).
    expect(row.closest('tr')?.getAttribute('data-row-drag')).toBe('true')

    cleanup()
    setup({ sort: [{ property: 'title', direction: 'ASC' }] })
    const sorted = await screen.findByTestId('row-title-Row one')
    expect(sorted.closest('tr')?.getAttribute('data-row-drag')).toBeNull()

    cleanup()
    setup({}, false)
    const viewed = await screen.findByTestId('row-title-Row one')
    expect(viewed.closest('tr')?.getAttribute('data-row-drag')).toBeNull()

    // A draft sort also turns row dragging off until it is saved (COL§3.2).
    cleanup()
    setupWithOverride({ sort: [{ property: 'title', direction: 'ASC' }] })
    const drafted = await screen.findByTestId('row-title-Row one')
    expect(drafted.closest('tr')?.getAttribute('data-row-drag')).toBeNull()
  })

  it('hides every editing control from viewers (R6-F26)', async () => {
    setup({}, false) // a viewer: canEdit is false...
    await screen.findByTestId('row-title-Row one') // ... and the row renders.

    // "New row" and "New column"...
    expect(screen.queryByTestId('new-row-button')).toBeNull()
    expect(screen.queryByTestId('new-column-button')).toBeNull() // ... are hidden...
    // as is the column menu with its option management.
    expect(screen.queryByTestId('column-menu-button-name')).toBeNull()

    // Cells are display only: the text cell is not a button...
    expect(screen.getByTestId('cell-name').tagName).not.toBe('BUTTON')
    // ... and the checkbox lost its role and toggle.
    const done = screen.getByTestId('cell-done')
    expect(done.getAttribute('role')).toBeNull() // the viewer cannot check it...
    expect(done.tagName).not.toBe('BUTTON')
  })

  it('keeps a parked row when an equal filter object replaces it', async () => {
    // The pruned form of a draft holding two live conditions (the dead one is
    // dropped): the menu can deliver identical content as a new object.
    const live = [
      { property: 'name', op: 'EQ', value: 'Ann' },
      { property: 'site', op: 'IS_EMPTY' },
    ]
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const view = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { and: live } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByTestId('row-title-Row one')).toBeTruthy()

    // The row is edited out of the filter: the query comes back empty...
    const kept = servedRows[0]
    servedRows.length = 0
    try {
      await act(async () => {
        await client.invalidateQueries()
      })
      // ... so it is parked with the note (the refetch lands async).
      await screen.findByTestId('row-filter-note')

      // ... and a render with the same filter, new object reference...
      view.rerender(
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ParkingHarness override={{ filter: { and: [...live] } }} />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      // ... leaves the row parked, not cleared.
      expect(screen.getByTestId('row-filter-note')).toBeTruthy()
      expect(
        screen.getByTestId('row-title-Row one').closest('tr')?.getAttribute('data-parked'),
      ).toBe('true')
    } finally {
      servedRows.push(kept)
    }
  })

  it('keeps a new row visible under a filter that excludes it, with live cells', async () => {
    // NEQ: the created row (no properties) is not in the results...
    setupWithOverride({ filter: { property: 'name', op: 'NEQ', value: 'Ann' } })
    await screen.findByTestId('row-title-Row one')

    fireEvent.click(screen.getByTestId('new-row-button'))
    // ... so it is parked with the note...
    const parkedTr = (await screen.findByTestId('row-title-Untitled')).closest(
      '[data-parked="true"]',
    ) as HTMLElement | null
    expect(parkedTr).toBeTruthy() // ... with every cell still rendered...
    expect(parkedTr?.querySelector('[data-testid="cell-name"]')).toBeTruthy() // and editable...
    expect(screen.getByTestId('row-filter-note').textContent).toBe(
      "This row doesn't match the current filter",
    ) // ... and its data is refreshed with an unfiltered rowIds query.

    const refresh = queryBodies.at(-1)
    expect(refresh?.rowIds).toEqual(['r2']) // the parked row only...
    expect(refresh?.viewId ?? refresh?.definition).toBeUndefined() // ... with no filter applied.
  })

  it('parks a row edited out of the filter, then brings it back', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(await screen.findByTestId('row-title-Row one')).toBeTruthy()

    // The edit lands and the query no longer returns the row...
    const kept = servedRows[0]
    servedRows.length = 0
    try {
      await act(async () => {
        await client.invalidateQueries()
      })
      // ... so it is parked, with its cells still rendered...
      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()
      expect(screen.getByTestId('cell-name').closest('[data-parked="true"]')).toBeTruthy()

      // ... and editing it back into the filter brings it home, unparked. The
      // refetch delivers asynchronously: wait for the live row to replace it.
      servedRows.push(kept)
      await act(async () => {
        await client.invalidateQueries()
      })
      await vi.waitFor(() => expect(screen.queryByTestId('row-filter-note')).toBeNull())
    } finally {
      servedRows.length = 0
      servedRows.push(kept)
    }
  })

  it('forgets parked rows when the filter itself changes', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const view = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('row-title-Row one')

    // A row created under this filter misses it and is parked...
    fireEvent.click(screen.getByTestId('new-row-button'))
    await screen.findByTestId('row-title-Untitled')

    // ... but changing the filter (not editing rows) clears it, and it is not
    // parked again when the new results arrive.
    view.rerender(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'EQ', value: 'Bob' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('row-title-Row one') // the new results have landed...
    expect(screen.queryByTestId('row-filter-note')).toBeNull() // ... nothing is parked.
  })

  it('does not park seen rows while a sort change loads', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const keptRows = [...servedRows] // the default fixture, restored at the end...
    servedRows.length = 0
    for (let i = 0; i < 300; i++) {
      // ... replaced by the three hundred rows of R6-F41.
      servedRows.push({
        id: `b${i}`,
        title: `Big ${i}`,
        icon: null,
        position: `aB${i}`,
        properties: {},
        invalid: [],
        updatedAt: '2026-01-01T00:00:00Z',
        version: 1,
      } as never)
    }
    const view = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    try {
      await screen.findByTestId('row-title-Big 0') // the results have landed...

      // ... and a draft sort starts a new query, held open by the mock.
      view.rerender(
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ParkingHarness
              override={{
                filter: { property: 'name', op: 'NEQ', value: 'Ann' },
                sort: [{ property: 'name', direction: 'ASC' }],
              }}
            />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      await act(async () => {
        await new Promise((release) => setTimeout(release, 20)) // inside the hold...
      })
      // ... while it loads the seen rows are not "vanished" (R6-F41).
      expect(screen.queryAllByTestId('row-filter-note')).toHaveLength(0)

      await screen.findByTestId('row-title-Big 0') // the sorted results arrived...
      expect(screen.queryAllByTestId('row-filter-note')).toHaveLength(0) // ... and nothing is parked.
    } finally {
      servedRows.length = 0
      servedRows.push(...keptRows)
    }
  })

  it('clears parked rows when the draft sort changes', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const view = render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('row-title-Row one')

    // A created row misses the filter and is parked...
    fireEvent.click(screen.getByTestId('new-row-button'))
    expect(await screen.findByTestId('row-filter-note')).toBeTruthy()

    // ... but changing the sort (the same filter) resets what is parked.
    view.rerender(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness
            override={{
              filter: { property: 'name', op: 'NEQ', value: 'Ann' },
              sort: [{ property: 'name', direction: 'ASC' }],
            }}
          />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await vi.waitFor(() => expect(screen.queryByTestId('row-filter-note')).toBeNull())
  })

  it("resolves a parked row's page-link title from the refresh", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    schemaProps[3] = { key: 'site', name: 'Site', type: 'PAGE_LINK' }
    const kept = servedRows[0] as MockRow & { properties: Record<string, unknown> }
    kept.properties.site = `[[Old|${LINK_ID}]]` // a link the main query does not resolve...
    try {
      render(
        <QueryClientProvider client={client}>
          <MemoryRouter>
            <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
          </MemoryRouter>
        </QueryClientProvider>,
      )

      await screen.findByTestId('row-title-Row one')

      servedRows.length = 0
      await act(async () => {
        await client.invalidateQueries() // ... and the row is parked.
      })

      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()
      const parkedTr = screen.getByTestId('row-title-Row one').closest('[data-parked="true"]')
      // The refresh carries the page link, so the parked cell shows its title...
      await vi.waitFor(() => {
        expect(parkedTr?.querySelector('[data-testid="cell-site"]')?.textContent).toContain(
          'Linked doc',
        ) // ... not "No access".
      })
    } finally {
      servedRows.push(kept)
      kept.properties.site = 'https://x.io'
      schemaProps[3] = { key: 'site', name: 'Site', type: 'URL' }
    }
  })

  it('drops a parked row that is trashed', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <ParkingHarness override={{ filter: { property: 'name', op: 'NEQ', value: 'Ann' } }} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await screen.findByTestId('row-title-Row one')

    const kept = servedRows[0]
    try {
      // The row is edited out and parked...
      servedRows.length = 0
      await act(async () => {
        await client.invalidateQueries()
      })
      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()

      // ... then trashed: the refresh finds nothing, so it leaves the screen.
      liveDb.length = 0
      await act(async () => {
        await client.invalidateQueries()
      })
      // The drop lands with the refresh: wait for it.
      await vi.waitFor(() => {
        expect(screen.queryByTestId('row-title-Row one')).toBeNull() // gone, not parked...
        expect(screen.queryByTestId('row-filter-note')).toBeNull() // ... with no note.
      })
    } finally {
      servedRows.push(kept)
      liveDb.push(kept)
    }
  })
})
