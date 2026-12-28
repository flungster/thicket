import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ViewDefinition } from './api'
import { EmbeddedCollectionView } from './embedded-view'
import { addRow, resetServer, server } from './fake-collection'
import { CollectionGrid } from './grid'
import { ViewTabs } from './view-tabs'

vi.mock('../../api/client', async () => (await import('./fake-collection')).client)

/** COL§3.3: rows created or edited here stay visible when the filter excludes them. */

const NOTE = "This row doesn't match the current filter"
/** Excludes a new row, and gives it no value to start with. */
const CY_OR_CY = {
  filter: { or: [1, 2].map(() => ({ property: 'name', op: 'EQ' as const, value: 'Cy' })) },
}
const NOT_ANN = { filter: { property: 'name', op: 'NEQ', value: 'Ann' } } as const

// The virtualizer renders nothing in a container without a height.
beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', { configurable: true, value: 600 })
})
beforeEach(() =>
  resetServer([
    { key: 'name', name: 'Name', type: 'TEXT' },
    { key: 'status', name: 'Status', type: 'TEXT' },
  ]),
)
afterEach(cleanup)

function renderWith(node: React.ReactNode) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrap = (child: React.ReactNode) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>{child}</MemoryRouter>
    </QueryClientProvider>
  )
  const view = render(wrap(node))
  return { client, rerender: (next: React.ReactNode) => view.rerender(wrap(next)) }
}

/** The grid of view v1, whose definition comes from `definition`. */
function Grid({ definition }: { definition: ViewDefinition }) {
  return (
    <CollectionGrid
      pageId="p1"
      spaceId="s1"
      canEdit
      view={{ id: 'v1', name: 'All', type: 'TABLE', definition, version: 1 }}
      override={definition}
    />
  )
}

/** The table rows showing a title, parked or not. */
const shown = (title: string) =>
  screen.queryAllByTestId(`row-title-${title}`).map((link) => link.closest('tr') as HTMLElement)
const isParked = (row: HTMLElement) => row.dataset.parked === 'true'

async function edit(title: string, key: string, value: string) {
  const [row] = shown(title)
  fireEvent.click(within(row).getByTestId(`cell-${key}`))
  const input = within(row).getByTestId(`cell-editor-${key}`)
  fireEvent.change(input, { target: { value } })
  await act(async () => {
    fireEvent.keyDown(input, { key: 'Enter' })
  })
  await settle()
}

/** Waits until nothing asks the server any more; an answer may cause a render that asks again. */
async function settle() {
  let seen = -1
  for (let quiet = 0; quiet < 5; quiet++) {
    await act(() => new Promise<void>((done) => setTimeout(done)))
    if (server.requests !== seen) quiet = 0
    seen = server.requests
  }
}

