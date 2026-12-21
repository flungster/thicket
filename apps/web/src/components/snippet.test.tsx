import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { Snippet } from './snippet'

afterEach(cleanup)

describe('Snippet', () => {
  it('renders marked words as <mark> elements', () => {
    render(<Snippet text="the <mark>quokka</mark> is round" />)
    const marks = screen.getByTestId('search-snippet').querySelectorAll('mark')
    expect(marks).toHaveLength(1)
    expect(marks[0]?.textContent).toBe('quokka')
    expect(screen.getByTestId('search-snippet').textContent).toBe('the quokka is round')
  })

  it('decodes the server entities so escaped HTML shows as literal text', () => {
    // The API escapes everything except <mark> (specs/api.md §2.6); the
    // entities must be decoded once, never rendered doubled or as
    // elements.
    render(<Snippet text={'&lt;b&gt;bold&lt;/b&gt; &amp; <mark>loud</mark>'} />)
    const snippet = screen.getByTestId('search-snippet')
    expect(snippet.textContent).toBe('<b>bold</b> & loud')
    expect(snippet.querySelector('b')).toBeNull()
    expect(snippet.querySelectorAll('mark')).toHaveLength(1)
  })

  it('handles multiple and unbalanced marks', () => {
    render(<Snippet text="<mark>a</mark> b <mark>c" />)
    const marks = screen.getByTestId('search-snippet').querySelectorAll('mark')
    expect(Array.from(marks, (m) => m.textContent)).toEqual(['a', 'c'])
  })
})
