import { normalizeLinkAddress } from '@thicket/editor'
import {
  ArrowUpRight,
  Copy,
  Download,
  ExternalLink,
  FilePlus,
  FolderInput,
  Globe,
  History,
  Link2,
  Pencil,
  Plus,
  Settings,
  Star,
  StarOff,
  Table,
  Trash2,
  Undo2,
  Upload,
  type LucideIcon,
} from 'lucide-react'
import type { components } from '../../api/schema'
import { copyToClipboard } from '../../lib/clipboard'

type PageSummary = components['schemas']['PageSummary']

/**
 * The app's action registry (specs/frontend.md §8.1). One entry per action;
 * menus are lists of ids and never define their own labels or handlers.
 */

/** A menu list: action ids and '-' separators, in display order (FE§8.3). */
export type MenuList = ReadonlyArray<string | '-'>

/**
 * The host-side operations an action runs through: mutations and dialogs
 * live in React components, so the registry only describes intents.
 */
export interface PageActionOps {
  notify: (title: string, description?: string) => void
  createSubpage: () => void
  startRename: () => void
  duplicatePage: () => void
  openMove: () => void
  toggleFavorite: (favorite: boolean) => void
  turnIntoCollection: () => void
  turnBackIntoPage: () => void
  openExport: () => void
  openImport: () => void
  deletePage: () => void
  openHistory: () => void
  /** Shows the properties panel with an empty row (V1.2-T11). */
  addProperty: () => void
}

/** Everything the Page-menu actions need to know about their target. */
export interface PageActionTarget {
  page: PageSummary
  /** False for viewers: actions with `edits` are left out entirely (FE§8.2). */
  canEdit: boolean
  isFavorite: boolean
  ops: PageActionOps
}

/** One app action (FE§8.1). */
export interface Action<T = PageActionTarget> {
  id: string
  label: string
  icon: LucideIcon
  shortcut?: string
  danger?: boolean
  /** Changes data; users without edit rights never see it. */
  edits: boolean
  available: (target: T) => boolean
  run: (target: T) => void
}

