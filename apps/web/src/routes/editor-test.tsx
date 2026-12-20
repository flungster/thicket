import { MilkdownEditor } from '@thicket/editor'
// The latency spike (M0-T12) loads the 500 KB corpus document at build time.
import bigRaw from '../../../../testdata/markdown/big.md?raw'

/** Small sample for the default test route. */
const SAMPLE = `# Editor spike

A paragraph with **emphasis**, \`code\` and a [[Page link|0193f6c2-7b9e-7c1a-9d2e-5f8a1b2c3d4e]] wiki link.

> [!NOTE]
> A callout round-trips as a blockquote in M0.

- keep this line untouched
- edit me

| Col | Value |
|-----|-------|
| a | 1 |
`

/**
 * Test route that proves the web app can import and mount packages/editor.
 * `?big=1` loads the 500 KB corpus document for the latency spike.
 */
export function EditorTestRoute() {
  const big = new URLSearchParams(window.location.search).has('big')
  return (
    <main className="mx-auto max-w-3xl p-6">
      <h1 className="mb-4 text-2xl font-semibold">Editor test route</h1>
      {big ? (
        <BigMarkdownEditor />
      ) : (
        <MilkdownEditor
          markdown={SAMPLE}
          onChange={() => {}}
          onLinkSearch={async () => []}
          onUploadFile={async () => ({ url: '', filename: '', isImage: false })}
          resolveLink={() => undefined}
          onNavigate={() => {}}
        />
      )}
    </main>
  )
}

/** Loads testdata/markdown/big.md at build time for the latency spike. */
function BigMarkdownEditor() {
  return (
    <MilkdownEditor
      markdown={bigRaw}
      onChange={() => {}}
      onLinkSearch={async () => []}
      onUploadFile={async () => ({ url: '', filename: '', isImage: false })}
      resolveLink={() => undefined}
      onNavigate={() => {}}
    />
  )
}