describe('parking in the flat grid', () => {
  it('parks an edited row with live cells, and brings it back', async () => {
    addRow('One', { name: 'Bo' })
    addRow('Two', { name: 'Cy' })
    renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')

    await edit('One', 'name', 'Ann')
    expect(shown('One').map(isParked)).toEqual([true])
    expect(within(shown('One')[0]).getByTestId('row-filter-note').textContent).toBe(NOTE)

    await edit('One', 'name', 'Bo')
    expect(shown('One').map(isParked)).toEqual([false])
    expect(screen.queryByTestId('row-filter-note')).toBeNull()
  })

  it('parks a new row the filter excludes', async () => {
    renderWith(<Grid definition={CY_OR_CY} />)
    await screen.findByTestId('grid-empty')
    fireEvent.click(screen.getByTestId('new-row-button'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([true])
  })

  it('leaves rows alone that this client did not touch', async () => {
    const row = addRow('One', { name: 'Bo' })
    const { client } = renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')

    row.properties = { name: 'Ann' } // someone else's edit.
    await act(() => client.invalidateQueries())
    await settle()
    expect(shown('One')).toHaveLength(0)
  })

  it('brings no excluded row back when a filter is saved to the view', async () => {
    addRow('One', { name: 'Ann' })
    addRow('Two', { name: 'Bo' })
    renderWith(<ViewTabs pageId="p1" spaceId="s1" />)
    await screen.findByTestId('row-title-Two')

    fireEvent.click(screen.getByTestId('filter-button'))
    fireEvent.click(await screen.findByTestId('add-condition'))
    fireEvent.change(screen.getByTestId('filter-property-title'), { target: { value: 'name' } })
    fireEvent.change(screen.getByTestId('filter-value-name'), { target: { value: 'Ann' } })
    await settle()
    expect(shown('Two')).toHaveLength(0)

    fireEvent.click(screen.getByTestId('save-view-button'))
    await settle()
    expect(screen.queryByTestId('unsaved-indicator')).toBeNull()
    expect(shown('One')).toHaveLength(1)
    expect(shown('Two')).toHaveLength(0)
    expect(screen.queryByTestId('row-filter-note')).toBeNull()
  })

  it('keeps a parked row when the column layout is saved', async () => {
    resetServer(server.properties, NOT_ANN)
    addRow('One', { name: 'Bo' })
    renderWith(<ViewTabs pageId="p1" spaceId="s1" />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'name', 'Ann')

    fireEvent.click(screen.getByTestId('columns-button'))
    fireEvent.click(await screen.findByTestId('column-toggle-status')) // saves the layout.
    await settle()
    expect(shown('One').map(isParked)).toEqual([true])
  })

  it('forgets parked rows when the filter or the sort changes', async () => {
    const bySort = { ...NOT_ANN, sort: [{ property: 'name', direction: 'ASC' as const }] }
    const other = { filter: { property: 'name', op: 'EQ', value: 'Cy' } } as const
    for (const next of [bySort, other]) {
      server.rows = []
      addRow('One', { name: 'Bo' })
      const { rerender } = renderWith(<Grid definition={NOT_ANN} />)
      await screen.findByTestId('row-title-One')
      await edit('One', 'name', 'Ann')
      expect(shown('One').map(isParked)).toEqual([true])

      rerender(<Grid definition={next} />)
      await settle()
      expect(shown('One')).toHaveLength(0)

      rerender(<Grid definition={NOT_ANN} />) // going back is a view change too.
      await settle()
      expect(shown('One')).toHaveLength(0)
      cleanup()
    }
  })

  it('keeps a parked row when an equal filter arrives as a new object', async () => {
    addRow('One', { name: 'Bo' })
    const { rerender } = renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'name', 'Ann')

    rerender(<Grid definition={{ filter: { value: 'Ann', op: 'NEQ', property: 'name' } }} />)
    await settle()
    expect(shown('One').map(isParked)).toEqual([true])
  })

  it('drops a parked row that is trashed', async () => {
    addRow('One', { name: 'Bo' })
    const { client } = renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'name', 'Ann')

    server.rows = []
    await act(() => client.invalidateQueries())
    await settle()
    expect(shown('One')).toHaveLength(0)
  })

  it('shows the current title of a page link in a parked row', async () => {
    const target = 'aaaaaaaa-bbbb-cccc-dddd-eeeeffff0001'
    server.properties = [server.properties[0], { key: 'link', name: 'Link', type: 'PAGE_LINK' }]
    server.linkTitles = { [target]: 'Linked doc' }
    addRow('One', { name: 'Bo', link: `[[Old|${target}]]` })
    renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'name', 'Ann')
    expect(within(shown('One')[0]).getByTestId('cell-link').textContent).toContain('Linked doc')
  })

  it('sends both values of two quick picks on a parked row', async () => {
    server.properties = [
      server.properties[0],
      {
        key: 'tags',
        name: 'Tags',
        type: 'MULTI_SELECT',
        options: ['a', 'b'].map((value) => ({ value, color: 'GRAY' })),
      },
    ]
    addRow('One', { name: 'Bo' })
    renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'name', 'Ann')

    fireEvent.click(within(shown('One')[0]).getByTestId('cell-tags'))
    await act(async () => {
      fireEvent.click(await screen.findByTestId('option-a'))
    })
    fireEvent.click(await screen.findByTestId('option-b'))
    await settle()
    expect(server.patches.at(-1)).toEqual({ set: { tags: ['a', 'b'] } })
  })

  it('asks for a parked row only once no write to it is pending', async () => {
    addRow('One', { name: 'Bo' })
    renderWith(<Grid definition={NOT_ANN} />)
    await screen.findByTestId('row-title-One')
    server.heldWrites = []
    await edit('One', 'name', 'Ann')
    await edit('One', 'status', 'Done')

    const before = server.queries.length
    server.heldWrites.shift()?.()
    await settle()
    expect(server.queries).toHaveLength(before) // it would answer without the status.

    server.heldWrites.shift()?.()
    await settle()
    expect(shown('One').map(isParked)).toEqual([true])
    expect(within(shown('One')[0]).getByTestId('cell-status').textContent).toBe('Done')
  })

  it('shows a new row that sorts past the loaded rows, without the note', async () => {
    for (let i = 0; i < 250; i++) addRow(`Row ${i}`, { name: 'Bo' })
    const filter = { property: 'name', op: 'EQ', value: 'Bo' } as const
    renderWith(<Grid definition={{ filter }} />)
    await screen.findByTestId('row-title-Row 0')
    fireEvent.click(screen.getByTestId('new-row-button'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([false])
    expect(screen.queryByTestId('row-filter-note')).toBeNull()
  })
})

