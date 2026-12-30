import { describe, expect, it } from 'vitest'
import type { components } from '../../api/schema'
import {
  PAGE_ACTIONS,
  PAGE_MENU,
  resolveMenu,
  type PageActionOps,
  type PageActionTarget,
} from './registry'

type PageSummary = components['schemas']['PageSummary']

const ops: PageActionOps = {
  notify: () => {},
  createSubpage: () => {},
  startRename: () => {},
  openMove: () => {},
  toggleFavorite: () => {},
  turnIntoCollection: () => {},
  turnBackIntoPage: () => {},
  openExport: () => {},
  openImport: () => {},
  deletePage: () => {},
}

function page(overrides: Partial<PageSummary> = {}): PageSummary {
  return {
    id: 'p1',
    spaceId: 's1',
    parentId: null,
    title: 'Page',
    icon: null,
    hasChildren: false,
    isCollection: false,
    updatedAt: '2026-01-01T00:00:00Z',
    ...overrides,
  }
}

function target(overrides: Partial<PageActionTarget> = {}): PageActionTarget {
  return { page: page(), canEdit: true, isFavorite: false, ops, ...overrides }
}

function idsOf(list: Parameters<typeof resolveMenu>[0], t: PageActionTarget): string[] {
  return resolveMenu(list, t)
    .filter((entry) => entry.kind === 'action')
    .map((entry) => (entry as { action: { id: string } }).action.id)
}

describe('PAGE_ACTIONS', () => {
  it('gives every action an id, label, icon and edits flag', () => {
    for (const action of Object.values(PAGE_ACTIONS)) {
      expect(action.id).toBeTruthy()
      expect(action.label).toBeTruthy()
      expect(action.icon).toBeTruthy()
      expect(typeof action.edits).toBe('boolean')
      expect(typeof action.available(target())).toBe('boolean')
    }
  })

  it('marks the destructive actions', () => {
    expect(PAGE_ACTIONS['page.delete'].danger).toBe(true)
    expect(PAGE_ACTIONS['page.rename'].danger).toBeFalsy()
  })
})

describe('PAGE_MENU', () => {
  it('lists the FE§8.3 Page items in order, without Duplicate', () => {
    expect(PAGE_MENU).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      '-',
      'page.add-subpage',
      'page.rename',
      'page.move',
      'page.add-favorite',
      'page.remove-favorite',
      'page.turn-into-collection',
      'page.turn-back-into-page',
      '-',
      'page.export',
      'page.import',
      '-',
      'page.delete',
    ])
    expect(PAGE_MENU).not.toContain('page.duplicate')
  })

  it('only references registered actions', () => {
    for (const id of PAGE_MENU) {
      if (id === '-') continue
      expect(PAGE_ACTIONS[id], id).toBeTruthy()
    }
  })
})

describe('resolveMenu', () => {
  it('shows an editor the whole menu with one conversion and favorite variant', () => {
    expect(idsOf(PAGE_MENU, target())).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      'page.add-subpage',
      'page.rename',
      'page.move',
      'page.add-favorite',
      'page.turn-into-collection',
      'page.export',
      'page.import',
      'page.delete',
    ])
  })

  it('leaves out every edits action for a viewer', () => {
    expect(idsOf(PAGE_MENU, target({ canEdit: false }))).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      'page.add-favorite',
      'page.export',
    ])
  })

  it('picks the collection conversion by page kind', () => {
    const asPage = idsOf(PAGE_MENU, target({ page: page({ isCollection: false }) }))
    const asCollection = idsOf(PAGE_MENU, target({ page: page({ isCollection: true }) }))
    expect(asPage).toContain('page.turn-into-collection')
    expect(asPage).not.toContain('page.turn-back-into-page')
    expect(asCollection).toContain('page.turn-back-into-page')
    expect(asCollection).not.toContain('page.turn-into-collection')
  })

  it('picks the favorite variant by favorite state', () => {
    expect(idsOf(PAGE_MENU, target({ isFavorite: false }))).toContain('page.add-favorite')
    expect(idsOf(PAGE_MENU, target({ isFavorite: true }))).toContain('page.remove-favorite')
    expect(idsOf(PAGE_MENU, target({ isFavorite: true }))).not.toContain('page.add-favorite')
  })

  it('drops separators that end up dangling or doubled', () => {
    // Only read actions survive for a viewer, so the separators around the
    // edit block collapse away.
    const entries = resolveMenu(PAGE_MENU, target({ canEdit: false }))
    expect(entries[0].kind).toBe('action')
    expect(entries[entries.length - 1].kind).toBe('action')
    expect(
      entries.some(
        (entry, i) => entry.kind === 'separator' && entries[i - 1]?.kind === 'separator',
      ),
    ).toBe(false)
  })

  it('returns nothing for a menu whose actions are all unavailable', () => {
    expect(resolveMenu(['page.delete', '-', 'page.import'], target({ canEdit: false }))).toEqual([])
  })
})
