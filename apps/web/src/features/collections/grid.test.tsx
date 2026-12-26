import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { act } from 'react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { CollectionGrid } from './grid'

// jsdom lays out nothing: the virtualizer measures the scroll container with
// clientHeight (0 in jsdom) and renders an empty window. Give elements a
// height so the first page's rows are rendered like they are in a browser.
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    value: 600,
  })
})

afterEach(cleanup)

const calls = vi.hoisted(() => [] as { method: string; path: string }[])
// The rows the mock serves; tests that empty it simulate a row edited out.
const servedRows = vi.hoisted(() => [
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
])
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string) => {
    calls.push({ method, path })
    if (method === 'GET') {
      // The schema hook reads the ETag from the response headers.
      return {
        data: {
          properties: [
            { key: 'name', name: 'Name', type: 'TEXT' },
            { key: 'estimate', name: 'Estimate', type: 'NUMBER' },
            { key: 'done', name: 'Done', type: 'CHECKBOX' },
            { key: 'site', name: 'Site', type: 'URL' },
          ],
        },
        error: undefined,
        response: { ok: true, headers: { get: () => '"1"' } },
      }
    }
    if (path.endsWith('/groups')) {
      // grouped views load sections separately.
      return [] as unknown[]
    }
    return { items: servedRows, pageLinks: [], total: servedRows.length }
  }
  return {
    api: { GET: call('GET'), POST: call('POST'), PUT: call('PUT'), DELETE: call('DELETE') },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
  }
})

function setup(definition: Record<string, unknown> = {}, canEdit = true) {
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

function setupWithOverride(override: Record<string, unknown>) {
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
function ParkingHarness({ override }: { override?: Record<string, unknown> }) {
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
})
