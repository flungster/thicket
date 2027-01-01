import { render, cleanup } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ThemeProvider } from './theme'

/**
 * The v1.2 default theme is dark (FE§4): with nothing stored the app starts
 * dark, and a stored `light`, `dark` or `system` choice is kept. `system`
 * follows the OS setting through matchMedia, which src/test/setup.ts stubs to
 * false; these tests stub it themselves to cover both OS settings.
 */

afterEach(() => {
  cleanup()
  localStorage.clear()
  document.documentElement.classList.remove('dark')
  vi.restoreAllMocks()
})

function renderTheme() {
  return render(
    <ThemeProvider>
      <span>content</span>
    </ThemeProvider>,
  )
}

function stubSystemPrefersDark(matches: boolean) {
  vi.spyOn(window, 'matchMedia').mockImplementation(
    (query: string) =>
      ({
        matches: query.includes('prefers-color-scheme') && matches,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      }) as unknown as MediaQueryList,
  )
}

function isDarkApplied(): boolean {
  return document.documentElement.classList.contains('dark')
}

describe('ThemeProvider', () => {
  it('starts dark when nothing is stored', () => {
    renderTheme()
    expect(isDarkApplied()).toBe(true)
  })

  it('keeps a stored light choice', () => {
    localStorage.setItem('thicket.theme', 'light')
    renderTheme()
    expect(isDarkApplied()).toBe(false)
  })

  it('keeps a stored dark choice', () => {
    localStorage.setItem('thicket.theme', 'dark')
    renderTheme()
    expect(isDarkApplied()).toBe(true)
  })

  it('follows the OS with a stored system choice', () => {
    localStorage.setItem('thicket.theme', 'system')

    stubSystemPrefersDark(true)
    renderTheme()
    expect(isDarkApplied()).toBe(true)
    cleanup()

    stubSystemPrefersDark(false)
    renderTheme()
    expect(isDarkApplied()).toBe(false)
  })
})
