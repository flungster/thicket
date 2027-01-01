import { describe, expect, it, vi } from 'vitest'
import type { components } from '../../api/schema'
import {
  FAVORITE_RECENT_MENU,
  PAGE_ACTIONS,
  PAGE_MENU,
  ROW_ACTIONS,
  ROW_MENU,
  TOPBAR_PAGE_MENU,
  VIEW_ACTIONS,
  VIEW_MENU,
  SPACE_ACTIONS,
  SPACE_MENU,
  IMAGE_ACTIONS,
  IMAGE_MENU,
  LINK_ACTIONS,
  LINK_MENU,
  PALETTE_ACTIONS,
  PALETTE_MENU,
  resolveMenu,
  type ImageActionOps,
  type ImageActionTarget,
  type LinkActionOps,
  type LinkActionTarget,
  type PaletteActionOps,
  type PaletteActionTarget,
  type PageActionOps,
  type PageActionTarget,
  type RowActionOps,
  type RowActionTarget,
  type SpaceActionOps,
  type SpaceActionTarget,
  type ViewActionOps,
  type ViewActionTarget,
} from './registry'

type PageSummary = components['schemas']['PageSummary']
type Space = components['schemas']['Space']

const ops: PageActionOps = {
  notify: () => {},
  createSubpage: () => {},
  startRename: () => {},
  duplicatePage: () => {},
  openMove: () => {},
  toggleFavorite: () => {},
  turnIntoCollection: () => {},
  turnBackIntoPage: () => {},
  openExport: () => {},
  openImport: () => {},
  deletePage: () => {},
  openHistory: () => {},
  addProperty: () => {},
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
  return resolveMenu(list, t, PAGE_ACTIONS)
    .filter((entry) => entry.kind === 'action')
    .map((entry) => (entry as { action: { id: string } }).action.id)
}

const spaceOps: SpaceActionOps = {
  notify: () => {},
  createPage: () => {},
  createCollection: () => {},
  openExport: () => {},
  openImport: () => {},
  openSettings: () => {},
}

function spaceTarget(overrides: Partial<SpaceActionTarget> = {}): SpaceActionTarget {
  const space: Space = {
    id: 'sp1',
    slug: 'sp1',
    name: 'Space',
    visibility: 'PRIVATE',
    myRole: 'OWNER',
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  }
  return { space, canEdit: true, canManage: true, ops: spaceOps, ...overrides }
}

function spaceIdsOf(t: SpaceActionTarget): string[] {
  return resolveMenu(SPACE_MENU, t, SPACE_ACTIONS)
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
  it('lists the FE§8.3 Page items in order', () => {
    expect(PAGE_MENU).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      '-',
      'page.add-subpage',
      'page.rename',
      'page.duplicate',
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
      'page.duplicate',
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
    const entries = resolveMenu(PAGE_MENU, target({ canEdit: false }), PAGE_ACTIONS)
    expect(entries[0].kind).toBe('action')
    expect(entries[entries.length - 1].kind).toBe('action')
    expect(
      entries.some(
        (entry, i) => entry.kind === 'separator' && entries[i - 1]?.kind === 'separator',
      ),
    ).toBe(false)
  })

  it('returns nothing for a menu whose actions are all unavailable', () => {
    expect(
      resolveMenu(['page.delete', '-', 'page.import'], target({ canEdit: false }), PAGE_ACTIONS),
    ).toEqual([])
  })
})

