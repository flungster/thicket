import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { SpaceSettingsDialog } from './settings-dialog'

// The client binds fetch at module load; the stub comes through globalThis.
vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: createClient<paths>({
    baseUrl: 'http://test.local/api/v1',
    fetch: (request) => globalThis.fetch(request),
  }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

/** Routes the fetch stub by URL substring. */
function stubApi(routes: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      const url = request.url
      for (const [match, body] of Object.entries(routes)) {
        if (url.includes(match)) {
          return new Response(JSON.stringify(body), {
            headers: { 'Content-Type': 'application/json' },
          })
        }
      }
      return new Response('{}', { status: 500, headers: { 'Content-Type': 'application/json' } })
    }),
  )
}

function renderDialog() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <SpaceSettingsDialog
        spaceId="s1"
        spaceName="Private"
        spaceIcon="🔒"
        spaceVisibility="PRIVATE"
      />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByTestId('space-settings-button'))
}

describe('SpaceSettingsDialog', () => {
  it('lists members with roles and offers candidates', async () => {
    stubApi({
      '/members': {
        items: [
          { user: { id: 'u1', displayName: 'Ann', username: 'ann' }, role: 'OWNER' },
          { user: { id: 'u2', displayName: 'Bo' }, role: 'EDITOR' },
        ],
      },
      '/member-candidates': { items: [{ id: 'u3', username: 'cy', displayName: 'Cy' }] },
    })
    renderDialog()
    expect(await screen.findByText('Ann @ann')).toBeTruthy()
    expect(screen.getByText('Bo')).toBeTruthy()
    const roleSelect = screen.getByLabelText('Role of Bo') as HTMLSelectElement
    expect(roleSelect.value).toBe('EDITOR')
    expect(screen.getByLabelText('Remove Bo')).toBeTruthy()
    // The owner has neither a role select nor a remove button.
    expect(screen.queryByLabelText('Role of Ann')).toBeNull()
    expect(screen.getByText('+ Cy')).toBeTruthy()
  })

  it('offers only PRIVATE and MEMBERS visibility', async () => {
    stubApi({
      '/members': { items: [] },
      '/member-candidates': { items: [] },
    })
    renderDialog()
    const select = (await screen.findByTestId('space-visibility')) as HTMLSelectElement
    const values = Array.from(select.options).map((option) => option.value)
    expect(values).toEqual(['PRIVATE', 'MEMBERS'])
  })
})
