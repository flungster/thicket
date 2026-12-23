/**
 * Page-file splitting and joining (specs/markdown.md §2), the web mirror of
 * the Go frontmatter.Split/Join: if the first line is exactly `---`, the
 * front-matter runs until the next line that is exactly `---` or `...`
 * (byte-exact between the fences); everything else is a bare body.
 */

export function splitFile(file: string): { frontmatterRaw: string; contentMd: string } {
  if (!file.startsWith('---\n')) return { frontmatterRaw: '', contentMd: file }
  const lines = file.slice(4).split('\n')
  const fm: string[] = []
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i] as string
    if (line === '---' || line === '...') {
      const contentMd = i === lines.length - 1 ? '' : lines.slice(i + 1).join('\n')
      return { frontmatterRaw: fm.map((entry) => `${entry}\n`).join(''), contentMd }
    }
    fm.push(line)
  }
  // No closing fence: not front-matter after all.
  return { frontmatterRaw: '', contentMd: file }
}

/** Join is the inverse of splitFile: fenced when fm is non-empty. */
export function joinFile(frontmatterRaw: string, contentMd: string): string {
  if (frontmatterRaw === '') return contentMd
  const end = frontmatterRaw.endsWith('\n') ? '' : '\n'
  return `---\n${frontmatterRaw}${end}---\n${contentMd}`
}
