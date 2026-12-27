import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CsvImportDialog } from './import-dialog'

// The dialog renders through Radix, which needs a measurable box in jsdom.
vi.stubGlobal(
  'ResizeObserver',
  class {
    observe() {}
    unobserve() {}
    disconnect() {}
  },
)

// The job response per path, so a test can serve a finished IMPORT job.
const jobs = vi.hoisted(() => new Map<string, unknown>())
vi.mock('../../api/client', async (importOriginal) => {
  // previewImportCsv and importCsv fetch directly, so the real ApiError and
  // toApiError must map their failures (R6-F52). Only the typed client is fake.
  const actual = await importOriginal<typeof import('../../api/client')>()
  return {
    ...actual,
    api: {
      GET: async (path: string) => ({
        data: jobs.get(path),
        error: undefined,
        response: { ok: true },
      }),
    },
  }
})

const failPreview = () => {
  vi.stubGlobal('fetch', async (input: string) => {
    if (!String(input).includes('/preview')) return undefined
    return {
      ok: false,
      status: 400,
      json: async () => ({ error: { code: 'VALIDATION', message: 'The file has 1,002 lines' } }),
    } as unknown as Response
  })
}

/** A successful preview and start, so the dialog reaches its job state. */
const runImport = () => {
  const okJson = (body: unknown) => ({ ok: true, status: 200, json: async () => body })
  vi.stubGlobal('fetch', (async (input: string) => {
    const url = String(input)
    if (url.includes('/preview'))
      return okJson({
        lines: 1,
        matched: 0,
        created: 1,
        valuesCleared: 0,
        unclear: [],
        newProperties: [],
      })
    if (url.includes('/import-csv')) return okJson({ jobId: 'j1' })
    return undefined
  }) as typeof fetch)
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  jobs.clear()
})

describe('CsvImportDialog', () => {
  it('shows the server message when the preview fails', async () => {
    failPreview()
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <CsvImportDialog pageId="p1" onClose={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const file = new File(['title,note\nOne,two'], 'data.csv', { type: 'text/csv' })
    fireEvent.change(screen.getByTestId('import-file-input'), { target: { files: [file] } })

    // The error stays in the dialog with the server's message... (R6-F52)
    expect((await screen.findByTestId('import-preview-error')).textContent).toBe(
      'The file has 1,002 lines',
    ) // ... and no preview or start buttons replace it.
    expect(screen.queryByTestId('import-preview')).toBeNull()
  })

  it('shows the server message when the import job fails', async () => {
    runImport()
    jobs.set('/jobs/{jobId}', {
      id: 'j1',
      kind: 'IMPORT',
      status: 'FAILED',
      error: 'Line 3 has no title',
    })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <CsvImportDialog pageId="p1" onClose={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const file = new File(['title\nOne'], 'data.csv', { type: 'text/csv' })
    fireEvent.change(screen.getByTestId('import-file-input'), { target: { files: [file] } })
    await screen.findByTestId('import-preview')
    fireEvent.click(screen.getByTestId('import-create-all'))

    // The generic notice carries the job's error, not just "failed".
    expect((await screen.findByTestId('import-failed')).textContent).toBe(
      'The import failed: Line 3 has no title',
    )
  })

  it('shows a plain notice when the job has no error text', async () => {
    runImport()
    jobs.set('/jobs/{jobId}', { id: 'j1', kind: 'IMPORT', status: 'FAILED', error: null })
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    })
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <CsvImportDialog pageId="p1" onClose={() => {}} />
        </MemoryRouter>
      </QueryClientProvider>,
    )

    const file = new File(['title\nOne'], 'data.csv', { type: 'text/csv' })
    fireEvent.change(screen.getByTestId('import-file-input'), { target: { files: [file] } })
    await screen.findByTestId('import-preview')
    fireEvent.click(screen.getByTestId('import-create-all'))

    expect((await screen.findByTestId('import-failed')).textContent).toBe('The import failed.')
  })
})
