import { describe, expect, it, beforeEach } from 'vitest'
import { loadExpanded, saveExpanded, onTreeKeyDown } from './tree'
import type React from 'react'

describe('tree expansion state', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('round-trips the expanded set', () => {
    saveExpanded(new Set(['a', 'b']))
    expect(loadExpanded()).toEqual(new Set(['a', 'b']))
  })

  it('is empty without stored state', () => {
    expect(loadExpanded()).toEqual(new Set())
  })

  it('survives corrupt storage', () => {
    window.localStorage.setItem('thicket.tree.expanded', 'not json')
    expect(loadExpanded()).toEqual(new Set())
  })
})

/** Presses a key on a row through the tree's keydown handler (FE§7). */
function press(row: HTMLElement, key: string): void {
  onTreeKeyDown({
    currentTarget: row,
    key,
    preventDefault: () => {},
  } as unknown as React.KeyboardEvent)
}

/**
 * A visible tree like the renderer produces for an expanded node "a" with
 * children a1, a2 and a sibling b: collapsed groups are not in the DOM.
 */
function buildTree(): Record<string, HTMLElement> {
  document.body.innerHTML = `
    <ul role="tree">
      <li role="none">
        <div role="treeitem" tabindex="-1" data-page-id="a" aria-expanded="true">
          <button aria-label="Collapse">▾</button>
        </div>
        <ul role="group">
          <li role="none"><div role="treeitem" tabindex="-1" data-page-id="a1"></div></li>
          <li role="none"><div role="treeitem" tabindex="-1" data-page-id="a2"></div></li>
        </ul>
      </li>
      <li role="none"><div role="treeitem" tabindex="-1" data-page-id="b"></div></li>
    </ul>`
  const row = (id: string) => document.querySelector<HTMLElement>(`[data-page-id="${id}"]`)!
  return { a: row('a'), a1: row('a1'), a2: row('a2'), b: row('b') }
}

describe('tree keyboard navigation (FE§7)', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
  })

  it('moves down and up through the visible rows', () => {
    const rows = buildTree()
    press(rows.a, 'ArrowDown')
    expect(document.activeElement).toBe(rows.a1)
    press(rows.a1, 'ArrowDown')
    expect(document.activeElement).toBe(rows.a2)
    press(rows.a2, 'ArrowUp')
    expect(document.activeElement).toBe(rows.a1)
  })

  it('ArrowLeft on a collapsed child focuses its parent row', () => {
    const rows = buildTree()
    rows.a1.focus()
    press(rows.a1, 'ArrowLeft')
    expect(document.activeElement).toBe(rows.a)
  })

  it('ArrowLeft on an expanded row collapses it', () => {
    const rows = buildTree()
    let clicked = false
    rows.a.querySelector('button')!.addEventListener('click', () => {
      clicked = true
    })
    press(rows.a, 'ArrowLeft')
    expect(clicked).toBe(true)
  })

  it('ArrowRight on a collapsed row expands it', () => {
    document.body.innerHTML = `
      <ul role="tree">
        <li role="none">
          <div role="treeitem" tabindex="-1" data-page-id="c" aria-expanded="false">
            <button aria-label="Expand">▸</button>
          </div>
        </li>
      </ul>`
    const c = document.querySelector<HTMLElement>('[data-page-id="c"]')!
    let clicked = false
    c.querySelector('button')!.addEventListener('click', () => {
      clicked = true
    })
    press(c, 'ArrowRight')
    expect(clicked).toBe(true)
  })

  it('Home and End jump to the first and last visible row', () => {
    const rows = buildTree()
    press(rows.a2, 'End')
    expect(document.activeElement).toBe(rows.b)
    press(rows.b, 'Home')
    expect(document.activeElement).toBe(rows.a)
  })
})
