import { cleanup, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { SignupPage } from './signup-page'

/**
 * SignupPage states (M4-T01, API§2.8): the mode from signup-info decides
 * what renders; a bad invite shows one generic message.
 */

const info = vi.hoisted(() => ({
  data: undefined as
    { mode: 'INVITE_ONLY' | 'OPEN' | 'DISABLED'; inviteValid: boolean; email?: string } | undefined,
}))
vi.mock('../api', () => ({
  useSignupInfo: () => ({ data: info.data, isPending: false, isError: false }),
  useSignup: () => ({
    mutate: () => {},
    isPending: false,
  }),
}))

function renderAt(search: string) {
  render(
    <MemoryRouter initialEntries={[`/signup${search}`]}>
      <SignupPage />
    </MemoryRouter>,
  )
}

afterEach(() => {
  cleanup()
  info.data = undefined
})

describe('SignupPage', () => {
  it('says sign-up is disabled and hides the form', () => {
    info.data = { mode: 'DISABLED', inviteValid: false }
    renderAt('')
    expect(screen.getByTestId('signup-disabled').textContent).toContain('Sign-up is disabled')
    expect(screen.queryByTestId('signup-form')).toBeNull()
  })

  it('shows one generic error for an invalid invite', () => {
    info.data = { mode: 'INVITE_ONLY', inviteValid: false }
    renderAt('?invite=bad-token')
    expect(screen.getByTestId('signup-invite-invalid').textContent).toBe(
      'This invite link is not valid.',
    )
    expect(screen.queryByTestId('signup-form')).toBeNull()
  })

  it('asks for an invite in invite-only mode without one', () => {
    info.data = { mode: 'INVITE_ONLY', inviteValid: false }
    renderAt('')
    expect(screen.getByTestId('signup-invite-required')).toBeTruthy()
    expect(screen.queryByTestId('signup-form')).toBeNull()
  })

  it('shows the form in open mode and with a valid invite', () => {
    info.data = { mode: 'OPEN', inviteValid: false }
    renderAt('')
    expect(screen.getByTestId('signup-form')).toBeTruthy()

    cleanup()
    info.data = { mode: 'INVITE_ONLY', inviteValid: true, email: 'carol@example.com' }
    renderAt('?invite=good-token')
    expect(screen.getByTestId('signup-form')).toBeTruthy()
    // An email-restricted invite prefills its address.
    expect((screen.getByLabelText('Email') as HTMLInputElement).value).toBe('carol@example.com')
  })
})
