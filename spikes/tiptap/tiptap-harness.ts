/**
 * Minimal TipTap harness for the M0-T12 spike (throwaway; deleted after the
 * decision per ADR-0004). Headless Editor in jsdom using @tiptap/markdown.
 */
import { Editor } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
import { Markdown } from '@tiptap/markdown'

export interface EditorHarness {
  roundTrip: (markdown: string) => Promise<string>
  destroy: () => Promise<void>
}

export async function createEditorHarness(): Promise<EditorHarness> {
  const editor = new Editor({
    element: document.createElement('div'),
    extensions: [StarterKit, Markdown],
    contentType: 'markdown',
  })

  const roundTrip = async (markdown: string): Promise<string> => {
    editor.commands.setContent(markdown, { contentType: 'markdown' })
    await new Promise((resolve) => setTimeout(resolve, 0))
    return editor.getMarkdown()
  }

  return {
    roundTrip,
    destroy: async () => {
      editor.destroy()
    },
  }
}
