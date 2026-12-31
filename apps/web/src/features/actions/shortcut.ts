/** Formats a normalized shortcut for menu display (FE§8.2): `Mod` is ⌘ on
 * macOS and Ctrl elsewhere; Alt and Shift keep their glyphs. The registry and
 * the editor's block metadata store tokens like `Mod-Alt-1` or `Mod-Shift-H`.
 */

/** The Mod token for this platform (FE§8.2). */
export const MOD_TOKEN = /Mac/.test(typeof navigator !== 'undefined' ? navigator.userAgent : '')
  ? '\u2318' // ⌘
  : 'Ctrl'

/** Formats `Mod-Alt-1`, `Mod-Shift-H` and friends: ⌘/Ctrl first, then the
 * modifier glyphs (⌥ Alt, ⇧ Shift), then the key. Unknown tokens are left as
 * written so display-ready strings pass through unchanged. */
export function formatShortcut(shortcut: string): string {
  const parts = shortcut.split('-')
  if (parts.length < 2 || parts[0] !== 'Mod') return shortcut
  const key = parts[parts.length - 1].toUpperCase()
  const modifiers: string[] = []
  for (const part of parts.slice(1, -1)) {
    if (part === 'Alt')
      modifiers.push('\u2325') // ⌥
    else if (part === 'Shift')
      modifiers.push('\u21E7') // ⇧
    else if (part !== 'Mod') modifiers.push(part)
  }
  return [MOD_TOKEN, ...modifiers, key].join(' ')
}
