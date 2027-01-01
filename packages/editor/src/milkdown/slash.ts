/**
 * The M1 slash menu (specs/frontend.md §6): typing "/" opens a filterable
 * block menu; arrow keys move, Enter selects, Escape closes. Selecting an
 * item replaces the "/query" trigger text with the chosen block. A plain
 * ProseMirror plugin so no app code touches Milkdown (ADR-0004).
 */
import { Plugin, PluginKey, TextSelection, type EditorState } from '@milkdown/kit/prose/state'
import {
  Fragment,
  type Node as ProseNode,
  type NodeType,
  type Schema,
} from '@milkdown/kit/prose/model'
import type { EditorView } from '@milkdown/kit/prose/view'
import { blockActions, findType } from './actions'
import { VIEW_NODE } from './view-node'

/** One menu entry; run() returns false when its node type is missing. */
export interface SlashItem {
  id: string
  title: string
  keywords: string[]
  run: (view: EditorView) => boolean
  /** False when `run` would decline, so the menu leaves the item out. Items
   * without it can always run. */
  canRun?: (state: EditorState) => boolean
}

export interface SlashOptions {
  /** Backs the Image/File item; mirrors ThicketEditorProps.onUploadFile. */
  onUploadFile?: (file: File) => Promise<{ url: string; filename: string; isImage: boolean }>
  /** Backs the Collection view item (M5-T08a): the app's picker resolves to
   * the collection and view to embed, or null when cancelled. */
  onPickCollectionView?: () => Promise<{ collectionId: string; viewId: string } | null>
}

/** Plugin state: menu visibility, current query, highlighted index. */
export interface SlashState {
  open: boolean
  query: string
  selected: number
}

export const slashKey = new PluginKey<SlashState>('thicketSlash')

const CLOSED: SlashState = { open: false, query: '', selected: 0 }

/** Case-insensitive substring filter over title and keywords. */
export function filterSlashItems(items: SlashItem[], query: string): SlashItem[] {
  const q = query.trim().toLowerCase()
  if (!q) return items
  return items.filter(
    (item) =>
      item.title.toLowerCase().includes(q) || item.keywords.some((keyword) => keyword.includes(q)),
  )
}

/** The items the menu offers now: the query's matches that can run once the
 * typed "/query" is removed, so choosing one never just eats it (R9-F44). */
function offeredItems(items: SlashItem[], state: EditorState, query: string): SlashItem[] {
  const detected = detectSlash(state)
  const after = detected ? state.apply(state.tr.delete(detected.from, state.selection.from)) : state
  return filterSlashItems(items, query).filter((item) => item.canRun?.(after) ?? true)
}

/** Whether `command` would run on `state`: it runs on a view that keeps
 * nothing. Only for commands whose one effect is the transaction. */
function runsOn(command: (view: EditorView) => boolean) {
  return (state: EditorState) => command({ state, dispatch: () => {} } as unknown as EditorView)
}

/** Slash-menu keywords per block action id (FE§6 item discovery). */
const SLASH_KEYWORDS: Record<string, string[]> = {
  text: ['paragraph', 'plain'],
  heading1: ['h1', 'title'],
  heading2: ['h2'],
  heading3: ['h3'],
  bulletList: ['unordered', 'ul', 'list'],
  orderedList: ['ordered', 'ol', 'list'],
  taskList: ['todo', 'task', 'checkbox'],
  quote: ['blockquote'],
  callout: ['note', 'tip', 'warning', 'alert', 'aside'],
  toggle: ['details', 'collapse', 'expand', 'accordion'],
  codeBlock: ['pre', 'fence', 'code'],
}

/** Builds the M1 item list (FE§6) from the schema: the eleven block kinds
 * come from the shared block action list (FE§8.1), the rest are insert-only
 * items defined here. */
