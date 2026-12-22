import { useEffect, useState } from 'react'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../ui/dialog'

// Shortcuts help dialog (FE§5): "?" outside any editable field opens the
// list; FE§7 requires keyboard reachability, and the dialog traps focus
// through Radix.
const SHORTCUTS: { keys: string; action: string }[] = [
  { keys: '⌘/Ctrl K', action: 'Quick switcher' },
  { keys: '⌘/Ctrl P', action: 'Quick switcher' },
  { keys: '⌘/Ctrl N', action: 'New page in the current space' },
  { keys: '⌘/Ctrl \\', action: 'Toggle the sidebar' },
  { keys: '⌘/Ctrl /', action: 'Toggle raw Markdown source mode' },
  { keys: '⌘/Ctrl ⇧ H', action: 'Page history' },
  { keys: '⌘/Ctrl Z', action: 'Undo in the editor' },
  { keys: '⌘/Ctrl ⇧ Z / ⌘/Ctrl Y', action: 'Redo in the editor' },
  { keys: '/', action: 'Slash menu (at line start in the editor)' },
  { keys: '[[', action: 'Link autocomplete (in the editor)' },
  { keys: '?', action: 'This dialog' },
]

/** isEditable reports whether the event target takes text input. */
function isEditable(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || target.isContentEditable
}

/**
 * ShortcutsHelp listens for "?" outside editable fields and shows the
 * keyboard shortcuts (FE§5). Rendered once from the AppShell.
 */
export function ShortcutsHelp() {
  const [open, setOpen] = useState(false)

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key !== '?' || event.metaKey || event.ctrlKey || event.altKey) return
      if (isEditable(event.target)) return
      event.preventDefault()
      setOpen(true)
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [])

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent data-testid="shortcuts-dialog">
        <DialogTitle>Keyboard shortcuts</DialogTitle>
        <DialogDescription className="sr-only">All supported keyboard shortcuts.</DialogDescription>
        <table className="mt-2 w-full text-sm">
          <tbody>
            {SHORTCUTS.map((shortcut) => (
              <tr key={shortcut.keys + shortcut.action}>
                <td className="py-1 pr-4">
                  <kbd className="rounded border border-border px-1 py-0.5 text-xs text-text-muted">
                    {shortcut.keys}
                  </kbd>
                </td>
                <td className="py-1 text-text">{shortcut.action}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </DialogContent>
    </Dialog>
  )
}
