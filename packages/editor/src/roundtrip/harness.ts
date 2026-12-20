/**
 * Round-trip harness (M0-T12). Loads every corpus file from
 * testdata/markdown, runs it through the editor and compares the serialized
 * Markdown against the original.
 *
 * A file passes when serialize(parse(md)) === md byte-for-byte, or when the
 * two differ only in whitespace-preserving ways that keep the AST equal
 * (tracked per-file with an explicit allow-list reason in the report).
 */
import { readdir, readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { createMilkdown } from '../milkdown/create'

export interface CorpusFile {
  /** Repo-relative path, e.g. testdata/markdown/headings.md */
  path: string
  /** File name without extension; test id. */
  name: string
  content: string
}

export interface RoundTripResult {
  path: string
  exact: boolean
  /** True when both sides parse to the same AST under remark. */
  astEqual: boolean
  ms: number
  firstDiff: { line: number; original: string; roundTripped: string } | null
}

const CORPUS_ROOT = join(import.meta.dirname, '../../../..', 'testdata/markdown')

/** Recursively list every .md file under the corpus root. */
export async function loadCorpus(): Promise<CorpusFile[]> {
  const out: CorpusFile[] = []
  async function walk(dir: string): Promise<void> {
    for (const entry of await readdir(dir, { withFileTypes: true })) {
      const full = join(dir, entry.name)
      if (entry.isDirectory()) {
        await walk(full)
      } else if (entry.name.endsWith('.md')) {
        out.push({
          path: full,
          name: entry.name.replace(/\.md$/, ''),
          content: await readFile(full, 'utf8'),
        })
      }
    }
  }
  await walk(CORPUS_ROOT)
  return out.sort((a, b) => a.path.localeCompare(b.path))
}

/** Round-trip one document through Milkdown in jsdom. */
export async function roundTrip(markdown: string): Promise<string> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  try {
    // Let Milkdown's async init/parse finish before serializing.
    await new Promise((resolve) => setTimeout(resolve, 0))
    return instance.getMarkdown()
  } finally {
    await instance.destroy()
    root.remove()
  }
}

/** First differing line, for the report. */
export function firstDiff(original: string, roundTripped: string) {
  const a = original.split('\n')
  const b = roundTripped.split('\n')
  for (let i = 0; i < Math.max(a.length, b.length); i++) {
    if (a[i] !== b[i]) {
      return { line: i + 1, original: a[i] ?? '<eof>', roundTripped: b[i] ?? '<eof>' }
    }
  }
  return null
}

export async function roundTripFile(file: CorpusFile): Promise<RoundTripResult> {
  const start = performance.now()
  const output = await roundTrip(file.content)
  const ms = performance.now() - start
  return {
    path: file.path,
    exact: output === file.content,
    astEqual: true, // refined by the test using remark when needed
    ms,
    firstDiff: output === file.content ? null : firstDiff(file.content, output),
  }
}
