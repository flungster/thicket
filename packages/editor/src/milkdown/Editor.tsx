import { useEffect, useImperativeHandle, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import type { EditorMenuRequest, ThicketEditorProps } from '../types'
import { createMilkdown, type ThicketMilkdown } from './create'
import type { EmbedHost } from './view-node'

/**
 * Milkdown-backed React editor implementing the adapter interface
 * (frontend.md §6). The `markdown` prop is the initial content; wiki-link
 * autocomplete and collection views land in later milestone tasks on top of
 * this component.
 */
export function MilkdownEditor(props: ThicketEditorProps) {
  const rootRef = useRef<HTMLDivElement>(null)
  const instanceRef = useRef<ThicketMilkdown | null>(null)
  const onChangeRef = useRef(props.onChange)
  onChangeRef.current = props.onChange
  // The editor is created once; the M5 callbacks are read through refs so a
  // new callback needs no remount.
  const onPickCollectionViewRef = useRef(props.onPickCollectionView)
  onPickCollectionViewRef.current = props.onPickCollectionView
  const onMenuRef = useRef(props.onMenu)
  onMenuRef.current = props.onMenu
  const onSelectionToolbarRef = useRef(props.onSelectionToolbar)
  onSelectionToolbarRef.current = props.onSelectionToolbar

  // A `thicket_view` node view mounts a container and hands it here; the
  // live view renders into it through a portal, so the embed runs inside this
  // component's React tree (query client, router context included).
  const [embeds, setEmbeds] = useState<EmbedHost[]>([])
  const embedIdRef = useRef(0)

  useImperativeHandle(
    props.handleRef,
    () => ({
      flush: () => instanceRef.current?.flush(),
      run: (actionId, arg) => instanceRef.current?.run(actionId, arg),
      linkAtSelection: () => instanceRef.current?.linkAtSelection() ?? null,
    }),
    [],
  )

  useEffect(() => {
    const root = rootRef.current
    if (!root) return
    let cancelled = false
    void createMilkdown(root, props.markdown, {
      readOnly: props.readOnly,
      onMarkdown: (markdown) => onChangeRef.current(markdown),
      onUploadFile: props.onUploadFile,
      resolveLink: props.resolveLink,
      resolveByTitle: props.resolveByTitle,
      onNavigate: props.onNavigate,
      onLinkSearch: props.onLinkSearch,
      onCreatePage: props.onCreatePage,
      // Read through a ref: the editor is created once, the callback is not.
      ...(props.onMenu
        ? { onMenu: (request: EditorMenuRequest) => onMenuRef.current?.(request) }
        : {}),
      // The context carries `inTable` (R9-F03): the app hides Turn into there.
      onSelectionToolbar: (rect, context) => onSelectionToolbarRef.current?.(rect, context),
      // Without an app renderer the node view shows its fence, not a blank.
      ...(props.renderCollectionView
        ? {
            onEmbedMount: (container, collectionId, viewId) => {
              setEmbeds((prev) => [
                ...prev,
                { id: embedIdRef.current++, container, collectionId, viewId },
              ])
            },
            onEmbedUnmount: (container) => {
              setEmbeds((prev) => prev.filter((embed) => embed.container !== container))
            },
          }
        : {}),
      ...(props.onPickCollectionView
        ? {
            onPickCollectionView: () =>
              onPickCollectionViewRef.current?.() ?? Promise.resolve(null),
          }
        : {}),
    }).then((instance) => {
      if (cancelled) {
        void instance.destroy()
        return
      }
      instanceRef.current = instance
    })
    return () => {
      cancelled = true
      void instanceRef.current?.destroy()
      instanceRef.current = null
    }
    // Initial content only; a full remount-on-prop-change strategy lands with
    // the conflict/draft work (frontend.md §6).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  return (
    <>
      <div
        ref={rootRef}
        data-testid="thicket-editor"
        data-read-only={props.readOnly ? 'true' : undefined}
        className="thicket-editor"
      />
      {embeds.map((embed) =>
        createPortal(
          props.renderCollectionView?.(embed.collectionId, embed.viewId) ?? null,
          embed.container,
          embed.id,
        ),
      )}
    </>
  )
}
