import { describe, expect, it } from 'vitest'
import { ApiError } from '../../api/client'
import { saveErrorMessage } from './api'

describe('saveErrorMessage', () => {
  it('shows the field reasons of a validation error', () => {
    const err = new ApiError(400, 'VALIDATION_FAILED', 'The request was invalid.', {
      fields: { 'backup.keep': 'backup.keep must be 1-365, got 0' },
    })
    expect(saveErrorMessage(err)).toBe('backup.keep must be 1-365, got 0')
  })

  it('falls back to the message', () => {
    expect(saveErrorMessage(new ApiError(500, 'INTERNAL', 'Something went wrong.'))).toBe(
      'Something went wrong.',
    )
    expect(saveErrorMessage(new Error('x'))).toBe('Could not save.')
  })
})
