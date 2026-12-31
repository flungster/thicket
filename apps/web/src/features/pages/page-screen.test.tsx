import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import createClient from 'openapi-fetch'
import { Link, MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { paths } from '../../api/schema'

// Node's Request rejects relative URLs, so the shared client gets a host.
vi.mock('../../api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../api/client')>()),
  api: createClient<paths>({
    baseUrl: 'http://test.local/api/v1',
    fetch: (request) => globalThis.fetch(request),
  }),
}))
// The editors are third-party widgets; a textarea stands in for each.
const editorPropsRef = vi.hoisted(() => ({ current: null as Record<string, unknown> | null }))
vi.mock('@thicket/editor', () => ({
  MilkdownEditor: (
    props: { markdown: string; onChange?: (text: string) => void } & Record<string, unknown>,
  ) => {
    // Tests reach the wired callbacks (e.g. onSelectionToolbar) through this.
    editorPropsRef.current = props as Record<string, unknown>
    return (
      <textarea
        aria-label="body"
        defaultValue={props.markdown}
        onChange={(event) => props.onChange?.(event.target.value)}
      />
    )
  },
  // The menus draw from these lists; empty is enough for the screen's tests.
  BLOCK_ACTION_META: [],
  TEXT_ACTION_META: [],
  // The link dialog uses it to gate Save; the screen's tests never type one.
  normalizeLinkAddress: (input: string) => input.trim() || null,
}))
vi.mock('./source-mode', () => ({
  SourceMode: (props: { value: string; onChange: (text: string) => void }) => (
    <textarea
      aria-label="source"
      defaultValue={props.value}
      onChange={(event) => props.onChange(event.target.value)}
    />
  ),
}))

const { PageScreen } = await import('./page-screen')

const PAGE_ID = '11111111-1111-4111-8111-111111111111'
const OTHER_ID = '22222222-2222-4222-8222-222222222222'

interface Stored {
  version: number
  title: string
  frontmatterRaw: string
  contentMd: string
  properties: Record<string, unknown>
}

let stored: Stored
let editors: { id: string; displayName: string; editing: boolean }[] = []
let puts: { frontmatterRaw: string; contentMd: string }[]
/** Lets a test hold or replace the PUT response. */
let onPut: (() => Promise<Response | undefined>) | undefined
let onPatch: (() => Promise<Response | undefined>) | undefined

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function pageBody() {
  return { id: PAGE_ID, spaceId: PAGE_ID, links: [], ...stored }
}

/** A toy front-matter parser: `key: value` lines. */
function parse(raw: string) {
  return Object.fromEntries(
    raw
      .split('\n')
      .filter(Boolean)
      .map((line) => line.split(': ')),
  )
}

async function fakeFetch(input: Request | string): Promise<Response> {
  const request = input as Request
  const path = new URL(request.url).pathname.replace('/api/v1', '')
  if (path === `/pages/${PAGE_ID}/presence`) return json({ editors })
  if (path === `/pages/${PAGE_ID}/backlinks`) return json({ items: [] })
  if (path === `/pages/${PAGE_ID}/properties`) {
    const { set } = (await request.json()) as { set: Record<string, string> }
    const override = await onPatch?.()
    if (override) return override
    if (request.headers.get('If-Match') !== `"${stored.version}"`) {
      return json({ error: { code: 'VERSION_CONFLICT', message: 'conflict' } }, 409)
    }
    const properties = { ...stored.properties, ...set }
    stored = {
      ...stored,
      version: stored.version + 1,
      properties,
      frontmatterRaw: Object.entries(properties)
        .map(([key, value]) => `${key}: ${String(value)}`)
        .join('\n'),
    }
    return json(pageBody())
  }
  if (path === `/pages/${PAGE_ID}` && request.method === 'PUT') {
    const body = (await request.json()) as Stored
    puts.push(body)
    const override = await onPut?.()
    if (override) return override
    if (request.headers.get('If-Match') !== `"${stored.version}"`) {
      return json({ error: { code: 'VERSION_CONFLICT', message: 'conflict' } }, 409)
    }
    stored = {
      ...stored,
      version: stored.version + 1,
      title: body.title,
      contentMd: body.contentMd,
      frontmatterRaw: body.frontmatterRaw,
      properties: parse(body.frontmatterRaw),
    }
    return json(pageBody())
  }
  if (path === `/pages/${PAGE_ID}`) return json(pageBody())
  if (path === `/pages/${OTHER_ID}`) {
    return json({ ...pageBody(), id: OTHER_ID, contentMd: 'other body' })
  }
  return json({ items: [] })
}