export function slashItems(schema: Schema, opts: SlashOptions = {}): SlashItem[] {
  const items: SlashItem[] = blockActions(schema)
    .filter((action) => action.id in SLASH_KEYWORDS)
    .map((action) => ({
      id: action.id,
      title: action.label,
      keywords: SLASH_KEYWORDS[action.id],
      run: action.command,
      canRun: runsOn(action.command),
    }))
  items.push(
    {
      id: 'divider',
      title: 'Divider',
      keywords: ['hr', 'horizontal', 'rule'],
      run: insertDivider(schema),
      canRun: runsOn(insertDivider(schema)),
    },
    {
      id: 'table',
      title: 'Table',
      keywords: ['grid'],
      run: insertTable(schema),
      canRun: runsOn(insertTable(schema)),
    },
    {
      id: 'linkToPage',
      title: 'Link to page',
      keywords: ['wiki', 'internal', 'reference'],
      run: insertWikiLinkTrigger,
    },
  )
  if (opts.onUploadFile) {
    const onUploadFile = opts.onUploadFile
    items.push({
      id: 'image',
      title: 'Image/File',
      keywords: ['upload', 'file', 'picture'],
      run: (view) => {
        openFilePicker(onUploadFile, view)
        return true
      },
    })
  }
  // M5 item (FE§6): embeds an existing collection's view; the picker is the
  // app's, like the file picker above.
  if (opts.onPickCollectionView) {
    const onPickCollectionView = opts.onPickCollectionView
    items.push({
      id: 'collectionView',
      title: 'Collection view',
      keywords: ['collection', 'embed', 'database', 'view'],
      // A table cell takes no view node; the ids do not matter for that.
      canRun: runsOn((view) => insertViewNode(view, '', '')),
      run: (view) => {
        void onPickCollectionView().then((picked) => {
          if (picked) insertViewNode(view, picked.collectionId, picked.viewId)
        })
        return true
      },
    })
  }
  return items
}

/** Puts block nodes in place of an empty block, otherwise after the current
 * one, and moves the caret to the first text position from `caret` on. */
function insertBlocks(view: EditorView, nodes: ProseNode[], caret: number): boolean {
  const { $from } = view.state.selection
  const empty = $from.parent.content.size === 0
  const index = empty ? $from.index(-1) : $from.indexAfter(-1)
  const content = Fragment.from(nodes)
  if (!$from.node(-1).canReplace(index, $from.indexAfter(-1), content)) return false
  const start = empty ? $from.before() : $from.after()
  const tr = view.state.tr.replaceWith(start, $from.after(), content)
  tr.setSelection(TextSelection.near(tr.doc.resolve(start + caret)))
  view.dispatch(tr.scrollIntoView())
  return true
}

/** Command factory: insert a horizontal rule and continue below it. */
function insertDivider(schema: Schema): (view: EditorView) => boolean {
  return (view) => {
    const rule = findType(schema, ['hr'])
    const paragraph = findType(schema, ['paragraph'])
    if (!rule || !paragraph) return false
    const { $from } = view.state.selection
    const last = $from.indexAfter(-1) === $from.node(-1).childCount
    const nodes = [rule.create()]
    if (last) nodes.push(paragraph.create())
    return insertBlocks(view, nodes, 1)
  }
}

/** Command factory: insert a 3x3 GFM table with a header row. */
function insertTable(schema: Schema): (view: EditorView) => boolean {
  return (view) => {
    const table = findType(schema, ['table'])
    const headerRow = findType(schema, ['table_header_row'])
    const row = findType(schema, ['table_row'])
    const cell = findType(schema, ['table_cell'])
    const header = findType(schema, ['table_header'])
    const paragraph = findType(schema, ['paragraph'])
    if (!table || !headerRow || !row || !cell || !header || !paragraph) return false

    const makeRow = (rowType: NodeType, cellType: NodeType, texts: string[]): ProseNode =>
      rowType.createChecked(
        null,
        texts.map((text) =>
          cellType.createChecked(
            null,
            paragraph.createChecked(null, text ? schema.text(text) : null),
          ),
        ),
      )
    const head = makeRow(headerRow, header, ['Column 1', 'Column 2', 'Column 3'])
    const body = () => makeRow(row, cell, ['', '', ''])
    // The caret starts in the first body cell, past the header row.
    return insertBlocks(
      view,
      [table.createChecked(null, [head, body(), body()])],
      head.nodeSize + 1,
    )
  }
}

