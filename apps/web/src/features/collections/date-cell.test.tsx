import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { DateCell, isDateValue, monthMatrix } from './date-cell'
import type { SchemaProperty } from './api'

const calls = vi.hoisted(() => [] as { method: string; path: string; options?: unknown }[])
vi.mock('../../api/client', () => {
  const call = (method: string) => async (path: string, options?: unknown) => {
    calls.push({ method, path, options })
    return {}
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

const due: SchemaProperty = { key: 'due', name: 'Due', type: 'DATE' }

function setupCell(value: unknown) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const row = {
    id: 'r1',
    title: 'Row one',
    icon: null,
    position: 'a0',
    properties: { due: value },
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 5,
  }
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DateCell property={due} row={row} pageId="p1" />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('DateCell', () => {
  it('shows keyboard focus on the input', () => {
    setupCell(null)
    expect(screen.getByTestId('cell-editor-due').className).toContain('focus-visible:ring-2')
  })

  it('picks a day from the calendar under the row version', async () => {
    setupCell(null)
    fireEvent.click(screen.getByTestId('date-open'))
    // January 2026 starts on a Thursday; day 12 is a Monday.
    expect(screen.getByTestId('date-month-label').textContent).toBe(
      `${new Date().toLocaleString('en', { month: 'long' })} ${new Date().getUTCFullYear()}`,
    )
    fireEvent.click(await screen.findByTestId('date-day-15'))
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]).toMatchObject({
      method: 'PATCH',
      path: '/pages/{pageId}/properties',
      options: {
        params: { path: { pageId: 'r1' }, header: { 'If-Match': '"5"' } },
        body: { set: { due: expect.stringMatching(/^\d{4}-\d{2}-15$/) } },
      },
    })
  })

  it('typing a valid date saves on Enter', async () => {
    setupCell(null)
    const input = screen.getByTestId('cell-editor-due')
    fireEvent.change(input, { target: { value: '2027-03-14' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]?.options).toMatchObject({ body: { set: { due: '2027-03-14' } } })
  })

  it('Today and the initial month use local time, not UTC', async () => {
    const oldTz = process.env.TZ
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      // Sydney is UTC+11 in January: 20:30 on Jan 31 UTC is Feb 1, 07:30 local.
      process.env.TZ = 'Australia/Sydney'
      vi.setSystemTime('2027-01-31T20:30:00Z')
      setupCell(null)
      fireEvent.click(screen.getByTestId('date-open'))
      // The calendar opens on the local month (February 2027), not the UTC one.
      expect(screen.getByTestId('date-month-label').textContent).toBe(
        `${new Date().toLocaleString('en', { month: 'long' })} ${new Date().getFullYear()}`,
      )
      fireEvent.click(await screen.findByTestId('date-today'))
      await waitFor(() => expect(calls).toHaveLength(1))
      // ... and Today saves the local day.
      expect(calls[0]?.options).toMatchObject({ body: { set: { due: '2027-02-01' } } })
    } finally {
      vi.useRealTimers()
      process.env.TZ = oldTz
    }
  })

  it('clearing unsets the key', async () => {
    setupCell('2027-03-14')
    const input = screen.getByTestId('cell-editor-due')
    fireEvent.change(input, { target: { value: '' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(calls).toHaveLength(1))
    expect(calls[0]?.options).toMatchObject({ body: { unset: ['due'] } })
  })

  it('shows a stored RFC 3339 datetime as its date part', async () => {
    setupCell('2027-01-20T10:30:45Z')
    const cell = screen.getByTestId('cell-due')
    expect(cell.hasAttribute('data-invalid')).toBe(false) // not flagged...
    const input = screen.getByTestId('cell-editor-due') as HTMLInputElement
    expect(input.value).toBe('2027-01-20') // ... and the day is shown.
  })

  it('flags a value that is not a real date and keeps it', async () => {
    setupCell('2027-13-45')
    const cell = screen.getByTestId('cell-due')
    expect(cell.getAttribute('data-invalid')).toBe('true')
    expect(screen.getByLabelText('invalid value')).toBeTruthy()
    expect(screen.getByTestId('cell-editor-due').getAttribute('value')).toBe('2027-13-45')
  })
})

describe('isDateValue', () => {
  it('accepts real ISO days and RFC 3339 datetimes', () => {
    expect(isDateValue('2027-03-14')).toBe(true)
    expect(isDateValue('2027-03-14T00:00:00Z')).toBe(true)
    expect(isDateValue('2027-01-20T10:30:45+05:30')).toBe(true)
    expect(isDateValue('2027-01-20T10:00:00.000Z')).toBe(true)
    expect(isDateValue('2027-01-20T10:00:00.5+02:00')).toBe(true)
    expect(isDateValue('2027-01-20T10:00.5Z')).toBe(false)
    expect(isDateValue('2027-13-45')).toBe(false)
    expect(isDateValue('2027-13-45T10:00:00Z')).toBe(false) // impossible calendar day...
    expect(isDateValue('2027-02-30T10:00:00Z')).toBe(false) // ... in either shape.
    expect(isDateValue('2027-2-14')).toBe(false)
    expect(isDateValue(42)).toBe(false)
  })
})

describe('monthMatrix', () => {
  it('starts weeks on Monday and covers the month', () => {
    // January 2026: the 1st is a Thursday, so three leading blanks.
    const matrix = monthMatrix(2026, 0)
    expect(matrix[0]?.slice(0, 4)).toEqual([0, 0, 0, 1])
    const days = matrix.flat().filter((d) => d > 0)
    expect(days).toHaveLength(31)
    expect(days[0]).toBe(1)
    expect(days.at(-1)).toBe(31)
  })
})
