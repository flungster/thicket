import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { CollectionGrid } from './grid'

beforeAll(() => {
  Object.defineProperty(HTMLElement.prototype, 'clientHeight', {
    configurable: true,
    value: 600,
  })
})

afterEach(() => {
  cleanup()
  state.puts = []
  state.jobStatus = 'SUCCEEDED'
  state.jobResult = {}
})

const state = vi.hoisted(() => ({
  puts: [] as { path: string; body: unknown }[],
  jobStatus: 'SUCCEEDED',
  jobResult: {} as Record<string, unknown>,
}))

vi.mock('../../api/client', () => {
  const schema = {
    properties: [
      { key: 'name', name: 'Name', type: 'TEXT' },
      { key: 'estimate', name: 'Estimate', type: 'NUMBER' },
      {
        key: 'status',
        name: 'Status',
        type: 'STATUS',
        options: [
          { value: 'Todo', color: 'GRAY' },
          { value: 'Done', color: 'GREEN' },
        ],
      },
    ],
  }
  const call = async (path: string, opts?: { body?: unknown }) => {
    if (path === '/collections/{pageId}/schema' && opts?.body !== undefined) {
      state.puts.push({ path, body: opts.body })
      return { schema, jobIds: ['job-1'] }
    }
    return { items: [], pageLinks: [], total: 0 }
  }
  const get = async (path: string) => {
    if (path === '/jobs/{jobId}') {
      return {
        id: 'job-1',
        kind: 'COLLECTION_RETYPE',
        status: state.jobStatus,
        result: state.jobResult,
        error: null,
        createdAt: '2026-01-01T00:00:00Z',
        finishedAt: '2026-01-01T00:00:01Z',
      }
    }
    // The schema hook reads the ETag from the response headers.
    return {
      data: schema,
      error: undefined,
      response: { ok: true, headers: { get: () => '"1"' } },
    }
  }
  return {
    api: { GET: get, POST: call, PUT: call, DELETE: call },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
  }
})

async function setup(canEdit = true) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <CollectionGrid
          pageId="p1"
          spaceId="s1"
          canEdit={canEdit}
          view={{ id: 'v1', name: 'All', type: 'TABLE', definition: {}, version: 1 }}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await screen.findByTestId('column-header-name')
}

/** openMenu opens a column's ⋯ menu the way the keyboard does in jsdom. */
async function openMenu(key: string) {
  const trigger = screen.getByTestId(`column-menu-button-${key}`)
  fireEvent.keyDown(trigger, { key: 'Enter', button: 0 })
  return screen.findByRole('menu')
}

describe('ColumnMenu', () => {
  it('renames a column through the schema PUT', async () => {
    await setup()
    await openMenu('name')
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Rename' }))
    const input = await screen.findByTestId('column-rename-input')
    fireEvent.change(input, { target: { value: 'Full name' } })
    fireEvent.click(screen.getByTestId('column-rename-save'))
    await waitFor(() => expect(state.puts).toHaveLength(1))
    const body = state.puts[0].body as {
      schema: { properties: { key: string; name: string }[] }
    }
    expect(body.schema.properties).toContainEqual({ key: 'name', name: 'Full name', type: 'TEXT' })
  })

  it('deletes a column from the schema and keeps the rows', async () => {
    await setup()
    await openMenu('estimate')
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    fireEvent.click(await screen.findByTestId('column-delete-confirm'))
    await waitFor(() => expect(state.puts).toHaveLength(1))
    const body = state.puts[0].body as { schema: { properties: { key: string }[] } }
    expect(body.schema.properties.map((p) => p.key)).toEqual(['name', 'status'])
  })

  it('reports the retype job outcome with links to unconverted rows', async () => {
    state.jobResult = { converted: 2, unconverted: 1, unconvertedRowIds: ['r1'] }
    await setup()
    await openMenu('estimate')
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Change type' }))
    fireEvent.change(await screen.findByTestId('column-type-select'), {
      target: { value: 'TEXT' },
    })
    fireEvent.click(screen.getByTestId('column-type-confirm'))
    const result = await screen.findByTestId('retype-result')
    expect(result.textContent).toContain('2 values converted')
    expect(result.textContent).toContain('1 did not convert')
    expect(screen.getByTestId('retype-unconverted-r1').getAttribute('href')).toBe('/p/r1')
  })

  it('shows no menu for viewers', async () => {
    await setup(false)
    expect(screen.queryByTestId('column-menu-button-name')).toBeNull()
  })

  it('keeps options when retyping between optioned types (R6-F34)', async () => {
    await setup()
    await openMenu('status') // STATUS with two options.
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Change type' }))
    fireEvent.change(screen.getByTestId('column-type-select'), { target: { value: 'SELECT' } })
    fireEvent.click(screen.getByTestId('column-type-confirm'))
    await waitFor(() => expect(state.puts).toHaveLength(1))
    const body = state.puts[0].body as { schema: { properties: unknown[] } }
    expect(body.schema.properties).toContainEqual({
      key: 'status',
      name: 'Status',
      type: 'SELECT',
      options: [
        { value: 'Todo', color: 'GRAY' },
        { value: 'Done', color: 'GREEN' },
      ],
    })
  })

  it('gives a new STATUS the default options (R6-F34)', async () => {
    await setup()
    await openMenu('name') // TEXT has no options.
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Change type' }))
    fireEvent.change(screen.getByTestId('column-type-select'), { target: { value: 'STATUS' } })
    fireEvent.click(screen.getByTestId('column-type-confirm'))
    await waitFor(() => expect(state.puts).toHaveLength(1))
    const body = state.puts[0].body as { schema: { properties: unknown[] } }
    expect(body.schema.properties).toContainEqual({
      key: 'name',
      name: 'Name',
      type: 'STATUS',
      options: [
        { value: 'Todo', color: 'GRAY' },
        { value: 'Doing', color: 'BLUE' },
        { value: 'Done', color: 'GREEN' },
      ],
    })
  })
})