beforeEach(() => {
  editors = []
  stored = {
    version: 1,
    title: 'Doc',
    frontmatterRaw: 'status: draft',
    contentMd: 'old body',
    properties: { status: 'draft' },
  }
  puts = []
  onPut = undefined
  onPatch = undefined
  localStorage.clear()
  vi.useFakeTimers({ shouldAdvanceTime: true })
  vi.stubGlobal('fetch', vi.fn(fakeFetch))
})

afterEach(async () => {
  cleanup()
  // Closing a page saves what is unsaved. Let that request reach this test's
  // fake server, not the next one's.
  await vi.advanceTimersByTimeAsync(100)
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

async function openPage() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[`/p/${PAGE_ID}`]}>
        <Link to={`/p/${OTHER_ID}`}>other page</Link>
        <Routes>
          <Route path="/p/:pageId" element={<PageScreen />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await screen.findByLabelText('body')
}

function type(label: string, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}

const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))

function editProperty(value: string) {
  const input = screen.getByLabelText('Property value')
  fireEvent.change(input, { target: { value } })
  fireEvent.keyDown(input, { key: 'Enter' })
}

describe('PageScreen autosave', () => {
  it('keeps an unsaved body when a property is edited within the debounce', async () => {
    await openPage()
    type('body', 'new body')
    editProperty('done')
    await wait(3_000)
    expect(stored.contentMd).toBe('new body')
    expect(stored.frontmatterRaw).toBe('status: done')
  })

  it('saves text typed while an earlier save is in flight', async () => {
    await openPage()
    let release = () => {}
    onPut = () => new Promise((resolve) => (release = () => resolve(undefined)))
    type('body', 'first')
    await wait(1_100)
    expect(puts).toHaveLength(1)
    type('body', 'second')
    onPut = undefined
    release()
    await wait(3_000)
    expect(stored.contentMd).toBe('second')
  })

  it('does not retry rejected front-matter and keeps it in the draft', async () => {
    await openPage()
    onPut = async () =>
      json({ error: { code: 'VALIDATION', message: 'Front-matter is not valid YAML.' } }, 400)
    fireEvent.keyDown(window, { key: '/', ctrlKey: true })
    type('source', '---\nstatus: [\n---\nnew body')
    await wait(12_000)
    expect(puts).toHaveLength(1)
    expect(screen.getByRole('alert').textContent).toContain('Front-matter is not valid YAML.')
    expect(JSON.parse(localStorage.getItem(`thicket:draft:${PAGE_ID}`) ?? '{}')).toMatchObject({
      frontmatterRaw: 'status: [\n',
      contentMd: 'new body',
    })
  })

  const elsewhere = () => {
    stored = { ...stored, version: stored.version + 1, contentMd: 'their body' }
  }

  it('applies a conflicting property edit after "Keep mine"', async () => {
    await openPage()
    elsewhere()
    editProperty('done')
    await wait(1_000)
    fireEvent.click(screen.getByText('Keep mine'))
    await wait(1_000)
    expect(stored.frontmatterRaw).toBe('status: done')
    expect(stored.contentMd).toBe('their body')
    expect((screen.getByLabelText('body') as HTMLTextAreaElement).value).toBe('their body')
  })

  it('says why a property edit was refused', async () => {
    onPatch = async () => json({ error: { code: 'VALIDATION', message: 'Bad value.' } }, 400)
    await openPage()
    editProperty('done')
    await wait(1_000)
    expect(screen.getByRole('alert').textContent).toContain('Bad value.')
  })

  it('says why "Keep mine" failed', async () => {
    await openPage()
    elsewhere()
    type('body', 'my body')
    await wait(2_000)
    onPut = async () => json({ error: { code: 'VALIDATION', message: 'Too large.' } }, 413)
    fireEvent.click(screen.getByText('Keep mine'))
    await wait(1_000)
    expect(screen.getByRole('alert').textContent).toContain('Too large.')
  })

  it('restores front-matter from a draft', async () => {
    localStorage.setItem(
      `thicket:draft:${PAGE_ID}`,
      JSON.stringify({
        version: stored.version,
        title: 'Doc',
        frontmatterRaw: 'status: kept',
        contentMd: 'old body',
      }),
    )
    await openPage()
    await wait(3_000)
    expect(stored.frontmatterRaw).toBe('status: kept')
  })

  it('does not save a draft of unknown version over the page', async () => {
    localStorage.setItem(
      `thicket:draft:${PAGE_ID}`,
      JSON.stringify({ title: 'Doc', contentMd: 'stale body' }),
    )
    await openPage()
    await wait(3_000)
    expect(puts).toHaveLength(0)
    expect(screen.getByText('This page was changed elsewhere.')).toBeTruthy()
  })

  it('refreshes the properties panel after a source mode edit', async () => {
    await openPage()
    const toggle = () => fireEvent.keyDown(window, { key: '/', ctrlKey: true })
    toggle()
    type('source', '---\nstatus: done\n---\nold body')
    // Leaving saves at once, without waiting for the debounce.
    toggle()
    await wait(100)
    expect(stored.frontmatterRaw).toBe('status: done\n')
    expect(screen.getByLabelText<HTMLInputElement>('Property value').value).toBe('done')
  })

  it('keeps a property edited while source mode is open', async () => {
    await openPage()
    fireEvent.keyDown(window, { key: '/', ctrlKey: true })
    editProperty('done')
    await wait(100)
    const source = screen.getByLabelText<HTMLTextAreaElement>('source')
    expect(source.value).toBe('---\nstatus: done\n---\nold body')
    type('source', `${source.value} and more`)
    await wait(3_000)
    expect(stored.frontmatterRaw).toBe('status: done\n')
    expect(stored.contentMd).toBe('old body and more')
  })

  it('shows the other page after navigating to it', async () => {
    await openPage()
    fireEvent.click(screen.getByText('other page'))
    await wait(100)
    expect(screen.getByLabelText<HTMLTextAreaElement>('body').value).toBe('other body')
  })
})

