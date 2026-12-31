import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { SchemaProperty } from './api'
import { PropertyValue } from './cells'
import { afterEach, describe, expect, it, vi } from 'vitest'

const calls = vi.hoisted(() => [] as { method: string; path: string; options?: unknown }[])
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path, options })
    return {}
  }
  return {
    api: { GET: call('GET'), POST: call('POST'), PUT: call('PUT'), PATCH: call('PATCH') },
    unwrap: async (request: Promise<unknown>) => request,
    toApiError: () => undefined,
  }
})

afterEach(() => {
  cleanup()
  calls.length = 0
})

const estimate: SchemaProperty = { key: 'estimate', name: 'Estimate', type: 'NUMBER' }

function rowOf(value: unknown) {
  return {
    id: 'r1',
    title: 'Row one',
    icon: null,
    position: 'a0',
    properties: { estimate: value },
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 7,
  }
}

function renderCell(value: unknown) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <PropertyValue
        property={estimate}
        row={rowOf(value)}
        titles={new Map()}
        pageId="p1"
        spaceId="s1"
      />
    </QueryClientProvider>,
  )
}

describe('TextLikeCell (NUMBER)', () => {
  it('shows keyboard focus on the editor', async () => {
    renderCell(undefined)
    fireEvent.click(screen.getByTestId('cell-estimate'))
    const editor = await screen.findByTestId('cell-editor-estimate')
    expect(editor.className).toContain('focus-visible:ring-2')
  })

  it('sends a finite draft as a number', async () => {
    renderCell(undefined)
    fireEvent.click(screen.getByTestId('cell-estimate'))
    const editor = await screen.findByTestId('cell-editor-estimate')
    fireEvent.change(editor, { target: { value: '3.5' } })
    fireEvent.keyDown(editor, { key: 'Enter' })

    await vi.waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const call = calls.find((c) => c.method === 'PATCH')
    expect(call?.options).toMatchObject({ body: { set: { estimate: 3.5 } } })
  })

  it('keeps a non-finite draft as its text instead of sending null', async () => {
    renderCell(undefined)
    fireEvent.click(screen.getByTestId('cell-estimate'))
    const editor = await screen.findByTestId('cell-editor-estimate')
    // Number("1e400") is Infinity: JSON.stringify would turn it into null.
    fireEvent.change(editor, { target: { value: '1e400' } })
    fireEvent.keyDown(editor, { key: 'Enter' })

    await vi.waitFor(() => expect(calls.some((c) => c.method === 'PATCH')).toBe(true))
    const call = calls.find((c) => c.method === 'PATCH')
    // The server stores it as text and flags the cell invalid (COL§2.1).
    expect(call?.options).toMatchObject({ body: { set: { estimate: '1e400' } } })
  })
})

describe('CheckBoxCell (R9-F12)', () => {
  const done: SchemaProperty = { key: 'done', name: 'Done', type: 'CHECKBOX' }

  function renderCheckbox(value: unknown, canEdit = true) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    return render(
      <QueryClientProvider client={client}>
        <PropertyValue
          property={done}
          row={{ ...rowOf(null), properties: { done: value } }}
          titles={new Map()}
          pageId="p1"
          spaceId="s1"
          canEdit={canEdit}
        />
      </QueryClientProvider>,
    )
  }

  it('shows an unchecked box for editors when the value is missing', () => {
    renderCheckbox(undefined)
    const box = screen.getByRole('checkbox')
    expect(box.getAttribute('aria-checked')).toBe('false')
    // Missing means false (COL§2.1): the empty box is still shown and clickable.
    expect(screen.getByLabelText('unchecked')).toBeTruthy()
  })

  it('shows an unchecked box for viewers when the value is missing', () => {
    renderCheckbox(undefined, false)
    expect(screen.getByTestId('cell-done')).toBeTruthy()
    expect(screen.getByLabelText('unchecked')).toBeTruthy()
  })

  it('keeps the checked box for a true value', () => {
    renderCheckbox(true)
    expect(screen.getByRole('checkbox').getAttribute('aria-checked')).toBe('true')
    expect(screen.getByLabelText('checked')).toBeTruthy()
  })
})
