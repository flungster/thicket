/**
 * ProseMirror helpers re-exported through the adapter package, so no other
 * workspace imports prosemirror-* directly (ADR-0004: editor libraries stay
 * behind `packages/editor`).
 */
export { EditorView } from '@milkdown/kit/prose/view'
export { editorViewCtx } from '@milkdown/kit/core'