describe('PageScreen presence banner', () => {
  it('names only the people who are typing', async () => {
    editors = [
      { id: 'a', displayName: 'Reader', editing: false },
      { id: 'b', displayName: 'Writer', editing: true },
    ]
    await openPage()
    expect((await screen.findByTestId('presence-banner')).textContent).toBe(
      'Writer is also editing',
    )
  })
})

describe('PageScreen selection toolbar (R9-F22)', () => {
  it('hides the fixed toolbar when scrolling strands it', async () => {
    await openPage()

    // The editor reports a selection; the toolbar renders near it.
    const report = (editorPropsRef.current as { onSelectionToolbar?: unknown } | null)
      ?.onSelectionToolbar
    expect(typeof report).toBe('function')
    await act(async () => {
      ;(report as (rect: DOMRect, context?: { inTable: boolean }) => void)(
        new DOMRect(100, 200, 80, 16),
        { inTable: false },
      )
    })
    expect(screen.getByTestId('selection-toolbar')).toBeTruthy()

    // The toolbar is fixed and only re-reports on selection change, so a
    // scroll hides it rather than stranding it (R9-F22).
    await act(async () => {
      window.dispatchEvent(new Event('scroll'))
    })
    expect(screen.queryByTestId('selection-toolbar')).toBeNull()
  })
})