/** M3 "Link to page": inserts `[[`, which opens the autocomplete popup
 * (Q-012: the popup is the path; users never hand-type `[[Title]]`). */
const insertWikiLinkTrigger: (view: EditorView) => boolean = (view) => {
  const { $from } = view.state.selection
  view.dispatch(view.state.tr.insertText('[[', $from.pos))
  return true
}

/** M5 "Collection view": replaces the empty trigger paragraph with the
 * `thicket_view` node (MD§3.5) and keeps a paragraph below it to type in. */
function insertViewNode(view: EditorView, collectionId: string, viewId: string): boolean {
  const schema = view.state.schema
  const type = findType(schema, [VIEW_NODE])
  const paragraph = findType(schema, ['paragraph'])
  if (!type || !paragraph) return false
  const { $from } = view.state.selection
  const empty = $from.parent.content.size === 0
  const node = type.createChecked({ collection: collectionId, view: viewId })
  const nodes = empty ? [node, paragraph.create()] : [node]
  return insertBlocks(view, nodes, 1)
}

/** A link is a mark, so an uploaded non-image is linked text. */
export function fileLink(schema: Schema, file: { url: string; filename: string }): ProseNode {
  return schema.text(file.filename, [schema.marks.link.create({ href: file.url })])
}

/** Hidden file input; the chosen file uploads and inserts as image or link. */
function openFilePicker(
  onUploadFile: (file: File) => Promise<{ url: string; filename: string; isImage: boolean }>,
  view: EditorView,
) {
  const input = document.createElement('input')
  input.type = 'file'
  input.onchange = () => {
    const file = input.files?.[0]
    if (!file) return
    void onUploadFile(file).then((result) => insertUpload(view, result))
  }
  input.click()
}

function insertUpload(
  view: EditorView,
  result: { url: string; filename: string; isImage: boolean },
) {
  const schema = view.state.schema
  const { $from } = view.state.selection
  const tr = view.state.tr
  const image = findType(schema, ['image'])
  if (result.isImage && image) {
    tr.insert(
      $from.pos,
      image.createChecked({ src: result.url, alt: result.filename, title: null }),
    )
  } else {
    tr.insert($from.pos, fileLink(schema, result))
  }
  view.dispatch(tr.scrollIntoView())
}

/** Detects "/query" at the caret within a text block. */
function detectSlash(state: EditorState): { query: string; from: number } | null {
  const { empty } = state.selection
  if (!empty || !(state.selection instanceof TextSelection)) return null
  const $cursor = state.selection.$cursor
  if (!$cursor) return null
  const parent = $cursor.parent
  if (!parent.type.isBlock) return null
  const before = parent.textBetween(0, $cursor.parentOffset, '\n')
  const match = /(?:^|\s)\/([^/\s]*)$/.exec(before)
  if (!match) return null
  return { query: match[1], from: $cursor.pos - match[1].length - 1 }
}

/**
 * Creates the slash-menu plugin. `props.view` renders the floating menu, so
 * the plugin is self-contained: `.use(createSlashPlugin(items))`.
 */
