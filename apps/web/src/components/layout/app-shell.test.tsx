import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, fireEvent, cleanup } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it } from 'vitest'
import { AppShell } from './app-shell'
import { ThemeProvider } from './theme'

afterEach(cleanup)

function renderShell() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={['/']}>
        <ThemeProvider>
          <Routes>
            <Route element={<AppShell />}>
              <Route index element={<div>canvas</div>} />
            </Route>
          </Routes>
        </ThemeProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('AppShell', () => {
  it('renders the shell with sidebar and canvas', () => {
    renderShell()
    expect(screen.getByText('Spaces')).toBeTruthy()
    expect(screen.getByText('canvas')).toBeTruthy()
  })

  it('collapses and expands the sidebar', () => {
    renderShell()
    const toggle = screen.getByLabelText('Toggle sidebar')

    fireEvent.click(toggle)
    expect(screen.queryByText('Spaces')).toBeNull()

    fireEvent.click(toggle)
    expect(screen.getByText('Spaces')).toBeTruthy()
  })

  it('applies the stored dark theme on load', () => {
    localStorage.setItem('thicket.theme', 'dark')
    renderShell()
    expect(document.documentElement.classList.contains('dark')).toBe(true)
    localStorage.removeItem('thicket.theme')
  })
})
