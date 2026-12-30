import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { MemoryRouter } from 'react-router'
import { afterEach, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { WorkspaceMenu } from './workspace-menu'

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

it('shows a member the workspace name', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(
      async () =>
        new Response(JSON.stringify({ id: 'u', role: 'MEMBER', workspaceName: 'Homelab' }), {
          headers: { 'Content-Type': 'application/json' },
        }),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <WorkspaceMenu />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  // The trigger's accessible name is the workspace name (the chevron icon is
  // aria-hidden).
  expect(await screen.findByRole('button', { name: 'Homelab' })).toBeTruthy()
})
