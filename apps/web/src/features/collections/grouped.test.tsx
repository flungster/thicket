import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { LegacyColumnDef } from '@tanstack/react-table/legacy'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { act } from 'react'
import { MemoryRouter } from 'react-router'
import { PropertyValue, TitleCell } from './cells'
import type { components } from '../../api/schema'
import { GroupSection, groupLabel } from './grouped'
import type { FilterNode } from './filter-menu'
import type { ViewDefinition } from './api'
import { afterEach, describe, expect, it, vi } from 'vitest'

afterEach(cleanup)

type CollectionRow = components['schemas']['CollectionRow']
// servedRows is what the group query returns; liveDb holds what still exists,
// so a row edited out of the results can be refreshed while parked. They share
// objects, like the grid mock does.
const db = vi.hoisted(() => {
  const rows: unknown[] = []
  return { servedRows: rows, liveDb: [...rows] }
})
const { servedRows, liveDb } = db

vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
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
      } as never
      ;(liveDb as unknown[]).push(row)
      return row
    }
    if (method === 'POST' && path.endsWith('/query')) {
      const body = ((options as { body?: unknown })?.body ?? {}) as Record<string, unknown>
      if (Array.isArray(body.rowIds)) {
        // The parked refresh: only rows that still exist come back.
        const live = (liveDb as CollectionRow[]).filter((r) =>
          (body.rowIds as string[]).includes(r.id),
        )
        return { items: live, pageLinks: [], total: live.length }
      }
      // A copy per response: the cache must not share arrays with this fixture.
      for (const r of servedRows as CollectionRow[]) if (!liveDb.includes(r)) liveDb.push(r)
      return {
        items: [...(servedRows as CollectionRow[])],
        pageLinks: [],
        total: servedRows.length,
      }
    }
    return {} as never
  }
  return {
    api: { GET: call('GET'), POST: call('POST') },
    unwrap: async (request: Promise<unknown>) => request,
  }
})

const GROUP: components['schemas']['CollectionGroup'] = { value: 'Todo', total: 1 }

function renderSection(opts?: {
  definition?: Partial<ViewDefinition>
  filterDoc?: FilterNode | null
  canEdit?: boolean
}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <GroupSectionHarness
          definition={opts?.definition}
          filterDoc={opts?.filterDoc ?? null}
          canEdit={opts?.canEdit ?? true}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { client, ...view }
}

const FILTER: FilterNode = { property: 'name', op: 'NEQ', value: 'Ann' }

function GroupSectionHarness({
  definition,
  filterDoc,
  canEdit = true,
}: {
  definition?: Partial<ViewDefinition>
  filterDoc: FilterNode | null
  canEdit?: boolean
}) {
  // The same shape the grid builds: title plus one text property.
  const makeColumns = (titles: Map<string, string>): LegacyColumnDef<CollectionRow>[] => [
    { id: 'title', header: 'Title', cell: ({ row }) => <TitleCell row={row.original} /> },
    {
      id: 'name',
      header: 'Name',
      cell: ({ row }) => (
        <PropertyValue
          property={{ key: 'name', name: 'Name', type: 'TEXT' }}
          row={row.original}
          titles={titles}
          pageId="p1"
          spaceId="s1"
          canEdit={canEdit}
        />
      ),
    },
  ]
  return (
    <GroupSection
      group={GROUP}
      property={{ key: 'status', name: 'Status', type: 'STATUS' }}
      groupKey="status"
      pageId="p1"
      canEdit={canEdit}
      prefill={{ properties: {} }}
      viewId="v1"
      definition={definition}
      filterDoc={filterDoc}
      formKey={JSON.stringify({ filter: filterDoc ?? null, sort: definition?.sort ?? null })}
      properties={[{ key: 'name', name: 'Name', type: 'TEXT' }]}
      spaceId="s1"
      makeColumns={makeColumns}
      widthOf={() => 200}
    />
  )
}

