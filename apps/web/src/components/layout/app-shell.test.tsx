import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, fireEvent, cleanup } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppShell } from './app-shell'
import { ThemeProvider } from './theme'
import { queryKeys } from '../../api/query-key'

const createPage = vi.fn()
vi.mock('../../features/tree/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../features/tree/api')>()),
  useCreatePage: () => ({ mutate: createPage, mutateAsync: createPage }),
}))

afterEach(cleanup)

function renderShell(path = '/') {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  queryClient.setQueryData(queryKeys.page('p1'), { spaceId: 's1', parentId: 'parent' })
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[path]}>
        <ThemeProvider>
          <Routes>
            <Route element={<AppShell />}>
              <Route index element={<div>canvas</div>} />
              <Route path="p/:pageId" element={<div>page</div>} />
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

  // FE§3.1: the frame around the content sheet sits on bg-subtle, whose
  // Tailwind class is bg-bg-subtle (R10-F09).
  it('puts the frame on the subtle background', () => {
    const { container } = renderShell()
    expect(container.querySelector('.h-screen')?.classList.contains('bg-bg-subtle')).toBe(true)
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

  it('toggles the sidebar with ⌘\\', () => {
    renderShell()
    fireEvent.keyDown(window, { key: '\\', metaKey: true })
    expect(screen.queryByText('Spaces')).toBeNull()
    fireEvent.keyDown(window, { key: '\\', ctrlKey: true })
    expect(screen.getByText('Spaces')).toBeTruthy()
  })

  it('creates a sibling of the current page with ⌘N', () => {
    renderShell('/p/p1')
    fireEvent.keyDown(window, { key: 'n', metaKey: true })
    expect(createPage).toHaveBeenCalledWith(
      { spaceId: 's1', parentId: 'parent', title: 'Untitled' },
      expect.anything(),
    )
  })
})