/** The Page actions (FE§8.3), keyed by id. */
export const PAGE_ACTIONS: Record<string, Action> = {
  'page.open-new-tab': {
    id: 'page.open-new-tab',
    label: 'Open in new tab',
    icon: ExternalLink,
    edits: false,
    available: () => true,
    run: (target) => {
      window.open(`/p/${target.page.id}`, '_blank', 'noopener,noreferrer')
    },
  },
  'page.copy-link': {
    id: 'page.copy-link',
    label: 'Copy link',
    icon: Link2,
    edits: false,
    available: () => true,
    run: (target) => {
      const url = `${window.location.origin}/p/${target.page.id}`
      void copyToClipboard(url).then((copied) =>
        target.ops.notify(copied ? 'Link copied' : 'Could not copy the link'),
      )
    },
  },
  'page.add-subpage': {
    id: 'page.add-subpage',
    label: 'Add subpage',
    icon: FilePlus,
    edits: true,
    available: () => true,
    run: (target) => target.ops.createSubpage(),
  },
  'page.rename': {
    id: 'page.rename',
    label: 'Rename',
    icon: Pencil,
    edits: true,
    available: () => true,
    run: (target) => target.ops.startRename(),
  },
  // V1.2-T11: shows the properties panel with an empty row (polish.md story
  // 32). TopBar-only, like History: the tree's Page menu does not list it.
  'page.add-property': {
    id: 'page.add-property',
    label: 'Add property',
    icon: Plus,
    edits: true,
    available: () => true,
    run: (target) => target.ops.addProperty(),
  },
  // FE§8.5: duplicate opens nothing; the copy appears after the original.
  'page.duplicate': {
    id: 'page.duplicate',
    label: 'Duplicate',
    icon: Copy,
    edits: true,
    available: () => true,
    run: (target) => target.ops.duplicatePage(),
  },
  'page.move': {
    id: 'page.move',
    label: 'Move to',
    icon: FolderInput,
    edits: true,
    available: () => true,
    run: (target) => target.ops.openMove(),
  },
  'page.add-favorite': {
    id: 'page.add-favorite',
    label: 'Add to favorites',
    icon: Star,
    // A favorite is the caller's own shortcut, not a change to the page.
    edits: false,
    available: (target) => !target.isFavorite,
    run: (target) => target.ops.toggleFavorite(true),
  },
  'page.remove-favorite': {
    id: 'page.remove-favorite',
    label: 'Remove from favorites',
    icon: StarOff,
    edits: false,
    available: (target) => target.isFavorite,
    run: (target) => target.ops.toggleFavorite(false),
  },
  'page.turn-into-collection': {
    id: 'page.turn-into-collection',
    label: 'Turn into collection',
    icon: Table,
    edits: true,
    available: (target) => !target.page.isCollection,
    run: (target) => target.ops.turnIntoCollection(),
  },
  'page.turn-back-into-page': {
    id: 'page.turn-back-into-page',
    label: 'Turn back into page',
    icon: Undo2,
    edits: true,
    available: (target) => target.page.isCollection,
    run: (target) => target.ops.turnBackIntoPage(),
  },
  'page.export': {
    id: 'page.export',
    label: 'Export',
    icon: Download,
    edits: false,
    available: () => true,
    run: (target) => target.ops.openExport(),
  },
  'page.import': {
    id: 'page.import',
    label: 'Import',
    icon: Upload,
    edits: true,
    available: () => true,
    run: (target) => target.ops.openImport(),
  },
  'page.delete': {
    id: 'page.delete',
    label: 'Delete',
    icon: Trash2,
    danger: true,
    edits: true,
    available: () => true,
    run: (target) => target.ops.deletePage(),
  },
  // Only the TopBar menu lists History (FE§8.3: "The TopBar ⋯ also has
  // History after Move to").
  'page.history': {
    id: 'page.history',
    label: 'History',
    icon: History,
    // FE§5 lists it as ⌘/Ctrl ⇧ H; page-screen binds the key.
    shortcut: 'Mod-Shift-H',
    edits: false,
    available: () => true,
    run: (target) => target.ops.openHistory(),
  },
}

/**
 * The Page menu in FE§8.3 order. The favorite and conversion pairs occupy
 * one slot each: availability picks the variant.
 */
export const PAGE_MENU: MenuList = [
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
]

/**
 * The Favorite and Recent menus of FE§8.3 — one list, opened on a sidebar
 * favorite or recent page row. Every action here is a personal shortcut, so
 * none of them carries `edits`.
 */
export const FAVORITE_RECENT_MENU: MenuList = [
  'page.open-new-tab',
  'page.copy-link',
  '-',
  'page.add-favorite',
  'page.remove-favorite',
]

/**
 * The TopBar Page menu: PAGE_MENU with History after Move to (FE§8.3).
 * Derived from PAGE_MENU so the two never drift.
 */
export const TOPBAR_PAGE_MENU: MenuList = [
  ...PAGE_MENU.slice(0, PAGE_MENU.indexOf('page.move') + 1),
  'page.history',
  'page.add-property',
  ...PAGE_MENU.slice(PAGE_MENU.indexOf('page.move') + 1),
]

// --- Palette (FE§8.5: the current page's actions in ⌘K/⌘P) --------------------

/** The host-side operations the palette's page actions run through. */
export interface PaletteActionOps {
  openMove: () => void
  duplicatePage: (pageId: string) => void
  openExport: () => void
  openHistory: () => void
  openPublish: () => void
}

/** Everything the palette actions need to know about their target. */
export interface PaletteActionTarget {
  pageId: string
  /** False for viewers (FE§8.2): Move and Duplicate are left out then. */
  canEdit: boolean
  /** False while the share state loads or errored (the TopBar's gate). */
  canPublish: boolean
  ops: PaletteActionOps
}

