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
// The POST answer per path; tests replace it to fail the preview or start.
const postAnswer = vi.hoisted(() => ({ current: null as null | ((path: string) => unknown) }))
vi.mock('../../api/client', async (importOriginal) => {
  // Only the typed client is fake; the real unwrap maps its failures.
  const actual = await importOriginal<typeof import('../../api/client')>()
  return {
    ...actual,
    api: {
      GET: async (path: string) => ({
        data: jobs.get(path),
        error: undefined,
        response: { ok: true },
      }),
      POST: async (path: string) => postAnswer.current?.(path),
    },
  }
})

const failPreview = () => {
  postAnswer.current = () => ({
    data: undefined,
    error: { error: { code: 'VALIDATION', message: 'The file has 1,002 lines' } },
    response: { ok: false, status: 400 },
  })
}

/** A successful preview and start, so the dialog reaches its job state. */
const runImport = () => {
  postAnswer.current = (path: string) => {
    if (String(path).includes('/preview'))
      return {
        data: {
          lines: 1,
          matched: 0,
          created: 1,
          valuesCleared: 0,
          unclear: [],
          newProperties: [],
        },
        error: undefined,
        response: { ok: true },
      }
    if (String(path).includes('/import-csv'))
      return { data: { jobId: 'j1' }, error: undefined, response: { ok: true } }
    return { data: {}, error: undefined, response: { ok: true } }
  }
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  jobs.clear()
  postAnswer.current = null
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

    // The error stays in the dialog with the server's message...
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
      error: 'You no longer have access to this collection.',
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
      'You no longer have access to this collection.',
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
