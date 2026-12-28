import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { OptionCell } from './option-cell'
import type { SchemaDoc, SchemaProperty } from './api'

const calls = vi.hoisted(() => [] as { method: string; path: string; options?: unknown }[])
const schemaDoc = vi.hoisted(() => ({ current: { properties: [] } as SchemaDoc }))
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path, options })
    if (method === 'GET') {
      return {
        data: schemaDoc.current,
        error: undefined,
        response: { ok: true, headers: { get: () => '"1"' } },
      }
    }
    if (method === 'POST' && path.endsWith('/query')) {
      // The option-usage count: the delete dialog reads `total`.
      return { items: [], pageLinks: [], total: 2 }
    }
    if (method === 'POST') return {}
    return {} // PUT, PATCH and DELETE answers.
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

/** oneCall finds the single call of a method and path fragment. */
function oneCall(method: string, pathPart: string) {
  return calls.find((c) => c.method === method && c.path.includes(pathPart))
}

const status: SchemaProperty = {
  key: 'status',
  name: 'Status',
  type: 'STATUS',
  options: [
    { value: 'Todo', color: 'GRAY' },
    { value: 'Doing', color: 'BLUE' },
  ],
}

const tags: SchemaProperty = {
  key: 'tags',
  name: 'Tags',
  type: 'MULTI_SELECT',
  options: [{ value: 'net', color: 'GREEN' }],
}

function setupCell(property: SchemaProperty, value: unknown, canEdit = true) {
  schemaDoc.current = { properties: [property] }
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const row = {
    id: 'r1',
    title: 'Row one',
    icon: null,
    position: 'a0',
    properties: { [property.key]: value },
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 3,
  }
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <OptionCell property={property} row={row} pageId="p1" canEdit={canEdit} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('OptionCell', () => {
  it('picks a status value under the row version', async () => {
    setupCell(status, 'Todo')
    fireEvent.click(screen.getByTestId('cell-status'))
    fireEvent.click(await screen.findByTestId('option-Doing'))
    await waitFor(() => expect(oneCall('PATCH', 'properties')).toBeTruthy())
    expect(oneCall('PATCH', 'properties')?.options).toEqual({
      params: { path: { pageId: 'r1' }, header: { 'If-Match': '"3"' } },
      body: { set: { status: 'Doing' } },
    })
  })

  it('clears the value when the picked option is already set', async () => {
    setupCell(status, 'Todo')
    fireEvent.click(screen.getByTestId('cell-status'))
    fireEvent.click(await screen.findByTestId('option-Todo'))
    await waitFor(() => expect(oneCall('PATCH', 'properties')).toBeTruthy())
    expect(oneCall('PATCH', 'properties')?.options).toEqual({
      params: { path: { pageId: 'r1' }, header: { 'If-Match': '"3"' } },
      body: { unset: ['status'] },
    })
  })

  it('toggles multi-select values as a list', async () => {
    const labTags: SchemaProperty = {
      ...tags,
      options: [...(tags.options ?? []), { value: 'lab', color: 'BLUE' }],
    }
    setupCell(labTags, ['net', 'lab'])
    fireEvent.click(screen.getByTestId('cell-tags'))
    fireEvent.click(await screen.findByTestId('option-lab'))
    await waitFor(() => expect(oneCall('PATCH', 'properties')).toBeTruthy())
    expect(oneCall('PATCH', 'properties')?.options).toMatchObject({
      body: { set: { tags: ['net'] } },
    })
  })

  it('creates an option through the schema PUT under the ETag', async () => {
    setupCell(status, null)
    fireEvent.click(screen.getByTestId('cell-status'))
    fireEvent.change(await screen.findByTestId('option-new-name'), {
      target: { value: 'Blocked' },
    })
    fireEvent.change(screen.getByTestId('option-new-color'), { target: { value: 'RED' } })
    fireEvent.click(screen.getByTestId('option-create'))
    await waitFor(() => expect(oneCall('PUT', 'schema')).toBeTruthy())
    const call = oneCall('PUT', 'schema')
    expect(call?.options).toMatchObject({
      params: { path: { pageId: 'p1' }, header: { 'If-Match': '"1"' } },
    })
    const body = (call?.options as { body: { schema: SchemaDoc } }).body
    expect(body.schema.properties[0]?.options).toContainEqual({
      value: 'Blocked',
      color: 'RED',
    })
  })

  it('renames an option and carries optionRenames', async () => {
    setupCell(status, 'Todo')
    fireEvent.click(screen.getByTestId('cell-status'))
    fireEvent.click(await screen.findByTestId('option-rename-Todo'))
    const input = await screen.findByTestId('option-rename-input')
    fireEvent.change(input, { target: { value: 'Backlog' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(oneCall('PUT', 'schema')).toBeTruthy())
    const call = oneCall('PUT', 'schema')
    const body = call?.options as {
      body: {
        optionRenames?: { key: string; from: string; to: string }[]
        schema: SchemaDoc
      }
    }
    expect(body.body.optionRenames).toEqual([{ key: 'status', from: 'Todo', to: 'Backlog' }])
    expect(body.body.schema.properties[0]?.options?.[0]?.value).toBe('Backlog')
  })

  it('shows a value with no option greyed', async () => {
    setupCell(status, 'Archived')
    const chip = await screen.findByTestId('option-chip-Archived')
    expect(chip.className).toContain('text-text-muted')
  })

  it('counts rows holding a MULTI_SELECT option before deleting it', async () => {
    setupCell(tags, ['net'])
    fireEvent.click(screen.getByTestId('cell-tags'))
    fireEvent.click(await screen.findByTestId('option-delete-net'))

    // The count asks a filtered query: CONTAINS for the list value, limit 1.
    const confirm = screen.getByTestId('option-delete-confirm')
    await waitFor(() => expect(confirm.textContent).toContain('2 rows use'))
    const call = oneCall('POST', 'query')
    expect(call?.options).toEqual({
      params: { path: { pageId: 'p1' } },
      body: {
        definition: { filter: { property: 'tags', op: 'CONTAINS', value: 'net' } },
        limit: 1,
      },
    })
  })

  it('counts rows holding a STATUS option with EQ', async () => {
    setupCell(status, 'Todo')
    fireEvent.click(screen.getByTestId('cell-status'))
    fireEvent.click(await screen.findByTestId('option-delete-Todo'))

    const confirm = await screen.findByTestId('option-delete-confirm')
    await waitFor(() => expect(confirm.textContent).toContain('2 rows use'))
    const call = oneCall('POST', 'query')
    expect(call?.options).toEqual({
      params: { path: { pageId: 'p1' } },
      body: { definition: { filter: { property: 'status', op: 'EQ', value: 'Todo' } }, limit: 1 },
    })
  })

  // COL§3.2: viewers keep the chips, but lose the popover and option management.
  it('shows chips without a popover or management for viewers', async () => {
    setupCell(status, 'Todo', false) // canEdit is off.
    const cell = screen.getByTestId('cell-status')
    expect(cell.textContent).toContain('Todo') // the chip still shows...
    expect(cell.tagName).not.toBe('BUTTON') // ... but it is not the popover trigger.
    fireEvent.click(cell) // clicking opens nothing: no options, no management form...
    expect(screen.queryByTestId('option-Todo')).toBeNull() // ... and no creation input.
    expect(screen.queryByTestId('option-new-name')).toBeNull()
  })
})