/** The palette's current-page actions, keyed by id (FE§8.5). */
export const PALETTE_ACTIONS: Record<string, Action<PaletteActionTarget>> = {
  'palette.move': {
    id: 'palette.move',
    label: 'Move to',
    icon: FolderInput,
    edits: true,
    available: () => true,
    run: (target) => target.ops.openMove(),
  },
  'palette.duplicate': {
    id: 'palette.duplicate',
    label: 'Duplicate',
    icon: Copy,
    edits: true,
    available: () => true,
    run: (target) => target.ops.duplicatePage(target.pageId),
  },
  'palette.export': {
    id: 'palette.export',
    label: 'Export',
    icon: Download,
    edits: false,
    available: () => true,
    run: (target) => target.ops.openExport(),
  },
  'palette.history': {
    id: 'palette.history',
    label: 'History',
    icon: History,
    edits: false,
    available: () => true,
    run: (target) => target.ops.openHistory(),
  },
  'palette.publish': {
    id: 'palette.publish',
    label: 'Publish',
    icon: Globe,
    edits: false,
    available: (target) => target.canPublish,
    run: (target) => target.ops.openPublish(),
  },
}

/** The palette's page actions in FE§8.5 order, flat (no separators). */
export const PALETTE_MENU: MenuList = [
  'palette.move',
  'palette.duplicate',
  'palette.export',
  'palette.history',
  'palette.publish',
]

// --- Link (FE§8.3 Link) ------------------------------------------------------

/** The host-side operations the Link-menu actions run through (FE§8.1). */
export interface LinkActionOps {
  notify: (title: string, description?: string) => void
  editLink: () => void
  removeLink: () => void
}

/** Everything the Link-menu actions need to know about their target. */
export interface LinkActionTarget {
  href: string
  /** False for viewers (FE§8.2): Edit and Remove are left out then. */
  canEdit: boolean
  ops: LinkActionOps
}

/** The Link actions, keyed by id (FE§8.3: Open link, Edit link, Copy link, Remove link). */
export const LINK_ACTIONS: Record<string, Action<LinkActionTarget>> = {
  'link.open': {
    id: 'link.open',
    label: 'Open link',
    icon: ExternalLink,
    edits: false,
    // FE§8.4: left out for an address the link dialog would reject.
    available: (target) => normalizeLinkAddress(target.href) !== null,
    run: (target) => window.open(target.href, '_blank', 'noopener,noreferrer'),
  },
  'link.edit': {
    id: 'link.edit',
    label: 'Edit link',
    icon: Pencil,
    edits: true,
    available: () => true,
    run: (target) => target.ops.editLink(),
  },
  'link.copy': {
    id: 'link.copy',
    label: 'Copy link',
    icon: Copy,
    edits: false,
    available: () => true,
    run: (target) => {
      // Modern API with an execCommand fallback for plain-HTTP instances (R5-F25).
      void copyToClipboard(target.href).then((copied) => {
        if (!copied) target.ops.notify('Could not copy the link')
      })
    },
  },
  'link.remove': {
    id: 'link.remove',
    label: 'Remove link',
    icon: Trash2,
    edits: true,
    available: () => true,
    run: (target) => target.ops.removeLink(),
  },
}

/** The Link menu in FE§8.3 order; it has no separators (FE§8.3). */
export const LINK_MENU: MenuList = ['link.open', 'link.edit', 'link.copy', 'link.remove']

// --- Image (FE§8.3 Image) ----------------------------------------------------

/** The host-side operations the Image-menu actions run through (FE§8.1). */
export interface ImageActionOps {
  notify: (title: string, description?: string) => void
  downloadImage: () => void
  removeImage: () => void
}

/** Everything the Image-menu actions need to know about their target. */
export interface ImageActionTarget {
  src: string
  /** False for viewers (FE§8.2): Remove image is left out then. */
  canEdit: boolean
  ops: ImageActionOps
}

