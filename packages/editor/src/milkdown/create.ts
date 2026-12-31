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
  editorViewOptionsCtx,
  markdownSourceKey,
  preserveSourceCtx,
  rootCtx,
} from '@milkdown/kit/core'
import { codeBlockComponent, codeBlockConfig } from '@milkdown/kit/component/code-block'
import { commonmark, remarkPreserveEmptyLinePlugin } from '@milkdown/kit/preset/commonmark'
import { gfm } from '@milkdown/kit/preset/gfm'
import { listener, listenerCtx } from '@milkdown/kit/plugin/listener'
import { clipboard } from '@milkdown/kit/plugin/clipboard'
import { history } from '@milkdown/kit/plugin/history'
import { upload, uploadConfig } from '@milkdown/kit/plugin/upload'
import type { MarkdownNode } from '@milkdown/kit/transformer'
import { $prose, $remark } from '@milkdown/kit/utils'
import { runEditorAction } from './actions'
import type { ThicketEditorProps } from '../types'
import { calloutSchema, calloutView, remarkCallout } from './callout-node'
import { createBlockMenuPlugin } from './block-menu'
import { createTableHandlesPlugin } from './table-handles'
import { buildCodeBlockConfig } from './code-block'
import { createDragHandlePlugin } from './drag-handle'
import { createLinkPastePlugin } from './link-paste'
import { linkAt } from './link'
import { createSelectionToolbarPlugin } from './selection-toolbar'
import { createBlockShortcutPlugin } from './block-shortcuts'
import { createSlashPlugin, fileLink, slashItems, type SlashItem, type SlashOptions } from './slash'
import { emptyTaskItem, taskItemEnter, taskItemView } from './task-item'
import { remarkToggle, toggleSchema, toggleView } from './toggle-node'
import {
  createViewNodeView,
  remarkView,
  viewSchema,
  type EmbedMount,
  type EmbedUnmount,
} from './view-node'
import { createWikiAutoPlugin } from './wiki-autocomplete'
import { createWikiLinkViewPlugin, remarkWikiLink, wikiLinkSchema } from './wiki-link-node'

const emptyLinePlugins: unknown[] = [remarkPreserveEmptyLinePlugin].flat()

/** Pages saved before hold `<br />` lines; read them as empty lines. */
const remarkDropBreakLines = $remark('dropBreakLines', () => () => (tree: unknown) => {
  dropBreakLines(tree as MarkdownNode)
})

function dropBreakLines(node: MarkdownNode) {
  if (!node.children) return
  // The encoded space an empty task item is written with is not its text.
  const first = node.children[0]
  if (node.type === 'listItem' && node.checked != null && first?.type === 'paragraph') {
    const [only, ...rest] = first.children ?? []
    if (rest.length === 0 && only?.value === ' ') first.children = []
  }
  if (node.type === 'root' || node.type === 'blockquote' || node.type === 'listItem') {
    node.children = node.children.filter(
      (child) => !(child.type === 'html' && /^<br\s*\/?>$/i.test(String(child.value).trim())),
    )
  }
  node.children.forEach(dropBreakLines)
}

/** `-` straight under a line of text reads back as a heading underline, so a
 * list that starts with an empty item needs a blank line before it. */
const remarkSpaceEmptyItem = $remark(
  'spaceEmptyItem',
  () =>
    function () {
      const data = this.data() as { toMarkdownExtensions?: unknown[] }
      ;(data.toMarkdownExtensions ??= []).push({ join: [blankBeforeEmptyItem] })
    },
)

function blankBeforeEmptyItem(left: MarkdownNode, right: MarkdownNode) {
  if (left.type !== 'paragraph' || right.type !== 'list') return undefined
  const blocks = right.children?.[0]?.children ?? []
  const empty = blocks.every((block) => block.type === 'paragraph' && !block.children?.length)
  return empty ? 1 : undefined
}

