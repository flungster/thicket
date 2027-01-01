/**
 * Editor adapter interface (specs/frontend.md §6, ADR-0004). The web app and
 * every other consumer only ever see these types; editor libraries are
 * imported nowhere else.
 */

/** A page candidate offered by [[ autocomplete. */
export interface LinkTarget {
  id: string
  title: string
  icon?: string
  spaceName: string
}

/** Metadata of one block action (FE§8.1): the app's menu and registry draw
 * from this list; the commands stay inside `packages/editor`. */
export interface BlockActionMeta {
  id: string
  label: string
  shortcut?: string
}

/** What the editor wants a menu drawn for (FE§8.1). The editor never draws
 * menus itself; the app draws them from this report. */
export interface EditorMenuRequest {
  kind: 'block' | 'link' | 'image' | 'table-row' | 'table-col'
  /** Viewport coordinates the menu should open at. */
  x: number
  y: number
  /** link */
  href?: string
  /** image */
  src?: string
  /** table-row, table-col: the action ids that can run on the placed
   * selection, in menu order (FE§8.2: the app leaves the rest out). */
  tableOps?: string[]
  /** block: Turn into Code block cannot run on this selection, so the menu
   * leaves it out (Q-044). */
  noCodeBlock?: boolean
}

/** What the selection toolbar needs to know about the selection (FE§8.4). */
export interface SelectionContext {
  /** Inside a table cell, where Turn into is left out (R9-F03). */
  inTable: boolean
  /** Turn into Code block cannot run here, so it is left out (Q-044). */
  noCodeBlock?: boolean
}

export interface EditorHandle {
  /** Passes any edit still waiting for the change debounce to onChange. */
  flush: () => void
  /** Runs a block or text action by id on the current selection (FE§8.1);
   * does nothing when the id is unknown or the command declines. `arg`
   * carries the href of `setLink` (V1.1-T13a). */
  run: (actionId: string, arg?: string) => void
  /** The href of the link at the caret or selection (R9-F16), so the app
   * can prefill its Link dialog; null when there is none. */
  linkAtSelection: () => string | null
}

export interface ThicketEditorProps {
  handleRef?: React.Ref<EditorHandle>
  /** Markdown content only (no front-matter). */
  markdown: string
  /** Called with the full markdown after edits; debounced by the caller. */
  onChange: (markdown: string) => void
  readOnly?: boolean
  /** Backs [[ autocomplete. */
  onLinkSearch: (q: string) => Promise<LinkTarget[]>
  /** Backs the "Create page '…'" autocomplete option: the app creates a
   * sibling page and returns its link target (M2-T08b). */
  onCreatePage?: (title: string) => Promise<LinkTarget>
  onUploadFile: (file: File) => Promise<{ url: string; filename: string; isImage: boolean }>
  resolveLink: (id: string) => { title: string; exists: boolean } | undefined
  /** Resolves an unresolved-form [[Title]] via the page's links:
   * return undefined, or an entry without pageId, when the title is not
   * known or its target is not readable by the caller. */
  resolveByTitle?: (title: string) => { pageId: string; title: string } | undefined
  onNavigate: (pageId: string) => void
  /** Reports what should get a menu (FE§8.1): right-click or Shift+F10 on a
   * block, or a click on its handle. The app draws the menu and runs actions
   * through `EditorHandle.run`. */
  onMenu?: (request: EditorMenuRequest) => void
  /** Reports the selection's bounding box (FE§8.1, §8.4): the app draws the
   * selection toolbar above it. Called with null when the selection is
   * collapsed, in a read-only view, or when the editor goes away. The second
   * argument says which Turn into actions to leave out (R9-F03, Q-044). */
  onSelectionToolbar?: (rect: DOMRect | null, context?: SelectionContext) => void
  /** M5: renders a live collection view inside the document. */
  renderCollectionView?: (collectionId: string, viewId: string) => React.ReactNode
  /** M5: backs the "Collection view" slash item — the app's picker for the
   * collection and view to embed; resolves to null when cancelled. */
  onPickCollectionView?: () => Promise<{ collectionId: string; viewId: string } | null>
}
