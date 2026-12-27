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

vi.mock('../../api/client', async (importOriginal) => {
  // previewImportCsv and importCsv fetch directly, so the real ApiError and
  // toApiError must map their failures (R6-F52). Only the typed client is fake.
  const actual = await importOriginal<typeof import('../../api/client')>()
  return { ...actual, api: { GET: async () => ({}) } }
})

/** A 400 with the server's envelope message, like a too-large CSV. */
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

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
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
})
