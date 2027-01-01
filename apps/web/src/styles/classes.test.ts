// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { preprocessCSS, resolveConfig } from 'vite'
import { describe, expect, it } from 'vitest'

const src = join(import.meta.dirname, '..')

/** The class strings of the app: every string literal outside comments. */
function classStrings(): { file: string; text: string }[] {
  return readdirSync(src, { recursive: true, encoding: 'utf8' })
    .filter((file) => /\.tsx?$/.test(file) && !file.includes('.test.'))
    .flatMap((file) => {
      const code = readFileSync(join(src, file), 'utf8')
        .replace(/\/\*[\s\S]*?\*\//g, '')
        .replace(/(^|\s)\/\/.*$/gm, '')
      return [...code.matchAll(/'([^'\n]*)'|"([^"\n]*)"|`([^`]*)`/g)].map((m) => ({
        file,
        text: m[1] ?? m[2] ?? m[3],
      }))
    })
}

describe('Tailwind classes', () => {
  // R10-F10: Tailwind drops a class it does not know without a word, so a
  // misspelled token leaves the element unstyled.
  it('names only colors that exist', async () => {
    const used = new Map<string, string>()
    for (const { file, text } of classStrings()) {
      for (const name of text.split(/[\s${}]+/)) {
        const base = name.replace(/^(?:[a-z-]+:)*/, '')
        if (/^(bg|border|ring|outline|divide|fill|stroke)-[a-z][a-z/0-9-]*$/.test(base))
          used.set(name, file)
      }
    }
    expect(used.size).toBeGreaterThan(10)
    // The app's own build: globals.css through the Tailwind config.
    const globals = join(src, 'styles/globals.css')
    const { code: css } = await preprocessCSS(
      readFileSync(globals, 'utf8'),
      globals,
      await resolveConfig({ logLevel: 'silent' }, 'build'),
    )
    const unknown = [...used].filter(
      ([name]) => !css.includes(`.${name.replace(/[/.:]/g, '\\$&')}`),
    )
    expect(unknown).toEqual([])
  })

  // FE§4: shadows are for floating surfaces only, and those sit on `raised`
  // with the strong border (R10-F11).
  it('gives every floating surface the same chrome', () => {
    const css = readFileSync(join(src, 'styles/globals.css'), 'utf8')
    const rules = [...css.matchAll(/([^{}]+)\{([^{}]*@apply[^{}]*)\}/g)].map((m) => ({
      file: `globals.css ${m[1].replace(/\/\*[\s\S]*?\*\//g, '').trim()}`,
      text: m[2].replace(/;/g, ' '),
    }))
    const floating = [...classStrings(), ...rules].filter(({ text }) =>
      /\bshadow-(?!none)/.test(text),
    )
    expect(floating.length).toBeGreaterThan(5)
    const wrong = floating.filter(({ text }) => {
      const classes = text.split(/\s+/)
      return !['shadow-float', 'bg-raised', 'border-border-strong'].every((c) =>
        classes.includes(c),
      )
    })
    expect(wrong.map(({ file }) => file)).toEqual([])
  })
})