describe('SPACE_MENU', () => {
  it('lists the FE§8.3 Space items in order', () => {
    expect(SPACE_MENU).toEqual([
      'space.new-page',
      'space.new-collection',
      '-',
      'space.export',
      'space.import',
      '-',
      'space.settings',
    ])
    for (const id of SPACE_MENU) {
      if (id === '-') continue
      expect(SPACE_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('shows the owner the whole menu', () => {
    expect(spaceIdsOf(spaceTarget())).toEqual([
      'space.new-page',
      'space.new-collection',
      'space.export',
      'space.import',
      'space.settings',
    ])
  })

  it('leaves out the edits actions for a viewer', () => {
    expect(spaceIdsOf(spaceTarget({ canEdit: false, canManage: false }))).toEqual(['space.export'])
  })

  it('leaves out Settings for a plain editor', () => {
    expect(spaceIdsOf(spaceTarget({ canManage: false }))).not.toContain('space.settings')
  })

  it('collapses separators when the menu shrinks to one item', () => {
    const entries = resolveMenu(
      SPACE_MENU,
      spaceTarget({ canEdit: false, canManage: false }),
      SPACE_ACTIONS,
    )
    expect(entries).toEqual([{ kind: 'action', action: SPACE_ACTIONS['space.export'] }])
  })
})

describe('FAVORITE_RECENT_MENU', () => {
  it('lists the FE§8.3 Favorite/Recent items in order', () => {
    expect(FAVORITE_RECENT_MENU).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      '-',
      'page.add-favorite',
      'page.remove-favorite',
    ])
    for (const id of FAVORITE_RECENT_MENU) {
      if (id === '-') continue
      expect(PAGE_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('offers the favorite variant the page is not in yet', () => {
    expect(idsOf(FAVORITE_RECENT_MENU, target({ isFavorite: false }))).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      'page.add-favorite',
    ])
    expect(idsOf(FAVORITE_RECENT_MENU, target({ isFavorite: true }))).toEqual([
      'page.open-new-tab',
      'page.copy-link',
      'page.remove-favorite',
    ])
  })

  it('shows the same menu to everyone: favorites are personal shortcuts', () => {
    // No action carries `edits`, so a viewer's menu is unchanged.
    expect(idsOf(FAVORITE_RECENT_MENU, target({ canEdit: false }))).toEqual(
      idsOf(FAVORITE_RECENT_MENU, target({ canEdit: true })),
    )
  })
})

describe('TOPBAR_PAGE_MENU', () => {
  it('is PAGE_MENU with History and Add property after Move to, and the Page menu has neither', () => {
    expect(PAGE_MENU).not.toContain('page.history')
    expect(PAGE_MENU).not.toContain('page.add-property')
    const moveAt = TOPBAR_PAGE_MENU.indexOf('page.history') - 1
    expect(TOPBAR_PAGE_MENU[moveAt]).toBe('page.move')
    expect(TOPBAR_PAGE_MENU.indexOf('page.add-property')).toBe(
      TOPBAR_PAGE_MENU.indexOf('page.history') + 1,
    )
    expect(
      TOPBAR_PAGE_MENU.filter((id) => id !== 'page.history' && id !== 'page.add-property'),
    ).toEqual([...PAGE_MENU])
    expect(PAGE_ACTIONS['page.history']?.label).toBe('History')
    expect(PAGE_ACTIONS['page.add-property']?.label).toBe('Add property')
    expect(PAGE_ACTIONS['page.add-property']?.edits).toBe(true)
    // Editors see it, readers do not (FE§8.2).
    expect(idsOf(TOPBAR_PAGE_MENU, target())).toContain('page.add-property')
    expect(idsOf(TOPBAR_PAGE_MENU, target({ canEdit: false }))).not.toContain('page.add-property')
  })

  it('Add property asks the ops to show the panel', () => {
    const addProperty = vi.fn()
    PAGE_ACTIONS['page.add-property']?.run(target({ ops: { ...ops, addProperty } }))
    expect(addProperty).toHaveBeenCalled()
  })
})

describe('ROW_MENU', () => {
  const rowOps: RowActionOps = {
    notify: () => {},
    open: () => {},
    duplicateRow: () => {},
    deleteRow: () => {},
  }
  const rowTarget = (overrides: Partial<RowActionTarget> = {}): RowActionTarget => ({
    row: { id: 'r1', title: 'Row' },
    canEdit: true,
    ops: rowOps,
    ...overrides,
  })
  const rowIdsOf = (t: RowActionTarget) =>
    resolveMenu(ROW_MENU, t, ROW_ACTIONS)
      .filter((entry) => entry.kind === 'action')
      .map((entry) => (entry as { action: { id: string } }).action.id)

  it('lists the FE§8.3 Row items in order', () => {
    expect(ROW_MENU).toEqual([
      'row.open',
      'row.open-new-tab',
      'row.copy-link',
      '-',
      'row.duplicate',
      'row.delete',
    ])
    for (const id of ROW_MENU) {
      if (id === '-') continue
      expect(ROW_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('leaves out Delete for a viewer and keeps the read actions', () => {
    expect(rowIdsOf(rowTarget({ canEdit: false }))).toEqual([
      'row.open',
      'row.open-new-tab',
      'row.copy-link',
    ])
  })

  it('collapses the separator when Delete is the only thing removed', () => {
    const entries = resolveMenu(ROW_MENU, rowTarget({ canEdit: false }), ROW_ACTIONS)
    expect(entries.at(-1)?.kind).toBe('action')
    expect(
      entries.some(
        (entry, i) => entry.kind === 'separator' && entries[i - 1]?.kind === 'separator',
      ),
    ).toBe(false)
  })
})

describe('VIEW_MENU', () => {
  const viewOps: ViewActionOps = {
    startRename: () => {},
    duplicate: () => {},
    delete: () => {},
  }
  const viewTarget = (overrides: Partial<ViewActionTarget> = {}): ViewActionTarget => ({
    isLast: false,
    canEdit: true,
    ops: viewOps,
    ...overrides,
  })
  const viewIdsOf = (t: ViewActionTarget) =>
    resolveMenu(VIEW_MENU, t, VIEW_ACTIONS)
      .filter((entry) => entry.kind === 'action')
      .map((entry) => (entry as { action: { id: string } }).action.id)

  it('lists the FE§8.3 View tab items in order', () => {
    expect(VIEW_MENU).toEqual(['view.rename', 'view.duplicate', '-', 'view.delete'])
    for (const id of VIEW_MENU) {
      if (id === '-') continue
      expect(VIEW_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('leaves out Delete on the last view (FE§8.3)', () => {
    expect(viewIdsOf(viewTarget({ isLast: true }))).toEqual(['view.rename', 'view.duplicate'])
    const entries = resolveMenu(VIEW_MENU, viewTarget({ isLast: true }), VIEW_ACTIONS)
    expect(entries.at(-1)?.kind).toBe('action') // no dangling separator.
  })

  it('empties the menu for a viewer, which hides the ⋯ (FE§8.2)', () => {
    expect(resolveMenu(VIEW_MENU, viewTarget({ canEdit: false }), VIEW_ACTIONS)).toEqual([])
  })
})

describe('LINK_MENU', () => {
  const linkOps: LinkActionOps = { notify: () => {}, editLink: () => {}, removeLink: () => {} }
  const linkTarget = (overrides: Partial<LinkActionTarget> = {}): LinkActionTarget => ({
    href: 'https://example.com',
    canEdit: true,
    ops: linkOps,
    ...overrides,
  })
  const linkIdsOf = (t: LinkActionTarget) =>
    resolveMenu(LINK_MENU, t, LINK_ACTIONS)
      .filter((entry) => entry.kind === 'action')
      .map((entry) => (entry as { action: { id: string } }).action.id)

  it('lists the FE§8.3 Link items in order', () => {
    expect(LINK_MENU).toEqual(['link.open', 'link.edit', 'link.copy', 'link.remove'])
    for (const id of LINK_MENU) {
      if (id === '-') continue
      expect(LINK_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('shows the whole menu to an editor with a valid address', () => {
    expect(linkIdsOf(linkTarget())).toEqual(['link.open', 'link.edit', 'link.copy', 'link.remove'])
  })

  it('leaves out Edit and Remove for a viewer (R9-F08)', () => {
    expect(linkIdsOf(linkTarget({ canEdit: false }))).toEqual(['link.open', 'link.copy'])
  })

  it('leaves out Open link for an address the dialog would reject (FE§8.4)', () => {
    expect(linkIdsOf(linkTarget({ href: 'javascript:alert(1)' }))).toEqual([
      'link.edit',
      'link.copy',
      'link.remove',
    ])
    expect(linkIdsOf(linkTarget({ href: 'javascript:alert(1)', canEdit: false }))).toEqual([
      'link.copy',
    ])
  })

  it('opens and copies through the href, notifying only on copy failure', async () => {
    const open = vi.spyOn(window, 'open').mockImplementation(() => null)
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true })
    Object.defineProperty(document, 'execCommand', { value: () => false, configurable: true })
    const notify = vi.fn()
    const target = linkTarget({ ops: { ...linkOps, notify } })

    LINK_ACTIONS['link.open'].run(target)
    expect(open).toHaveBeenCalledWith('https://example.com', '_blank', 'noopener,noreferrer')

    LINK_ACTIONS['link.copy'].run(target)
    await vi.waitFor(() => expect(notify).toHaveBeenCalledWith('Could not copy the link'))

    open.mockRestore()
  })
})

describe('IMAGE_MENU', () => {
  const imageOps: ImageActionOps = {
    notify: () => {},
    downloadImage: () => {},
    removeImage: () => {},
  }
  const imageTarget = (overrides: Partial<ImageActionTarget> = {}): ImageActionTarget => ({
    src: 'https://example.com/pic.png',
    canEdit: true,
    ops: imageOps,
    ...overrides,
  })
  const imageIdsOf = (t: ImageActionTarget) =>
    resolveMenu(IMAGE_MENU, t, IMAGE_ACTIONS)
      .filter((entry) => entry.kind === 'action')
      .map((entry) => (entry as { action: { id: string } }).action.id)

  it('lists the FE§8.3 Image items in order', () => {
    expect(IMAGE_MENU).toEqual(['image.open', 'image.download', 'image.copy', '-', 'image.remove'])
    for (const id of IMAGE_MENU) {
      if (id === '-') continue
      expect(IMAGE_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('shows the whole menu to an editor with a valid src', () => {
    expect(imageIdsOf(imageTarget())).toEqual([
      'image.open',
      'image.download',
      'image.copy',
      'image.remove',
    ])
  })

  it('leaves out Remove image for a viewer and collapses the separator', () => {
    expect(imageIdsOf(imageTarget({ canEdit: false }))).toEqual([
      'image.open',
      'image.download',
      'image.copy',
    ])
    const entries = resolveMenu(IMAGE_MENU, imageTarget({ canEdit: false }), IMAGE_ACTIONS)
    expect(entries.at(-1)?.kind).toBe('action') // no dangling separator.
  })

  it('leaves out Open image for a src the dialog would reject', () => {
    expect(imageIdsOf(imageTarget({ src: 'data:text/html,x' }))).toEqual([
      'image.download',
      'image.copy',
      'image.remove',
    ])
  })

  it('copies an absolute URL and notifies only on failure', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const notify = vi.fn()

    IMAGE_ACTIONS['image.copy'].run(imageTarget({ src: 'pic.png', ops: { ...imageOps, notify } }))
    await vi.waitFor(() =>
      expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/pic.png`),
    )
    expect(notify).not.toHaveBeenCalled()

    const open = vi.spyOn(window, 'open').mockImplementation(() => null)
    IMAGE_ACTIONS['image.open'].run(imageTarget())
    expect(open).toHaveBeenCalledWith(
      'https://example.com/pic.png',
      '_blank',
      'noopener,noreferrer',
    )
    open.mockRestore()

    const download = vi.fn()
    IMAGE_ACTIONS['image.download'].run(
      imageTarget({ ops: { ...imageOps, downloadImage: download } }),
    )
    expect(download).toHaveBeenCalledTimes(1)

    const remove = vi.fn()
    IMAGE_ACTIONS['image.remove'].run(imageTarget({ ops: { ...imageOps, removeImage: remove } }))
    expect(remove).toHaveBeenCalledTimes(1)
  })
})

describe('PALETTE_MENU', () => {
  const paletteOps: PaletteActionOps = {
    openMove: () => {},
    duplicatePage: () => {},
    openExport: () => {},
    openHistory: () => {},
    openPublish: () => {},
  }
  const paletteTarget = (overrides: Partial<PaletteActionTarget> = {}): PaletteActionTarget => ({
    pageId: 'p1',
    canEdit: true,
    canPublish: true,
    ops: paletteOps,
    ...overrides,
  })
  const paletteIdsOf = (t: PaletteActionTarget) =>
    resolveMenu(PALETTE_MENU, t, PALETTE_ACTIONS)
      .filter((entry) => entry.kind === 'action')
      .map((entry) => (entry as { action: { id: string } }).action.id)

  it('lists the FE§8.5 palette items in order', () => {
    expect(PALETTE_MENU).toEqual([
      'palette.move',
      'palette.duplicate',
      'palette.export',
      'palette.history',
      'palette.publish',
    ])
    for (const id of PALETTE_MENU) {
      if (id === '-') continue
      expect(PALETTE_ACTIONS[id], id).toBeTruthy()
    }
  })

  it('shows all five to an editor with a publishable page', () => {
    expect(paletteIdsOf(paletteTarget())).toEqual([
      'palette.move',
      'palette.duplicate',
      'palette.export',
      'palette.history',
      'palette.publish',
    ])
  })

  it('leaves out the edit actions for a viewer but keeps Publish', () => {
    expect(paletteIdsOf(paletteTarget({ canEdit: false }))).toEqual([
      'palette.export',
      'palette.history',
      'palette.publish',
    ])
  })

  it('leaves out Publish while the share state is loading or errored', () => {
    expect(paletteIdsOf(paletteTarget({ canPublish: false }))).not.toContain('palette.publish')
  })

  it('duplicates through the page id', () => {
    const duplicatePage = vi.fn()
    PALETTE_ACTIONS['palette.duplicate'].run(
      paletteTarget({ ops: { ...paletteOps, duplicatePage } }),
    )
    expect(duplicatePage).toHaveBeenCalledWith('p1')
  })
})