/** The Image actions, keyed by id (FE§8.3: Open image, Download image, Copy link — Remove image). */
export const IMAGE_ACTIONS: Record<string, Action<ImageActionTarget>> = {
  'image.open': {
    id: 'image.open',
    label: 'Open image',
    icon: ExternalLink,
    edits: false,
    // FE§8.4: left out for a src the link dialog would reject.
    available: (target) => normalizeLinkAddress(target.src) !== null,
    run: (target) => window.open(target.src, '_blank', 'noopener,noreferrer'),
  },
  'image.download': {
    id: 'image.download',
    label: 'Download image',
    icon: Download,
    edits: false,
    available: () => true,
    run: (target) => target.ops.downloadImage(),
  },
  'image.copy': {
    id: 'image.copy',
    label: 'Copy link',
    icon: Copy,
    edits: false,
    available: () => true,
    run: (target) => {
      let absolute = target.src
      try {
        absolute = new URL(target.src, window.location.origin).href
      } catch {
        // A src new URL cannot parse: copy it as it is.
      }
      // Modern API with an execCommand fallback for plain-HTTP instances (R5-F25).
      void copyToClipboard(absolute).then((copied) => {
        if (!copied) target.ops.notify('Could not copy the image link')
      })
    },
  },
  'image.remove': {
    id: 'image.remove',
    label: 'Remove image',
    icon: Trash2,
    edits: true,
    available: () => true,
    run: (target) => target.ops.removeImage(),
  },
}

/** The Image menu in FE§8.3 order, with a separator before Remove image. */
export const IMAGE_MENU: MenuList = [
  'image.open',
  'image.download',
  'image.copy',
  '-',
  'image.remove',
]

// --- Collection rows (FE§8.3 Row) -------------------------------------------

/** The host-side operations the Row-menu actions run through. */
export interface RowActionOps {
  notify: (title: string, description?: string) => void
  open: () => void
  duplicateRow: () => void
  deleteRow: () => void
}

/** Everything the Row-menu actions need to know about their target. */
export interface RowActionTarget {
  /** The grid renders full rows; the menu only needs identity and title. */
  row: Pick<components['schemas']['CollectionRow'], 'id' | 'title'>
  /** False for viewers: actions with `edits` are left out entirely (FE§8.2). */
  canEdit: boolean
  ops: RowActionOps
}

/** The Row actions, keyed by id. */
export const ROW_ACTIONS: Record<string, Action<RowActionTarget>> = {
  'row.open': {
    id: 'row.open',
    label: 'Open',
    icon: ArrowUpRight,
    edits: false,
    available: () => true,
    run: (target) => target.ops.open(),
  },
  'row.open-new-tab': {
    id: 'row.open-new-tab',
    label: 'Open in new tab',
    icon: ExternalLink,
    edits: false,
    available: () => true,
    run: (target) => {
      window.open(`/p/${target.row.id}`, '_blank', 'noopener,noreferrer')
    },
  },
  'row.copy-link': {
    id: 'row.copy-link',
    label: 'Copy link',
    icon: Link2,
    edits: false,
    available: () => true,
    run: (target) => {
      const url = `${window.location.origin}/p/${target.row.id}`
      void copyToClipboard(url).then((copied) =>
        target.ops.notify(copied ? 'Link copied' : 'Could not copy the link'),
      )
    },
  },
  // FE§8.3 Row: Duplicate before Delete; a row is a page, so it takes the
  // page's duplicate endpoint.
  'row.duplicate': {
    id: 'row.duplicate',
    label: 'Duplicate',
    icon: Copy,
    edits: true,
    available: () => true,
    run: (target) => target.ops.duplicateRow(),
  },
  'row.delete': {
    id: 'row.delete',
    label: 'Delete',
    icon: Trash2,
    danger: true,
    edits: true,
    available: () => true,
    run: (target) => target.ops.deleteRow(),
  },
}

/** The Row menu in FE§8.3 order. */
export const ROW_MENU: MenuList = [
  'row.open',
  'row.open-new-tab',
  'row.copy-link',
  '-',
  'row.duplicate',
  'row.delete',
]

// --- Collection views (FE§8.3 View tab) --------------------------------------

/** The host-side operations the View-tab actions run through. */
export interface ViewActionOps {
  startRename: () => void
  duplicate: () => void
  delete: () => void
}

/** Everything the View-tab actions need to know about their target. */
export interface ViewActionTarget {
  /** True when the collection has a single view (FE§8.3: no Delete then). */
  isLast: boolean
  /** False for viewers: actions with `edits` are left out entirely (FE§8.2). */
  canEdit: boolean
  ops: ViewActionOps
}

