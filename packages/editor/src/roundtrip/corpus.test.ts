/**
 * Corpus round-trip test (M0-T12): every corpus file must survive
 * load → serialize byte-exact. Exceptions are allowed only when listed in
 * ACCEPTED_EXCEPTIONS with a reason and accepted by the reviewer.
 * Also reports the 500 KB load time.
 */
import { describe, it, expect } from 'vitest'
import { loadCorpus, roundTripFile, type RoundTripResult } from './harness'

/** Corpus-relative paths allowed to differ, each with a reviewer-accepted reason. */
const ACCEPTED_EXCEPTIONS: Record<string, string> = {}

// Byte-exact results are collected here and asserted at the end so the full
// triage report prints even on failure.
const results: RoundTripResult[] = []

describe('markdown corpus round-trip (Milkdown, preserveSource)', () => {
  it('round-trips every corpus file', async () => {
    const corpus = await loadCorpus()
    expect(corpus.length).toBeGreaterThanOrEqual(50)

    for (const file of corpus) {
      results.push(await roundTripFile(file))
    }

    const failed = results.filter((r) => !r.exact)
    const lines = results.map(
      (r) =>
        `${r.exact ? 'PASS' : 'FAIL'} ${r.path.replace(/^.*testdata\/markdown\//, '')} (${r.ms.toFixed(0)}ms)` +
        (r.firstDiff
          ? `\n  line ${r.firstDiff.line}\n    orig: ${JSON.stringify(r.firstDiff.original)}\n    rt:   ${JSON.stringify(r.firstDiff.roundTripped)}`
          : ''),
    )
    console.log(`\n--- round-trip report (${results.length} files) ---\n${lines.join('\n')}`)

    const unexpected = failed
      .map((r) => r.path.replace(/^.*testdata\/markdown\//, ''))
      .filter((p) => !(p in ACCEPTED_EXCEPTIONS))
    expect(unexpected, 'files that did not round-trip byte-exact').toEqual([])
  })

  it('loads and round-trips the 500 KB document under 10 s (jsdom)', async () => {
    const corpus = await loadCorpus()
    const big = corpus.find((f) => f.path.endsWith('big.md'))
    expect(big).toBeDefined()
    const result = await roundTripFile(big!)
    console.log(`big.md: ${result.ms.toFixed(0)}ms exact=${result.exact}`)
    expect(result.ms).toBeLessThan(10_000)
  })
})
