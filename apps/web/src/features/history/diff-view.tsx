import { diffLines, diffWords } from 'diff'

/**
 * Diff view (M3-T05b, frontend.md §6): line-level diff with
 * word-level highlighting inside changed lines, built on the `diff` package
 * (standards §4.2). Unified in the history drawer's restore preview, side by
 * side in the conflict dialog's Compare.
 */

export interface DiffRow {
  kind: 'same' | 'removed' | 'added' | 'changed'
  /** Text of the old side (empty when kind is "added"). */
  oldText: string
  /** Text of the new side (empty when kind is "removed"). */
  newText: string
  /** Word-level segments for "changed" rows: [{text, added, removed}]. */
  segments?: { text: string; added: boolean; removed: boolean }[]
}

/**
 * Rows of a unified line diff. Consecutive removed/added line groups are
 * paired up; paired lines become "changed" rows with word-level segments,
 * leftovers stay plain removed/added rows.
 */
export function diffRows(oldText: string, newText: string): DiffRow[] {
  const parts = diffLines(oldText, newText)
  const rows: DiffRow[] = []
  let i = 0
  while (i < parts.length) {
    const part = parts[i] as (typeof parts)[number]
    if (!part.count) {
      i += 1
      continue
    }
    if (!part.added && !part.removed) {
      for (const line of splitLines(part.value))
        rows.push({ kind: 'same', oldText: line, newText: line })
      i += 1
      continue
    }
    // Collect the run of removed and added parts.
    const oldLines: string[] = []
    const newLines: string[] = []
    while (i < parts.length) {
      const p = parts[i] as (typeof parts)[number]
      if (p.added || p.removed) {
        if (p.removed) oldLines.push(...splitLines(p.value))
        else newLines.push(...splitLines(p.value))
        i += 1
      } else break
    }
    const paired = Math.min(oldLines.length, newLines.length)
    for (let j = 0; j < paired; j += 1) {
      rows.push({
        kind: 'changed',
        oldText: oldLines[j] as string,
        newText: newLines[j] as string,
        segments: wordSegments(oldLines[j] as string, newLines[j] as string),
      })
    }
    for (let j = paired; j < oldLines.length; j += 1) {
      rows.push({ kind: 'removed', oldText: oldLines[j] as string, newText: '' })
    }
    for (let j = paired; j < newLines.length; j += 1) {
      rows.push({ kind: 'added', oldText: '', newText: newLines[j] as string })
    }
  }
  return rows
}

function splitLines(value: string): string[] {
  // diffLines keeps the trailing newline on each value.
  return value.endsWith('\n') ? value.slice(0, -1).split('\n') : value.split('\n')
}

function wordSegments(
  oldLine: string,
  newLine: string,
): { text: string; added: boolean; removed: boolean }[] {
  return diffWords(oldLine, newLine).map((part) => ({
    text: part.value,
    added: Boolean(part.added),
    removed: Boolean(part.removed),
  }))
}

type Segment = NonNullable<DiffRow['segments']>[number]

// Token-only styling (frontend.md §4): no new colors.
function Segments({ segments }: { segments: Segment[] }) {
  return segments.map((segment, i) =>
    segment.added || segment.removed ? (
      <mark
        key={i}
        className={
          segment.added
            ? 'bg-bg-subtle text-accent underline'
            : 'bg-bg-subtle text-danger line-through'
        }
      >
        {segment.text}
      </mark>
    ) : (
      <span key={i}>{segment.text}</span>
    ),
  )
}

/** One side of a side-by-side row; the sign shows the change without color. */
function Side({ row, side }: { row: DiffRow; side: 'old' | 'new' }) {
  const skipped = side === 'old' ? 'added' : 'removed'
  const sign = row.kind === 'same' || row.kind === skipped ? '' : side === 'old' ? '−' : '+'
  const segments = row.segments?.filter((s) => !(side === 'old' ? s.added : s.removed))
  return (
    <div className="flex min-w-0 gap-2 px-2 py-0.5" data-testid={`diff-${side}`}>
      <span aria-hidden className="w-3 shrink-0 select-none text-text-muted">
        {sign}
      </span>
      <span className="min-w-0 whitespace-pre-wrap break-words">
        {segments ? <Segments segments={segments} /> : side === 'old' ? row.oldText : row.newText}
      </span>
    </div>
  )
}

interface DiffViewProps {
  oldText: string
  newText: string
  /** Column headings; given, the two texts are shown side by side. */
  sides?: [string, string]
}

export function DiffView({ oldText, newText, sides }: DiffViewProps) {
  const rows = diffRows(oldText, newText)
  return (
    <div
      data-testid="diff-view"
      className="border-border bg-bg max-h-96 overflow-auto rounded-md border font-mono text-xs"
    >
      {sides && (
        <div className="grid grid-cols-2 border-b border-border font-semibold">
          <div className="px-2 py-1">{sides[0]}</div>
          <div className="px-2 py-1">{sides[1]}</div>
        </div>
      )}
      {rows.map((row, index) =>
        sides ? (
          <div key={index} className="grid grid-cols-2">
            <Side row={row} side="old" />
            <Side row={row} side="new" />
          </div>
        ) : (
          <div key={index} className="flex gap-2 px-2 py-0.5">
            <span aria-hidden className="w-3 select-none text-text-muted">
              {row.kind === 'removed' || row.kind === 'changed' ? '−' : ''}
              {row.kind === 'added' || row.kind === 'changed' ? '+' : ''}
            </span>
            <span className="whitespace-pre-wrap">
              {row.segments ? (
                <Segments segments={row.segments} />
              ) : row.kind === 'added' ? (
                row.newText
              ) : (
                row.oldText
              )}
            </span>
          </div>
        ),
      )}
      {rows.length === 0 && <div className="px-2 py-1 text-text-muted">No changes.</div>}
    </div>
  )
}
