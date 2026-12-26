import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { FilterMenu, countConditions, pruneFilter, type FilterNode } from './filter-menu'
import { type SchemaProperty } from './api'

afterEach(cleanup)

vi.mock('../../api/client', () => {
  const GET = (path: string) => {
    if (path.includes('/members')) {
      return { items: [{ user: { id: 'u1', username: 'ann' } }] }
    }
    // The schema hook reads the ETag from the response headers.
    return {
      data: {
        properties: [
          { key: 'name', name: 'Name', type: 'TEXT' },
          { key: 'estimate', name: 'Estimate', type: 'NUMBER' },
          { key: 'done', name: 'Done', type: 'CHECKBOX' },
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
      },
      error: undefined,
      response: { ok: true, headers: { get: () => '"1"' } },
    }
  }
  return {
    api: { GET, POST: async () => ({}), PUT: async () => ({}), DELETE: async () => ({}) },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
  }
})

/**
 * Renders FilterMenu the way the view toolbar does: the parent owns the
 * filter and feeds it back, so every edit re-renders with the new tree.
 */
function setup(initial: FilterNode | null = null, onChange = vi.fn()) {
  function Harness() {
    const [filter, setFilter] = useState<FilterNode | null>(initial)
    return (
      <FilterMenu
        pageId="p1"
        spaceId="s1"
        filter={filter}
        onChange={(next) => {
          setFilter(next)
          onChange(next)
        }}
      />
    )
  }
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <Harness />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByTestId('filter-button'))
  return onChange
}

const last = (spy: ReturnType<typeof vi.fn>) => spy.mock.calls[spy.mock.calls.length - 1][0]

describe('FilterMenu', () => {
  it('counts conditions and badges the trigger', () => {
    const filter: FilterNode = {
      and: [
        { property: 'title', op: 'CONTAINS', value: 'x' },
        { or: [{ property: 'name', op: 'EQ', value: 'Ann' }] },
      ],
    }
    expect(countConditions(filter)).toBe(2)
    setup(filter)
    expect(screen.getByTestId('filter-button').textContent).toContain('Filter · 2')
  })

  it('adds a title condition and edits its operator and value', () => {
    const onChange = setup()
    fireEvent.click(screen.getByTestId('add-condition'))
    expect(last(onChange)).toEqual({ and: [{ property: 'title', op: 'EQ' }] })

    fireEvent.change(screen.getByTestId('filter-op-title'), { target: { value: 'CONTAINS' } })
    expect(last(onChange)).toEqual({ and: [{ property: 'title', op: 'CONTAINS' }] })
    fireEvent.change(screen.getByTestId('filter-value-title'), { target: { value: 'hi' } })
    expect(last(onChange)).toEqual({
      and: [{ property: 'title', op: 'CONTAINS', value: 'hi' }],
    })
  })

  it('switches the offered operators when the property type changes', async () => {
    const onChange = setup()
    fireEvent.click(screen.getByTestId('add-condition'))
    // The options list comes from the (async) schema query.
    await screen.findByRole('option', { name: 'Status' })
    fireEvent.change(screen.getByTestId('filter-property-title'), {
      target: { value: 'status' },
    })
    expect(last(onChange)).toEqual({ and: [{ property: 'status', op: 'EQ' }] })

    // The op list follows the new type: STATUS offers IN.
    fireEvent.change(screen.getByTestId('filter-op-status'), { target: { value: 'IN' } })
    expect(last(onChange)).toEqual({ and: [{ property: 'status', op: 'IN' }] })
    // IN takes a list of the property's options.
    fireEvent.click(screen.getByTestId('filter-value-status-Todo'))
    expect(last(onChange)).toEqual({ and: [{ property: 'status', op: 'IN', value: ['Todo'] }] })
  })

  it('removes the last condition to an empty tree (null)', () => {
    const onChange = setup({ and: [{ property: 'title', op: 'IS_EMPTY' }] })
    fireEvent.click(screen.getByTestId('filter-remove-title'))
    expect(last(onChange)).toBeNull()
  })

  it('toggles the root group between and and or', () => {
    const onChange = setup({ and: [{ property: 'title', op: 'IS_EMPTY' }] })
    fireEvent.change(screen.getByLabelText('Match'), { target: { value: 'or' } })
    expect(last(onChange)).toEqual({ or: [{ property: 'title', op: 'IS_EMPTY' }] })
  })

  it('keeps the group depth limit at three', () => {
    setup({ and: [{ property: 'title', op: 'IS_EMPTY' }] })
    // Root (depth 1) takes a group; the nested group takes another: depth 3.
    // A group's own "+ Group" renders inside its section, before the parent's.
    fireEvent.click(screen.getByTestId('add-group'))
    fireEvent.click(screen.getAllByTestId('add-group')[0])
    expect(screen.getAllByTestId('filter-group')).toHaveLength(2)
    // The deepest group cannot nest further: its "+ Group" is disabled.
    const addGroup = screen.getAllByTestId('add-group')[0]
    expect(addGroup.hasAttribute('disabled')).toBe(true)
  })

  it('starts a CHECKBOX condition with value false (R6-F33)', async () => {
    const onChange = setup()
    fireEvent.click(screen.getByTestId('add-condition'))
    // The options list comes from the (async) schema query.
    await screen.findByRole('option', { name: 'Done' })
    fireEvent.change(screen.getByTestId('filter-property-title'), { target: { value: 'done' } })
    // EQ needs a boolean; false is the unchecked default.
    expect(last(onChange)).toEqual({ and: [{ property: 'done', op: 'EQ', value: false }] })
  })
})

