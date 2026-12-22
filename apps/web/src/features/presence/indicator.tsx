import { useMatch } from 'react-router'
import { usePresenceEditors } from './api'

/** Initials for the TopBar indicator: first letters of the first two words. */
function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (parts.length === 0) return '?'
  const first = parts[0][0] ?? ''
  const second = parts.length > 1 ? (parts[1][0] ?? '') : ''
  return (first + second).toUpperCase()
}

/**
 * PresenceIndicator (M3-T08b): the initials of the other editors on the
 * current page, in the TopBar. Renders nothing when nobody else is active.
 */
export function PresenceIndicator() {
  const editors = usePresenceEditors(useMatch('/p/:pageId')?.params.pageId)
  if (editors.length === 0) return null
  return (
    <span
      className="flex items-center gap-1"
      data-testid="presence-indicators"
      aria-label={`${editors.length} other editor${editors.length > 1 ? 's' : ''} on this page`}
    >
      {editors.map((editor) => (
        <span
          key={editor.id}
          title={editor.displayName}
          className="flex h-6 w-6 items-center justify-center rounded bg-bg-subtle text-xs font-medium text-text-muted"
        >
          {initials(editor.displayName)}
        </span>
      ))}
    </span>
  )
}
