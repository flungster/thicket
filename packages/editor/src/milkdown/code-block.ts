/**
 * Configuration for the Milkdown code-block component (FE§8.4, V1.1-T15):
 * about 20 common languages, each CodeMirror pack pulled in with a dynamic
 * import only when a fence first uses it, so the initial bundle stays flat.
 * An unlisted language keeps its name in the Markdown and renders without
 * highlighting.
 */
import {
  HighlightStyle,
  LanguageDescription,
  LanguageSupport,
  StreamLanguage,
  syntaxHighlighting,
} from '@codemirror/language'
import { tags as t } from '@lezer/highlight'
import { defaultConfig } from '@milkdown/kit/component/code-block'
import type { CodeBlockConfig } from '@milkdown/kit/component/code-block'

/**
 * The languages the picker offers. Aliases are matched case-insensitively;
 * `LanguageDescription.of` adds the lowercased name automatically.
 */
export const codeBlockLanguages: LanguageDescription[] = [
  LanguageDescription.of({
    name: 'Bash',
    alias: ['sh', 'zsh'],
    load: async () => {
      const { shell } = await import('@codemirror/legacy-modes/mode/shell')
      return new LanguageSupport(StreamLanguage.define(shell))
    },
  }),
  LanguageDescription.of({
    name: 'C++',
    alias: ['cpp'],
    load: async () => (await import('@codemirror/lang-cpp')).cpp(),
  }),
  LanguageDescription.of({
    name: 'CSS',
    load: async () => (await import('@codemirror/lang-css')).css(),
  }),
  LanguageDescription.of({
    name: 'Dockerfile',
    alias: ['docker'],
    load: async () => {
      const { dockerFile } = await import('@codemirror/legacy-modes/mode/dockerfile')
      return new LanguageSupport(StreamLanguage.define(dockerFile))
    },
  }),
  LanguageDescription.of({
    name: 'Go',
    alias: ['golang'],
    load: async () => (await import('@codemirror/lang-go')).go(),
  }),
  LanguageDescription.of({
    name: 'HTML',
    load: async () => (await import('@codemirror/lang-html')).html(),
  }),
  LanguageDescription.of({
    name: 'Java',
    load: async () => (await import('@codemirror/lang-java')).java(),
  }),
  LanguageDescription.of({
    name: 'JavaScript',
    alias: ['js', 'node'],
    load: async () => (await import('@codemirror/lang-javascript')).javascript(),
  }),
  LanguageDescription.of({
    name: 'JSON',
    load: async () => (await import('@codemirror/lang-json')).json(),
  }),
  LanguageDescription.of({
    name: 'JSX',
    load: async () => (await import('@codemirror/lang-javascript')).javascript({ jsx: true }),
  }),
  LanguageDescription.of({
    name: 'Markdown',
    alias: ['md'],
    load: async () => (await import('@codemirror/lang-markdown')).markdown(),
  }),
  LanguageDescription.of({
    name: 'Python',
    alias: ['py'],
    load: async () => (await import('@codemirror/lang-python')).python(),
  }),
  LanguageDescription.of({
    name: 'Ruby',
    load: async () => {
      const { ruby } = await import('@codemirror/legacy-modes/mode/ruby')
      return new LanguageSupport(StreamLanguage.define(ruby))
    },
  }),
  LanguageDescription.of({
    name: 'Rust',
    alias: ['rs'],
    load: async () => (await import('@codemirror/lang-rust')).rust(),
  }),
  LanguageDescription.of({
    name: 'SQL',
    load: async () => (await import('@codemirror/lang-sql')).sql(),
  }),
  LanguageDescription.of({
    name: 'TOML',
    load: async () => {
      const { toml } = await import('@codemirror/legacy-modes/mode/toml')
      return new LanguageSupport(StreamLanguage.define(toml))
    },
  }),
  LanguageDescription.of({
    name: 'TypeScript',
    alias: ['ts'],
    load: async () =>
      (await import('@codemirror/lang-javascript')).javascript({ typescript: true }),
  }),
  LanguageDescription.of({
    name: 'TSX',
    load: async () =>
      (await import('@codemirror/lang-javascript')).javascript({
        typescript: true,
        jsx: true,
      }),
  }),
  LanguageDescription.of({
    name: 'XML',
    load: async () => (await import('@codemirror/lang-xml')).xml(),
  }),
  LanguageDescription.of({
    name: 'YAML',
    alias: ['yml'],
    load: async () => (await import('@codemirror/lang-yaml')).yaml(),
  }),
]

/**
 * Token classes styled with the app's design tokens in globals.css (FE§4).
 */
const codeHighlightStyle = HighlightStyle.define([
  { tag: [t.keyword, t.controlKeyword, t.moduleKeyword, t.operatorKeyword], class: 'tok-kw' },
  { tag: [t.string, t.special(t.string), t.escape], class: 'tok-str' },
  { tag: [t.number, t.bool, t.atom], class: 'tok-lit' },
  { tag: t.comment, class: 'tok-com' },
])

/** Inline SVG icons for the block toolbar (sanitized by the component). */
const icons = {
  expand:
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>',
  search:
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>',
  clear:
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6 6 18"/><path d="m6 6 12 12"/></svg>',
  copy: '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>',
}

/** The component's config slice with Thicket's strings, languages and styles. */
export function buildCodeBlockConfig(): CodeBlockConfig {
  return {
    ...defaultConfig,
    extensions: [syntaxHighlighting(codeHighlightStyle)],
    languages: codeBlockLanguages,
    expandIcon: icons.expand,
    searchIcon: icons.search,
    clearSearchIcon: icons.clear,
    searchPlaceholder: 'Search languages',
    noResultText: 'No languages found',
    noLanguageText: 'No language',
    copyText: 'Copy',
    copyIcon: icons.copy,
  }
}