describe('GroupSection', () => {
  it('parks a row created in the section when the filter excludes it', async () => {
    renderSection({ definition: { filter: FILTER }, filterDoc: FILTER })
    await screen.findByTestId('group-total-Todo')

    // The created row carries the group's value but no name, so it misses
    // the filter and must stay visible with its cells and the note.
    fireEvent.click(screen.getByTestId('group-new-row-Todo'))
    const parkedTr = (await screen.findByTestId('row-title-Untitled')).closest(
      '[data-parked="true"]',
    ) as HTMLElement | null
    expect(parkedTr).toBeTruthy()
    expect(screen.getByTestId('row-filter-note').textContent).toBe(
      "This row doesn't match the current filter",
    )
  })

  it('parks a row edited out of the section, then brings it back', async () => {
    servedRows.push({
      id: 'r1',
      title: 'Row one',
      icon: null,
      position: 'a0',
      properties: { name: 'Ann' },
      invalid: [],
      updatedAt: '2026-01-01T00:00:00Z',
      version: 1,
    } as CollectionRow)
    const { client } = renderSection({ definition: { filter: FILTER }, filterDoc: FILTER })
    await screen.findByTestId('row-title-Row one')

    // The edit lands and the query no longer returns the row...
    servedRows.length = 0
    try {
      await act(async () => {
        await client.invalidateQueries()
      })
      expect(await screen.findByTestId('row-filter-note')).toBeTruthy()

      // ... and editing it back into the filter brings it home, unparked. The
      // refetch delivers asynchronously: wait for the live row to replace it.
      servedRows.push({
        id: 'r1',
        title: 'Row one',
        icon: null,
        position: 'a0',
        properties: { name: 'Bob' },
        invalid: [],
        updatedAt: '2026-01-02T00:00:00Z',
        version: 2,
      } as CollectionRow)
      await act(async () => {
        await client.invalidateQueries()
      })
      await vi.waitFor(() => expect(screen.queryByTestId('row-filter-note')).toBeNull())
    } finally {
      servedRows.length = 0
    }
  })

  it('labels groups by value, missing and checkbox', () => {
    expect(groupLabel({ value: 'Todo', total: 0 })).toBe('Todo')
    expect(groupLabel({ value: null, total: 0 })).toBe('No value')
    const checkbox = { key: 'done', name: 'Done', type: 'CHECKBOX' as const }
    expect(groupLabel({ value: 'true', total: 0 }, checkbox)).toBe('Checked')
    expect(groupLabel({ value: 'false', total: 0 }, checkbox)).toBe('Unchecked')
  })

  it('renders the group header, total and rows', async () => {
    servedRows.push({
      id: 'r1',
      title: 'Row one',
      icon: null,
      position: 'a0',
      properties: { name: 'Ann' },
      invalid: [],
      updatedAt: '2026-01-01T00:00:00Z',
      version: 1,
    } as CollectionRow)
    try {
      renderSection() // no filter: the section is plain.
      expect((await screen.findByTestId('group-total-Todo')).textContent).toBe('1 row')
      expect(await screen.findByTestId('row-title-Row one')).toBeTruthy()
    } finally {
      servedRows.length = 0
    }
  })

  it('does not park created rows when the view has no filter', async () => {
    renderSection({}) // definition without a filter: nothing is parked.
    await screen.findByTestId('group-total-Todo')

    fireEvent.click(screen.getByTestId('group-new-row-Todo'))
    // The row is not in the results and there is no filter, so it simply does
    // not appear; there is no note either.
    await vi.waitFor(() => {
      expect(screen.queryByTestId('row-filter-note')).toBeNull()
    })
  })

  it('hides row creation and editing from viewers (COL§3.2)', async () => {
    servedRows.push({
      id: 'r1',
      title: 'Row one',
      icon: null,
      position: 'a0',
      properties: { name: 'Ann' },
      invalid: [],
      updatedAt: '2026-01-01T00:00:00Z',
      version: 1,
    } as CollectionRow)
    try {
      renderSection({ canEdit: false }) // a viewer gets display only.
      await screen.findByTestId('row-title-Row one') // the row renders...

      // The section has no new-row button...
      expect(screen.queryByTestId('group-new-row-Todo')).toBeNull() // ... and the cell is not a button.
      const name = screen.getByTestId('cell-name')
      expect(name.textContent).toContain('Ann') // the value still shows...
      expect(name.tagName).not.toBe('BUTTON') // ... but it cannot be edited.
    } finally {
      servedRows.length = 0
    }
  })
})
