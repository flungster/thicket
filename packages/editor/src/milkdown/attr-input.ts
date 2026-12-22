/**
 * A text input inside a node view that edits one string attribute of the
 * node (toggle summary, callout title).
 */
import type { EditorView } from '@milkdown/kit/prose/view'

export function createAttrInput(
  view: EditorView,
  getPos: () => number | undefined,
  attr: string,
  label: string,
  value: string,
): HTMLInputElement {
  const input = document.createElement('input')
  input.type = 'text'
  input.value = value
  input.placeholder = label
  input.setAttribute('aria-label', label)
  input.readOnly = !view.editable
  input.addEventListener('input', () => {
    const pos = getPos()
    if (pos === undefined) return
    view.dispatch(view.state.tr.setNodeAttribute(pos, attr, input.value))
  })
  return input
}