export interface ThicketMilkdown {
  readonly editor: Editor
  /** Current document as Markdown. */
  getMarkdown: () => string
  /** Calls onMarkdown now if the listener has not yet seen the latest edit. */
  flush: () => void
  /** Runs a block or text action by id on the current selection (FE§8.1). */
  run: (actionId: string, arg?: string) => void
  /** The href of the link at the caret or selection (R9-F16), or null when
   * there is none — so the app can prefill its Link dialog (FE§8.4). */
  linkAtSelection: () => string | null
  destroy: () => Promise<void>
}

export interface CreateOptions extends SlashOptions {
  onMarkdown?: (markdown: string) => void
  readOnly?: boolean
  /** Renders wiki links: resolved titles and click navigation (M2-T08a). */
  resolveLink?: ThicketEditorProps['resolveLink']
  resolveByTitle?: ThicketEditorProps['resolveByTitle']
  onNavigate?: ThicketEditorProps['onNavigate']
  /** Reports block menu requests (FE§8.1, V1.1-T11a). */
  onMenu?: ThicketEditorProps['onMenu']
  /** Reports the selection toolbar's position (FE§8.4, V1.1-T12). */
  onSelectionToolbar?: ThicketEditorProps['onSelectionToolbar']
  /** Backs the [[ autocomplete popup (M2-T08b). */
  onLinkSearch?: ThicketEditorProps['onLinkSearch']
  onCreatePage?: ThicketEditorProps['onCreatePage']
  /** Hands a `thicket_view` block's container to the app, which renders the
   * live view into it through a portal (M5-T08a, FE§6). Omitted when the app
   * provides no renderer: the node then shows its fence (view-node.ts). */
  onEmbedMount?: EmbedMount
  onEmbedUnmount?: EmbedUnmount
}