export function createSlashPlugin(items: SlashItem[]) {
  // Per editor: a shared element would stay detached after a remount.
  let menuEl: HTMLDivElement | undefined
  return new Plugin<SlashState>({
    key: slashKey,
    state: {
      init: () => CLOSED,
      apply(tr, prev, _old, newState) {
        // Arrow-key meta updates only move the highlight.
        const selected = tr.getMeta('thicketSlashSelected')
        if (typeof selected === 'number' && prev.open) {
          return { ...prev, selected }
        }
        if (tr.getMeta(slashKey) === 'close') return CLOSED
        if (!tr.docChanged && !tr.selectionSet) return prev
        const detected = detectSlash(newState)
        if (!detected) return prev.open ? CLOSED : prev
        if (detected.query === prev.query && prev.open) return prev
        return { open: true, query: detected.query, selected: 0 }
      },
    },
    props: {
      handleKeyDown(view, event) {
        const state = slashKey.getState(view.state)
        if (!state?.open) return false
        const filtered = offeredItems(items, view.state, state.query)
        const keyName = event.key
        if (keyName === 'Escape') {
          view.dispatch(view.state.tr.setMeta(slashKey, 'close'))
          return true
        }
        if (filtered.length === 0) return false
        if (keyName === 'ArrowDown') {
          view.dispatch(
            view.state.tr.setMeta('thicketSlashSelected', (state.selected + 1) % filtered.length),
          )
          return true
        }
        if (keyName === 'ArrowUp') {
          view.dispatch(
            view.state.tr.setMeta(
              'thicketSlashSelected',
              (state.selected - 1 + filtered.length) % filtered.length,
            ),
          )
          return true
        }
        if (keyName === 'Enter') {
          applySlashItem(view, state, filtered)
          return true
        }
        return false
      },
    },
    view: (view) => ({
      update: () => {
        menuEl ??= createMenu(view)
        renderMenu(view, items, menuEl)
      },
      destroy: () => {
        menuEl?.remove()
        menuEl = undefined
      },
    }),
  })
}

/**
 * Applies the highlighted item: removes the "/query" trigger and runs the
 * item's command. Exported for tests and menu clicks.
 */
export function applySlashItem(view: EditorView, state: SlashState, filtered: SlashItem[]) {
  const item = filtered[Math.min(state.selected, filtered.length - 1)]
  if (!item) return
  const detected = detectSlash(view.state)
  const tr = view.state.tr
  if (detected) tr.deleteRange(detected.from, view.state.selection.from)
  tr.setMeta(slashKey, 'close')
  view.dispatch(tr)
  item.run(view)
}

function createMenu(view: EditorView): HTMLDivElement {
  const menuEl = document.createElement('div')
  menuEl.className = 'thicket-slash-menu'
  menuEl.setAttribute('data-testid', 'slash-menu')
  menuEl.style.position = 'absolute'
  menuEl.style.zIndex = '50'
  const host = view.dom.parentElement ?? document.body
  if (getComputedStyle(host).position === 'static') host.style.position = 'relative'
  host.appendChild(menuEl)
  return menuEl
}

/** Renders (or hides) the floating menu under the caret. */
function renderMenu(view: EditorView, items: SlashItem[], menuEl: HTMLDivElement) {
  const state = slashKey.getState(view.state)
  if (!state?.open) {
    menuEl.style.display = 'none'
    return
  }
  const filtered = offeredItems(items, view.state, state.query)
  menuEl.style.display = 'block'
  menuEl.innerHTML = ''
  filtered.forEach((item, index) => {
    const row = document.createElement('div')
    row.className = 'thicket-slash-item'
    row.textContent = item.title
    row.dataset.selected = String(index === state.selected)
    row.onmousedown = (event) => {
      event.preventDefault()
      applySlashItem(view, { ...state, selected: index }, filtered)
    }
    menuEl.appendChild(row)
  })
  if (filtered.length === 0) {
    const empty = document.createElement('div')
    empty.className = 'thicket-slash-empty'
    empty.textContent = 'No matches'
    menuEl.appendChild(empty)
  }
  const pos = Math.min(view.state.selection.from, view.state.doc.content.size)
  let coords: { left: number; bottom: number } | null = null
  try {
    coords = view.coordsAtPos(pos, 1)
  } catch {
    // jsdom has no layout; menu stays at its default position.
  }
  if (coords) {
    const hostRect = (view.dom.parentElement ?? document.body).getBoundingClientRect()
    menuEl.style.left = `${coords.left - hostRect.left}px`
    menuEl.style.top = `${coords.bottom - hostRect.top + 4}px`
  }
}
