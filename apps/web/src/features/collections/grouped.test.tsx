import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { LegacyColumnDef } from '@tanstack/react-table/legacy'
import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { PropertyValue, TitleCell } from './cells'
import type { components } from '../../api/schema'
import { GroupSection, groupLabel } from './grouped'
import type { ViewDefinition } from './api'
import { afterEach, describe, expect, it, vi } from 'vitest'

afterEach(cleanup)

type CollectionRow = components['schemas']['CollectionRow']
/** What the group query returns. */
const servedRows = vi.hoisted(() => [] as unknown[])

vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string) => {
    if (method === 'POST' && path.endsWith('/query')) {
      // A copy per response: the cache must not share arrays with this fixture.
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

function renderSection(opts?: { definition?: Partial<ViewDefinition>; canEdit?: boolean }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <GroupSectionHarness definition={opts?.definition} canEdit={opts?.canEdit ?? true} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { client, ...view }
}

function GroupSectionHarness({
  definition,
  canEdit = true,
}: {
  definition?: Partial<ViewDefinition>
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
      parked={[]}
      parkedTitles={new Map()}
      track={() => {}}
      properties={[{ key: 'name', name: 'Name', type: 'TEXT' }]}
      spaceId="s1"
      makeColumns={makeColumns}
      widthOf={() => 200}
    />
  )
}

describe('GroupSection', () => {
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
