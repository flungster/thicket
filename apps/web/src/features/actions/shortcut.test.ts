import { describe, expect, it } from 'vitest'
import { MOD_TOKEN, formatShortcut } from './shortcut'

describe('formatShortcut (FE§8.2)', () => {
  it('renders Mod with the platform token', () => {
    expect(formatShortcut('Mod-Shift-H')).toBe(`${MOD_TOKEN} \u21E7 H`)
  })

  it('renders Mod-Alt combinations with the Alt glyph', () => {
    expect(formatShortcut('Mod-Alt-1')).toBe(`${MOD_TOKEN} \u2325 1`)
    expect(formatShortcut('Mod-Alt-C')).toBe(`${MOD_TOKEN} \u2325 C`)
  })

  it('uppercases letter keys', () => {
    expect(formatShortcut('Mod-Shift-b')).toBe(`${MOD_TOKEN} \u21E7 B`)
  })

  it('passes display-ready strings through unchanged', () => {
    expect(formatShortcut('\u2318K')).toBe('\u2318K')
  })
})