/** Create a headless Milkdown editor bound to `root`, loading `markdown`. */
export async function createMilkdown(
  root: HTMLElement,
  markdown: string,
  options: CreateOptions = {},
): Promise<ThicketMilkdown> {
  // Shared items array: the plugin closes over it, the schema-dependent
  // entries are populated right after the view exists.
  const slashItemEntries: SlashItem[] = []

  const editor = await Editor.make()
    .config((ctx) => {
      ctx.set(rootCtx, root)
      ctx.set(defaultValueCtx, markdown)
      ctx.set(preserveSourceCtx, true)
      // The code-block component reads its config when the node views are
      // created, so the slice goes in through the config callback (FE§8.4).
      ctx.set(codeBlockConfig.key, buildCodeBlockConfig())
      ctx.update(editorViewOptionsCtx, (prev) => ({
        ...prev,
        editable: () => !options.readOnly,
        // Milkdown gives the view role="textbox" but no name; an unnamed
        // textbox is an axe violation (FE§7, V1.1-T17).
        attributes: { 'aria-label': 'Page content', ...prev.attributes },
      }))
    })
    // Without it an empty paragraph is written as nothing, not as `<br />`.
    .use(commonmark.filter((plugin) => !emptyLinePlugins.includes(plugin)))
    .use(remarkDropBreakLines)
    .use(gfm)
    .use(remarkSpaceEmptyItem)
    .use(emptyTaskItem)
    // CodeMirror-backed view for code fences, with the language picker
    // (FE§8.4, V1.1-T15). Language packs load on demand inside the component.
    .use(codeBlockComponent)
    .use(listener)
    // Before the upload plugin: its handlePaste returns false for text
    // pastes, and someProp stops the chain at the first non-undefined
    // result, so anything after it never sees the paste.
    .use(createLinkPastePlugin())
    .use(clipboard)
    .use(history)
    .use(upload)
    .use(calloutSchema.ctx)
    .use(calloutSchema.node)
    .use(remarkCallout.options)
    .use(remarkCallout.plugin)
    .use(calloutView)
    .use(toggleSchema.ctx)
    .use(toggleSchema.node)
    .use(remarkToggle.options)
    .use(remarkToggle.plugin)
    .use(toggleView)
    .use(viewSchema.ctx)
    .use(viewSchema.node)
    .use(remarkView.options)
    .use(remarkView.plugin)
    .use(createViewNodeView(options.onEmbedMount, options.onEmbedUnmount))
    .use(taskItemView)
    .use(createDragHandlePlugin(options.onMenu))
    .use(createBlockMenuPlugin(options.onMenu))
    .use(createTableHandlesPlugin(options.onMenu))
    .use(createSelectionToolbarPlugin(options.onSelectionToolbar))
    .use(wikiLinkSchema.ctx)
    .use(wikiLinkSchema.node)
    .use(remarkWikiLink.options)
    .use(remarkWikiLink.plugin)
    .use(
      createWikiLinkViewPlugin({
        resolveLink: options.resolveLink ?? (() => undefined),
        resolveByTitle: options.resolveByTitle,
        onNavigate: options.onNavigate ?? (() => {}),
      }),
    )
    .use(
      $prose(() =>
        createWikiAutoPlugin({
          onLinkSearch: options.onLinkSearch ?? (async () => []),
          onCreatePage: options.onCreatePage,
        }),
      ),
    )
    .use($prose(() => createSlashPlugin(slashItemEntries)))
    // Block-kind shortcuts (V1.1-T19): Mod-Alt / Mod-Shift run Turn into actions.
    .use($prose(createBlockShortcutPlugin))
    // After the menus, so Enter picks from an open one first.
    .use(taskItemEnter)
    .create()

  // Paste/drop uploads go through the app's onUploadFile: images insert an
  // image node pointing at the file URL, other files a link (MD§4).
  if (options.onUploadFile) {
    const onUploadFile = options.onUploadFile
    editor.action((ctx) => {
      const config = ctx.get(uploadConfig.key)
      ctx.set(uploadConfig.key, {
        ...config,
        uploader: async (files, schema, _ctx, _insertPos) => {
          const nodes = []
          for (let i = 0; i < files.length; i++) {
            const file = files.item(i)
            if (!file) continue
            const result = await onUploadFile(file)
            if (result.isImage && schema.nodes.image) {
              const node = schema.nodes.image.createAndFill({
                src: result.url,
                alt: result.filename,
              })
              if (node) nodes.push(node)
            } else if (schema.nodes.paragraph) {
              nodes.push(schema.nodes.paragraph.create(null, fileLink(schema, result)))
            }
          }
          return nodes
        },
      })
    })
  }

  editor.action((ctx) => {
    const view = ctx.get(editorViewCtx)
    slashItemEntries.push(...slashItems(view.state.schema, options))
  })

  // The listener is debounced; remember which document it last reported.
  let emitted = editor.action((ctx) => ctx.get(editorViewCtx).state.doc)
  if (options.onMarkdown) {
    const onMarkdown = options.onMarkdown
    editor.action((ctx) => {
      ctx.get(listenerCtx).markdownUpdated((_ctx, markdown) => {
        emitted = ctx.get(editorViewCtx).state.doc
        onMarkdown(markdown)
      })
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
    flush: () => {
      const doc = editor.action((ctx) => ctx.get(editorViewCtx).state.doc)
      if (doc.eq(emitted)) return
      emitted = doc
      options.onMarkdown?.(getMarkdown())
    },
    run: (actionId: string, arg?: string) => {
      editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        runEditorAction(view, actionId, arg)
      })
    },
    linkAtSelection: () => {
      return editor.action((ctx) => {
        const view = ctx.get(editorViewCtx)
        // The caret (or the end of a selection) sits in at most one link run.
        const link = linkAt(view.state, view.state.selection.$head.pos)
        return link ? link.href : null
      })
    },
    destroy: async () => {
      await editor.destroy()
    },
  }
}