describe('parking in a grouped view', () => {
  const grouped = { ...NOT_ANN, groupBy: 'status' }

  it('parks a row edited out of the filter in the section it was in', async () => {
    addRow('One', { name: 'Bo', status: 'Todo' })
    addRow('Two', { name: 'Cy', status: 'Todo' })
    renderWith(<Grid definition={grouped} />)
    await screen.findByTestId('row-title-One')

    await edit('One', 'name', 'Ann')
    expect(shown('One').map(isParked)).toEqual([true])
    expect(shown('One')[0].closest('section')?.dataset.testid).toBe('group-section-Todo')

    await edit('One', 'name', 'Bo')
    expect(shown('One').map(isParked)).toEqual([false])
  })

  it('parks a row added in a section', async () => {
    addRow('Two', { name: 'Cy', status: 'Todo' })
    renderWith(<Grid definition={{ ...CY_OR_CY, groupBy: 'status' }} />)
    fireEvent.click(await screen.findByTestId('group-new-row-Todo'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([true])
    expect(shown('Untitled')[0].closest('section')?.dataset.testid).toBe('group-section-Todo')
  })

  it('shows a row added from the toolbar that the filter excludes', async () => {
    addRow('Two', { name: 'Cy', status: 'Todo' })
    renderWith(<Grid definition={{ ...CY_OR_CY, groupBy: 'status' }} />)
    await screen.findByTestId('row-title-Two')
    fireEvent.click(screen.getByTestId('new-row-button'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([true])
  })

  it('shows a row once when it changes group and still matches', async () => {
    addRow('One', { name: 'Bo', status: 'Todo' })
    addRow('Two', { name: 'Cy', status: 'Todo' })
    addRow('Three', { name: 'Di', status: 'Done' })
    renderWith(<Grid definition={grouped} />)
    await screen.findByTestId('row-title-One')
    await edit('One', 'status', 'Done')
    expect(shown('One').map(isParked)).toEqual([false])
    expect(shown('One')[0].closest('section')?.dataset.testid).toBe('group-section-Done')
  })

  it('keeps a parked row whose section is gone, even when no group is left', async () => {
    addRow('One', { name: 'Bo', status: 'Todo' })
    addRow('Two', { name: 'Cy', status: 'Done' })
    renderWith(<Grid definition={grouped} />)
    await screen.findByTestId('row-title-One')

    await edit('One', 'name', 'Ann')
    expect(screen.queryByTestId('group-section-Todo')).toBeNull()
    expect(shown('One').map(isParked)).toEqual([true])

    await edit('Two', 'name', 'Ann')
    expect(screen.queryByTestId('grid-empty')).toBeNull()
    expect(shown('One').map(isParked)).toEqual([true])
    expect(shown('Two').map(isParked)).toEqual([true])
  })
})

describe('without a filter', () => {
  it('shows an added row once, without the note', async () => {
    addRow('Two', { status: 'Todo' })
    renderWith(<Grid definition={{ groupBy: 'status' }} />)
    fireEvent.click(await screen.findByTestId('group-new-row-Todo'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([false])
  })
})

describe('parking in an embed', () => {
  it('shows a new row past the fifty shown ones, without the note', async () => {
    for (let i = 0; i < 60; i++) addRow(`Row ${i}`)
    renderWith(<EmbeddedCollectionView collectionId="p1" viewId="v1" />)
    fireEvent.click(await screen.findByTestId('embed-new-row-button'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([false])
    expect(screen.queryByTestId('row-filter-note')).toBeNull()
  })

  it('parks a new row the filter excludes', async () => {
    resetServer(server.properties, CY_OR_CY)
    renderWith(<EmbeddedCollectionView collectionId="p1" viewId="v1" />)
    fireEvent.click(await screen.findByTestId('embed-new-row-button'))
    await settle()
    expect(shown('Untitled').map(isParked)).toEqual([true])
  })

  it('parks an edited row, and brings it back', async () => {
    resetServer(server.properties, NOT_ANN)
    addRow('One', { name: 'Bo' })
    renderWith(<EmbeddedCollectionView collectionId="p1" viewId="v1" />)
    await screen.findByTestId('row-title-One')

    await edit('One', 'name', 'Ann')
    expect(shown('One').map(isParked)).toEqual([true])
    await edit('One', 'name', 'Bo')
    expect(shown('One').map(isParked)).toEqual([false])
  })
})
