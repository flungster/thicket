import { afterEach, describe, expect, it, vi } from 'vitest'

// R5-F25: navigator.clipboard is only exposed on secure origins (https or
// localhost). On a plain-HTTP homelab instance it is undefined, so the copy
// buttons need an execCommand fallback.

import { copyToClipboard } from './clipboard'

/** Sets (or removes) navigator.clipboard like the browser does per origin. */
function setClipboard(value?: unknown) {
  Object.defineProperty(window.navigator, 'clipboard', { value, configurable: true })
}

function setExecCommand(impl: () => boolean) {
  Object.defineProperty(document, 'execCommand', { value: impl, configurable: true })
}

afterEach(() => {
  // jsdom exposes no clipboard by default; leave it absent between tests.
  setClipboard(undefined)
})

describe('copyToClipboard', () => {
  it('uses navigator.clipboard when available (secure origin)', async () => {
    const writeText = vi.fn(async (_text: string) => {})
    setClipboard({ writeText })

    await expect(copyToClipboard('https://example.com/share/tok')).resolves.toBe(true)
    expect(writeText).toHaveBeenCalledWith('https://example.com/share/tok')
  })

  it('falls back to execCommand when the clipboard API is missing (insecure origin)', async () => {
    setClipboard(undefined) // plain HTTP: the API is not exposed
    const execCommand = vi.fn(() => true)
    setExecCommand(execCommand)

    await expect(copyToClipboard('https://example.com/invite/tok')).resolves.toBe(true)
    expect(execCommand).toHaveBeenCalledWith('copy')

    // The temporary field is cleaned up.
    expect(document.querySelector('textarea')).toBeNull()
  })

  it('reports failure when both paths fail', async () => {
    setClipboard({ writeText: vi.fn(async () => Promise.reject(new Error('denied'))) })
    setExecCommand(() => false)

    await expect(copyToClipboard('link')).resolves.toBe(false)
  })
})
