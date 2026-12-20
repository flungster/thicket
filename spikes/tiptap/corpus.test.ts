/**
 * Throwaway TipTap spike (M0-T12, deleted after the decision per ADR-0004).
 * Runs the same corpus through TipTap + @tiptap/markdown and reports the
 * byte-exact rate, for comparison with Milkdown in docs/spikes/editor.md.
 *
 * Run (needs the root @tiptap/* dev-dependencies from this commit):
 *   cd packages/editor && npx vitest run --dir ../../spikes/tiptap
 */
import { readdir, readFile } from 'node:fs/promises'
import { join, relative } from 'node:path'
import { test, expect } from 'vitest'
import { createEditorHarness } from './tiptap-harness'

test('TipTap corpus round-trip (spike)', async () => {
  const root = join(import.meta.dirname, '..', '..', 'testdata', 'markdown')
  const files: { name: string; content: string }[] = []
  async function walk(dir: string): Promise<void> {
    for (const entry of await readdir(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) await walk(full)
      else if (entry.name.endsWith('.md'))
        files.push({ name: relative(root, full), content: await readFile(full, 'utf8') })
    }
  }
  await walk(root)
  files.sort((a, b) => a.name.localeCompare(b.name))

  const harness = await createEditorHarness()
  const results: string[] = []
  let exact = 0
  for (const file of files) {
    const output = await harness.roundTrip(file.content)
    const ok = output === file.content
    if (ok) exact++
    results.push(`${ok ? 'PASS' : 'FAIL'} ${file.name}`)
  }
  await harness.destroy()

  const pct = (exact / files.length) * 100
  console.log(
    `\n--- TipTap round-trip report (${files.length} files) ---\n${results.join('\n')}\n\nbyte-exact: ${exact}/${files.length} = ${pct.toFixed(1)}%`,
  )

  // The spike has no pass requirement; the number goes in the report.
  expect(files.length).toBeGreaterThanOrEqual(50)
})
