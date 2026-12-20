/**
 * Milkdown/Crepe-backed editor (ADR-0004). This is the only place in the
 * codebase that imports Milkdown; apps use it through `packages/editor`.
 *
 * Markdown fidelity: the editor runs with `preserveSource` enabled, so
 * top-level blocks that were not edited are serialized from their original
 * source text instead of being regenerated (ADR-0004).
 */
import {
  Editor,
  defaultValueCtx,
  documentSerializerCtx,
  editorViewCtx,
  markdownSourceKey,
  preserveSourceCtx,
  rootCtx,
} from '@milkdown/kit/core'
import { commonmark } from '@milkdown/kit/preset/commonmark'
import { gfm } from '@milkdown/kit/preset/gfm'
import { listener, listenerCtx } from '@milkdown/kit/plugin/listener'

export interface ThicketMilkdown {
  readonly editor: Editor
  /** Current document as Markdown. */
  getMarkdown: () => string
  destroy: () => Promise<void>
}

export interface CreateOptions {
  onMarkdown?: (markdown: string) => void
}

/** Create a headless Milkdown editor bound to `root`, loading `markdown`. */
export async function createMilkdown(
  root: HTMLElement,
  markdown: string,
  options: CreateOptions = {},
): Promise<ThicketMilkdown> {
  const editor = await Editor.make()
    .config((ctx) => {
      ctx.set(rootCtx, root)
      ctx.set(defaultValueCtx, markdown)
      ctx.set(preserveSourceCtx, true)
    })
    .use(commonmark)
    .use(gfm)
    .use(listener)
    .create()

  if (options.onMarkdown) {
    const onMarkdown = options.onMarkdown
    editor.action((ctx) => {
      ctx.get(listenerCtx).markdownUpdated((_ctx, markdown) => onMarkdown(markdown))
    })
  }

  const getMarkdown = (): string =>
    editor.action((ctx) => {
      const view = ctx.get(editorViewCtx)
      const serialize = ctx.get(documentSerializerCtx)
      const state = markdownSourceKey.getState(view.state)
      return state ? serialize(view.state.doc, state) : serialize(view.state.doc)
    })

  return {
    editor,
    getMarkdown,
    destroy: async () => {
      await editor.destroy()
    },
  }
}
