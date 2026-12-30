/**
 * Code-block configuration tests (FE§8.4, V1.1-T15): the picker's language
 * table loads its packs on demand, the config carries Thicket's strings, and
 * fences keep their exact Markdown (known or unknown language, extra info on
 * the fence) through the component-backed view.
 */
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import { buildCodeBlockConfig, codeBlockLanguages } from './code-block'
import { createMilkdown, type ThicketMilkdown } from './create'

/** Looks a description up the way the component's loader does. */
function findLanguage(alias: string) {
  return codeBlockLanguages.find((language) => language.alias.includes(alias.toLowerCase()))
}

async function withEditor<T>(markdown: string, fn: (instance: ThicketMilkdown) => T): Promise<T> {
  const root = document.createElement('div')
  document.body.appendChild(root)
  const instance = await createMilkdown(root, markdown)
  try {
    await new Promise((resolve) => setTimeout(resolve, 0))
    return fn(instance)
  } finally {
    await instance.destroy()
    root.remove()
  }
}

const GO_FENCE = ['```go', 'func main() {}', '```'].join('\n')
const UNKNOWN_FENCE = ['```madeuplang extra="info"', 'hello', '```'].join('\n')

describe('language table', () => {
  it('offers around 20 languages with unique names', () => {
    expect(codeBlockLanguages.length).toBeGreaterThanOrEqual(15)
    expect(codeBlockLanguages.length).toBeLessThanOrEqual(30)
    const names = codeBlockLanguages.map((language) => language.name)
    expect(new Set(names).size).toBe(names.length)
  })

  it('matches the common spellings case-insensitively', () => {
    for (const alias of ['go', 'js', 'ts', 'py', 'yml', 'sh', 'docker']) {
      expect(findLanguage(alias), alias).toBeDefined()
    }
    // The loader lowercases the fence's language before matching.
    expect(findLanguage('Go')).toBeDefined()
  })

  it('loads a language pack on demand', async () => {
    const go = findLanguage('go')
    expect(go?.support).toBeUndefined() // not loaded up front
    const support = await go?.load()
    expect(support?.language.name.toLowerCase()).toBe('go')
  })

  it('loads a legacy stream mode on demand', async () => {
    const bash = findLanguage('bash')
    const support = await bash?.load()
    expect(support).toBeDefined()
  })

  it('never imports a language pack statically', () => {
    // Done-when (V1.1-T15): the initial bundle does not grow by the packs,
    // so no language import may appear as a static import statement.
    const source = readFileSync(
      fileURLToPath(import.meta.url).replace(/\.test\.ts$/, '.ts'),
      'utf8',
    )
    const staticPackImports = source.match(
      /import\s+[^;]*?from\s+'@codemirror\/(?:lang-|legacy-modes)/g,
    )
    expect(staticPackImports).toBeNull()
  })
})

describe('component config', () => {
  it('carries Thicket strings and the language table', () => {
    const config = buildCodeBlockConfig()
    expect(config.languages).toBe(codeBlockLanguages)
    expect(config.searchPlaceholder).toBe('Search languages')
    expect(config.noLanguageText).toBe('No language')
    expect(config.copyText).toBe('Copy')
    expect(config.extensions.length).toBeGreaterThan(0)
  })
})

describe('code fences through the component view', () => {
  it('renders the fence with the component wrapper and code placeholder', async () => {
    const root = document.createElement('div')
    document.body.appendChild(root)
    const instance = await createMilkdown(root, GO_FENCE)
    try {
      await new Promise((resolve) => setTimeout(resolve, 0))
      // The IntersectionObserver stub never fires, so CodeMirror stays a
      // placeholder in unit tests (test-setup.ts).
      const wrapper = root.querySelector('.milkdown-code-block')
      expect(wrapper).not.toBeNull()
      const code = wrapper?.querySelector('.milkdown-code-block-placeholder code')
      expect(code?.textContent).toBe('func main() {}')
    } finally {
      await instance.destroy()
      root.remove()
    }
  })

  it('keeps the Markdown of a known-language fence byte-identical', async () => {
    await withEditor(GO_FENCE, (instance) => {
      expect(instance.getMarkdown()).toBe(GO_FENCE)
    })
  })

  it('keeps an unknown language and extra fence info byte-identical', async () => {
    await withEditor(UNKNOWN_FENCE, (instance) => {
      expect(instance.getMarkdown()).toBe(UNKNOWN_FENCE)
    })
  })
})