describe('pruneFilter (R6-F33)', () => {
  it('removes conditions that need a value but have none', () => {
    expect(pruneFilter(null)).toBeNull()
    expect(pruneFilter({ property: 'title', op: 'EQ' })).toBeNull()
    // false is a value; IS_EMPTY never takes one.
    expect(pruneFilter({ property: 'done', op: 'EQ', value: false })).toEqual({
      property: 'done',
      op: 'EQ',
      value: false,
    })
    expect(pruneFilter({ property: 'title', op: 'IS_EMPTY' })).toEqual({
      property: 'title',
      op: 'IS_EMPTY',
    })
  })

  it('removes empty groups and keeps the survivors', () => {
    const alive = { property: 'b', op: 'CONTAINS', value: 'x' }
    const dead = { property: 'a', op: 'EQ' } // EQ needs a value.
    expect(pruneFilter({ and: [] })).toBeNull()
    // Every child dies, so the group dies too.
    expect(pruneFilter({ and: [dead] })).toBeNull()
    // One survivor unwraps to the bare condition.
    expect(pruneFilter({ and: [dead, alive] })).toEqual(alive)
    // Two survivors stay in their group.
    expect(pruneFilter({ and: [alive, { ...dead, value: 'y' }] })).toEqual({
      and: [alive, { property: 'a', op: 'EQ', value: 'y' }],
    })
  })

  it('keeps a complete tree untouched', () => {
    const filter: FilterNode = { and: [{ property: 'title', op: 'EQ', value: 'x' }] }
    expect(pruneFilter(filter)).toEqual(filter)
  })

  it('treats cleared inputs and empty lists as missing with the types', () => {
    const estimate: SchemaProperty = { key: 'estimate', name: 'Estimate', type: 'NUMBER' }
    const status: SchemaProperty = { key: 'status', name: 'Status', type: 'STATUS' }
    const name: SchemaProperty = { key: 'name', name: 'Name', type: 'TEXT' }
    // A cleared number input sends '' — missing for a non-text property (COL§3).
    expect(pruneFilter({ property: 'estimate', op: 'EQ', value: '' }, [estimate])).toBeNull()
    // An IN list with nothing ticked sends [] — missing regardless of type.
    expect(pruneFilter({ property: 'status', op: 'IN', value: [] }, [status])).toBeNull()
    // '' is a real value for text properties.
    expect(pruneFilter({ property: 'name', op: 'EQ', value: '' }, [name])).toEqual({
      property: 'name',
      op: 'EQ',
      value: '',
    })
  })
})
