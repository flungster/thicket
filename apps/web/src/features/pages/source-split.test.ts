import { describe, expect, it } from 'vitest'
import { joinFile, splitFile } from './source-split'

describe('splitFile/joinFile (markdown.md §2)', () => {
  it('splits a fenced file byte-exactly', () => {
    const file = '---\ntags:\n  - a\n  - b\n---\n# Doc\n\nBody.\n'
    expect(splitFile(file)).toEqual({
      frontmatterRaw: 'tags:\n  - a\n  - b\n',
      contentMd: '# Doc\n\nBody.\n',
    })
    expect(joinFile('tags:\n  - a\n  - b\n', '# Doc\n\nBody.\n')).toBe(file)
    // Values stored before the newline was kept.
    expect(joinFile('tags:\n  - a\n  - b', '# Doc\n\nBody.\n')).toBe(file)
  })

  it('treats everything as body when there is no fence', () => {
    expect(splitFile('Just text.\n')).toEqual({ frontmatterRaw: '', contentMd: 'Just text.\n' })
  })

  it('treats an unterminated fence as body', () => {
    expect(splitFile('---\na: 1\nno closing')).toEqual({
      frontmatterRaw: '',
      contentMd: '---\na: 1\nno closing',
    })
  })

  it('accepts ... as the closing fence', () => {
    expect(splitFile('---\na: 1\n...\nbody\n')).toEqual({
      frontmatterRaw: 'a: 1\n',
      contentMd: 'body\n',
    })
  })

  it('handles a closing fence with no trailing newline', () => {
    expect(splitFile('---\na: 1\n---')).toEqual({ frontmatterRaw: 'a: 1\n', contentMd: '' })
  })

  it('handles an empty body', () => {
    expect(splitFile('---\na: 1\n---\n')).toEqual({ frontmatterRaw: 'a: 1\n', contentMd: '' })
    expect(joinFile('a: 1\n', '')).toBe('---\na: 1\n---\n')
    expect(splitFile('---\n---\nbody')).toEqual({ frontmatterRaw: '', contentMd: 'body' })
  })

  it('keeps an empty front-matter as a bare body', () => {
    expect(joinFile('', 'text')).toBe('text')
  })

  it('round-trips a file with blank lines and comments', () => {
    const file = '---\n# a comment\na: 1\n\nb: [x, y]\n---\n\n# Title\n\ntext\n'
    expect(joinFile(splitFile(file).frontmatterRaw, splitFile(file).contentMd)).toBe(file)
  })
})
