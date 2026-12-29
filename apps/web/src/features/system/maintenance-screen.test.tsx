import { cleanup, render, screen, waitFor } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'
import { isMaintenance, markMaintenance } from '../../api/maintenance'
import { useMaintenancePolling } from './api'
import { MaintenanceScreen } from './maintenance-screen'

// The client binds fetch at module load; the stub comes through globalThis
// (the pattern of publish-dialog.test.tsx).
vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: createClient<paths>({
    baseUrl: 'http://test.local/api/v1',
    fetch: (request) => globalThis.fetch(request),
  }),
}))

// The maintenance signal is a module-level flag with no way back down (a
// reload resets it): once marked, it stays marked for the rest of the file.
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

/** Stubs fetch to answer GET /maintenance with the current `active`. */
function stubMaintenance(state: { active: boolean; calls: string[] }) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (request: Request) => {
      state.calls.push(request.url)
      return new Response(JSON.stringify({ active: state.active }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }),
  )
}

describe('maintenance', () => {
  it('the screen stays out of the way until the signal flips', () => {
    expect(isMaintenance()).toBe(false)
    const { container } = render(<MaintenanceScreen />)
    expect(container.firstChild).toBeNull()
  })

  it('the screen shows the restoring message once marked', () => {
    const state = { active: true, calls: [] as string[] }
    stubMaintenance(state)
    markMaintenance()
    render(<MaintenanceScreen />)
    expect(screen.getByTestId('maintenance-screen')).toBeTruthy()
    expect(screen.getByText('Restoring a backup')).toBeTruthy()
  })

  it('polls GET /maintenance and finishes when the restore is over', async () => {
    const state = { active: true, calls: [] as string[] }
    stubMaintenance(state)
    const onDone = vi.fn()

    function Probe() {
      useMaintenancePolling(true, onDone)
      return null
    }
    render(<Probe />)

    // The first poll still says active: nothing happens yet.
    await waitFor(() => expect(state.calls.some((url) => url.includes('/maintenance'))).toBe(true))
    expect(onDone).not.toHaveBeenCalled()

    // The retry lands on its 2 s timer; once it sees active false, it ends.
    state.active = false
    await waitFor(() => expect(onDone).toHaveBeenCalled(), { timeout: 8_000 })
  })
})
