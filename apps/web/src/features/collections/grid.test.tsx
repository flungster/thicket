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
/** The rows the mock serves. */
const servedRows = vi.hoisted((): unknown[] => [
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
// The query response's total; null serves the row count.
const queryTotal = vi.hoisted(() => ({ value: null as number | null }))
/** The schema properties the mock serves. */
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
      const def = body.definition as Record<string, unknown> | undefined
      // Hold a draft-sort response open so its loading state is observable.
      if (def?.sort) await new Promise((release) => setTimeout(release, 80))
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
    // The checkbox cell is role=checkbox; its state is the aria-checked
    // attribute (the lucide icon carries no text).
    expect(screen.getByTestId('cell-done').getAttribute('aria-checked')).toBe('true')
    expect(screen.getByRole('link', { name: 'https://x.io' })).toBeTruthy()
    expect(screen.getByTestId('row-count').textContent).toBe('1 row')
  })

  it('outlines values the schema rejects and keeps them as stored', async () => {
    setup()
    const cell = await screen.findByTestId('cell-estimate')
    expect(cell.getAttribute('data-invalid')).toBe('true')
    expect(cell.textContent).toBe('not a number')
    // The invalid state keeps its named warning icon (COL§2.1).
    expect(cell.querySelector('[aria-label="invalid value"]')).toBeTruthy()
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

  it('a draft "no grouping" replaces the saved groupBy', async () => {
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
    expect(headers.map((h) => h.textContent?.trim())).toEqual(['Title', 'Site', 'Name'])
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
    const header = await screen.findByTestId('column-header-name')
    expect(header.style.width).toBe('160px')
    const handle = screen.getByTestId('column-resize-name')
    fireEvent.keyDown(handle, { key: 'ArrowRight' })
    expect(header.style.width).toBe('180px')
    fireEvent.keyDown(handle, { key: 'ArrowLeft' })
    expect(header.style.width).toBe('160px')
  })

  // Focused headers are draggable for keyboard reordering (FE§7).
  it('keeps column headers focusable so the keyboard sensor can drag them', async () => {
    setup()
    const header = await screen.findByTestId('column-header-name')
    expect(header.getAttribute('tabindex')).toBe('0')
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

  it('hides every editing control from viewers', async () => {
    setup({}, false)
    await screen.findByTestId('row-title-Row one')

    expect(screen.queryByTestId('new-row-button')).toBeNull()
    expect(screen.queryByTestId('new-column-button')).toBeNull()
    expect(screen.queryByTestId('column-menu-button-name')).toBeNull()

    // Cells are display only.
    expect(screen.getByTestId('cell-name').tagName).not.toBe('BUTTON')
    const done = screen.getByTestId('cell-done')
    expect(done.getAttribute('role')).toBeNull()
    expect(done.tagName).not.toBe('BUTTON')
  })

  it('does not park seen rows while a sort change loads', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const keptRows = [...servedRows]
    servedRows.length = 0
    for (let i = 0; i < 300; i++) {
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
      await screen.findByTestId('row-title-Big 0')

      // A draft sort starts a new query, which the mock holds open.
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
        await new Promise((release) => setTimeout(release, 20))
      })
      expect(screen.queryAllByTestId('row-filter-note')).toHaveLength(0)

      await screen.findByTestId('row-title-Big 0')
      expect(screen.queryAllByTestId('row-filter-note')).toHaveLength(0)
    } finally {
      servedRows.length = 0
      servedRows.push(...keptRows)
    }
  })

  it('offers the row menu on a ⋯ button in each row (R9-F24)', async () => {
    setup()
    await screen.findByTestId('row-title-Row one')
    const button = screen.getByRole('button', { name: 'Row menu' })
    expect(button.closest('[data-row-id="r1"]')).toBeTruthy() // inside its row.
  })

  it('keeps the ⋯ button for viewers, whose menu still has read actions (R9-F24)', async () => {
    setup({}, false)
    await screen.findByTestId('row-title-Row one')
    expect(screen.getByRole('button', { name: 'Row menu' })).toBeTruthy()
  })

  it('keeps the row menu trigger out of the table body (R9-F13)', async () => {
    setup()
    // Wait for the row and its hidden menu trigger to render.
    await screen.findByTestId('cell-name')
    const tbody = document.querySelector('tbody')
    expect(tbody).toBeTruthy()
    // Only <tr> belongs inside the table body; a hidden menu span does not.
    for (const child of Array.from(tbody?.children ?? [])) {
      expect(child.tagName).toBe('TR')
    }
  })

  it('keeps the browser menu on a cell being edited (R9-F14)', async () => {
    setup()
    const cell = await screen.findByTestId('cell-name')
    fireEvent.click(cell) // enter edit mode: the cell now holds an input.
    const editor = await screen.findByTestId('cell-editor-name')

    // A right click inside the input keeps the browser's paste menu.
    const contextEvent = new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    editor.dispatchEvent(contextEvent)
    expect(contextEvent.defaultPrevented).toBe(false)

    // Shift+F10 inside the input does not open the row menu either.
    const keyEvent = new KeyboardEvent('keydown', {
      key: 'F10',
      shiftKey: true,
      bubbles: true,
      cancelable: true,
    })
    editor.dispatchEvent(keyEvent)
    expect(keyEvent.defaultPrevented).toBe(false)

    // The row menu never opened.
    expect(document.querySelector('[role="menu"]')).toBeNull()
  })
})
