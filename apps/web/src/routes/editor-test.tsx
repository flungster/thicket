import { MilkdownEditor } from '@thicket/editor'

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

declare global {
  interface Window {
    /** Set by the Playwright latency spike (dev only) to load a large document. */
    __thicketEditorTestMarkdown?: string
  }
}

/**
 * Test route that proves the web app can import and mount packages/editor
 * (M0-T12). In dev, the latency spike injects the 500 KB corpus document via
 * `window.__thicketEditorTestMarkdown`; builds never reference the fixture.
 */
export default function EditorTestRoute() {
  const injected = import.meta.env.DEV ? window.__thicketEditorTestMarkdown : undefined
  return (
    <main className="mx-auto max-w-3xl p-6">
      <h1 className="mb-4 text-2xl font-semibold">Editor test route</h1>
      <MilkdownEditor
        markdown={injected ?? SAMPLE}
        onChange={() => {}}
        onLinkSearch={async () => []}
        onUploadFile={async () => ({ url: '', filename: '', isImage: false })}
        resolveLink={() => undefined}
        onNavigate={() => {}}
      />
    </main>
  )
}
