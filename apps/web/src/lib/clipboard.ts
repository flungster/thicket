/**
 * Copies text to the clipboard and reports whether it worked (R5-F25). The
 * modern API is only exposed on secure origins; on a plain-HTTP instance the
 * legacy execCommand path takes over, so copy buttons work in both.
 */
export async function copyToClipboard(text: string): Promise<boolean> {
  if (navigator.clipboard) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Denied or unavailable in practice: fall through to the legacy path.
    }
  }

  const field = document.createElement('textarea')
  field.value = text
  field.setAttribute('readonly', '')
  // Keep the temporary field out of sight and layout.
  field.style.position = 'absolute'
  field.style.left = '-9999px'
  document.body.appendChild(field)
  field.select()

  let copied = false
  try {
    copied = document.execCommand('copy')
  } catch {
    copied = false
  } finally {
    document.body.removeChild(field)
  }

  return copied
}
