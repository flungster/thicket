import { useEffect, useRef } from 'react'
import { EditorState } from '@codemirror/state'
import { EditorView, keymap } from '@codemirror/view'
import { defaultKeymap, history, historyKeymap } from '@codemirror/commands'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'

// Raw Markdown source mode (M3-T02b, frontend.md §5): a CodeMirror 6 view of
// the full page file (front-matter fences included, markdown.md §2). The
// `value` prop is the initial content only — like MilkdownEditor, content
// changes arrive through onChange and a remount re-seeds. CodeMirror's own
// history provides undo/redo here.
interface SourceModeProps {
  value: string
  onChange: (text: string) => void
  readOnly?: boolean
}

export function SourceMode({ value, onChange, readOnly = false }: SourceModeProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const onChangeRef = useRef(onChange)
  onChangeRef.current = onChange

  useEffect(() => {
    const host = hostRef.current
    if (!host) return
    const view = new EditorView({
      state: EditorState.create({
        doc: value,
        extensions: [
          EditorState.readOnly.of(readOnly),
          EditorView.editable.of(!readOnly),
          history(),
          keymap.of([...defaultKeymap, ...historyKeymap]),
          markdown({ base: markdownLanguage }),
          EditorView.lineWrapping,
          EditorView.updateListener.of((update) => {
            if (update.docChanged) onChangeRef.current(update.state.doc.toString())
          }),
        ],
      }),
      parent: host,
    })
    return () => view.destroy()
    // Initial content only; the caller remounts with a new key to re-seed.
  }, [])

  return <div ref={hostRef} data-testid="source-editor" className="thicket-source-editor" />
}
