import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { AxiosError } from 'axios'
import { afterEach, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'
import { hasValidAuthSession } from '@/lib/auth-session'
import { apiClient } from '@/lib/http-client'

import { LoginForm } from '../login-form'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))

const originalAdapter = apiClient.defaults.adapter
const originalLanguage = i18n.language
afterEach(async () => {
  cleanup()
  navigate.mockClear()
  apiClient.defaults.adapter = originalAdapter
  await i18n.changeLanguage(originalLanguage)
})

it.each([
  ['en', 'authCrossSiteRejected', '', 'errors.auth.crossSiteRejected'],
  [
    'zhCN',
    'authCrossSiteRejected',
    'httpsProxySchemeMismatch',
    'errors.auth.httpsProxySchemeMismatch',
  ],
  ['en', 'authIpBlocked', '', 'errors.login.ipNotAllowed'],
  ['en', 'authInvalidToken', '', 'errors.login.invalidToken'],
  ['en', 'unknownCode', '', 'errors.login.failed'],
])(
  'shows the %s login diagnostic for a 403 with %s',
  async (language, errorCode, reason, key) => {
    await i18n.changeLanguage(language)
    const client = new QueryClient()
    apiClient.defaults.adapter = async (config) => {
      throw new AxiosError('Forbidden', 'ERR_BAD_REQUEST', config, undefined, {
        config,
        status: 403,
        statusText: 'Forbidden',
        headers: {},
        data: { errorCode, reason, error: 'Untranslated upstream detail' },
      })
    }
    render(
      <QueryClientProvider client={client}>
        <LoginForm />
      </QueryClientProvider>
    )

    fireEvent.change(screen.getByLabelText(i18n.t('auth.login.tokenLabel')), {
      target: { value: 'fixture-admin-token' },
    })
    fireEvent.click(
      screen.getByRole('button', { name: i18n.t('auth.login.submit') })
    )

    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toBe(i18n.t(key))
    expect(
      screen
        .getByLabelText(i18n.t('auth.login.tokenLabel'))
        .getAttribute('aria-invalid')
    ).toBe(String(errorCode === 'authInvalidToken'))
    expect(hasValidAuthSession()).toBe(false)
    expect(navigate).not.toHaveBeenCalled()
    client.clear()
  }
)