/** The View-tab actions, keyed by id. */
export const VIEW_ACTIONS: Record<string, Action<ViewActionTarget>> = {
  'view.rename': {
    id: 'view.rename',
    label: 'Rename',
    icon: Pencil,
    edits: true,
    available: () => true,
    run: (target) => target.ops.startRename(),
  },
  'view.duplicate': {
    id: 'view.duplicate',
    label: 'Duplicate',
    icon: Copy,
    edits: true,
    available: () => true,
    run: (target) => target.ops.duplicate(),
  },
  'view.delete': {
    id: 'view.delete',
    label: 'Delete',
    icon: Trash2,
    danger: true,
    edits: true,
    // The server refuses to delete the last view; the menu leaves it out (FE§8.3).
    available: (target) => !target.isLast,
    run: (target) => target.ops.delete(),
  },
}

/** The View tab menu in FE§8.3 order. */
export const VIEW_MENU: MenuList = ['view.rename', 'view.duplicate', '-', 'view.delete']

/** What resolveMenu returns: a ready-to-render action or a separator. */
export type MenuEntry<T = Action> = { kind: 'action'; action: T } | { kind: 'separator' }

/**
 * Turns a menu list into the entries a target may actually see (FE§8.2):
 * unavailable actions and edit actions of view-less users are left out, and
 * separators that end up dangling or doubled are dropped. An empty list means
 * the menu must not open and its trigger button stays hidden.
 */
export function resolveMenu<T extends { canEdit: boolean }>(
  list: MenuList,
  target: T,
  actions: Record<string, Action<T>>,
): MenuEntry<Action<T>>[] {
  const entries: MenuEntry<Action<T>>[] = []
  for (const id of list) {
    if (id === '-') {
      entries.push({ kind: 'separator' })
      continue
    }
    const action = actions[id]
    if (!action) continue
    if (action.edits && !target.canEdit) continue
    if (!action.available(target)) continue
    entries.push({ kind: 'action', action })
  }
  return entries.filter(
    (entry, index) =>
      entry.kind === 'action' ||
      (entries[index - 1]?.kind === 'action' && entries[index + 1]?.kind === 'action'),
  )
}

// --- Space (FE§8.3 Space) ---------------------------------------------------

/** The host-side operations the Space-menu actions run through. */
export interface SpaceActionOps {
  notify: (title: string, description?: string) => void
  createPage: () => void
  createCollection: () => void
  openExport: () => void
  openImport: () => void
  openSettings: () => void
}

/** Everything the Space-menu actions need to know about their target. */
export interface SpaceActionTarget {
  space: components['schemas']['Space']
  /** False for viewers without the admin override (useCanEdit). */
  canEdit: boolean
  /** The space owner and admins manage the space (API§2.3). */
  canManage: boolean
  ops: SpaceActionOps
}

/** The Space actions, keyed by id. */
export const SPACE_ACTIONS: Record<string, Action<SpaceActionTarget>> = {
  'space.new-page': {
    id: 'space.new-page',
    label: 'New page',
    icon: FilePlus,
    edits: true,
    available: () => true,
    run: (target) => target.ops.createPage(),
  },
  'space.new-collection': {
    id: 'space.new-collection',
    label: 'New collection',
    icon: Table,
    edits: true,
    available: () => true,
    run: (target) => target.ops.createCollection(),
  },
  'space.export': {
    id: 'space.export',
    label: 'Export',
    icon: Download,
    edits: false,
    available: () => true,
    run: (target) => target.ops.openExport(),
  },
  'space.import': {
    id: 'space.import',
    label: 'Import',
    icon: Upload,
    edits: true,
    available: () => true,
    run: (target) => target.ops.openImport(),
  },
  'space.settings': {
    id: 'space.settings',
    label: 'Settings',
    icon: Settings,
    edits: false,
    available: (target) => target.canManage,
    run: (target) => target.ops.openSettings(),
  },
}

/** The Space menu in FE§8.3 order. */
export const SPACE_MENU: MenuList = [
  'space.new-page',
  'space.new-collection',
  '-',
  'space.export',
  'space.import',
  '-',
  'space.settings',
]
