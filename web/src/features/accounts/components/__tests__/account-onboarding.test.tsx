import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'
import { apiClient } from '@/lib/http-client'

import { accountSchema } from '../../types'
import { AccountFormDialog } from '../account-form-dialog'

const navigate = vi.hoisted(() => vi.fn())
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => navigate,
}))

const sites = ['anyrouter', 'sub2api', 'new-api', 'openai'].map(
  (platform, index) => ({
    id: index + 1,
    name: 'Site ' + (index + 1),
    platform,
    url: 'https://fixture.example',
    status: 'active',
  })
)
const adapter = apiClient.defaults.adapter
const send = vi.fn()
let client: QueryClient
beforeEach(async () => {
  await i18n.changeLanguage('en')
  vi.stubGlobal('matchMedia', () => ({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  Element.prototype.scrollIntoView = vi.fn()
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  navigate.mockReset()
  send.mockReset()
  apiClient.defaults.adapter = async (config) => {
    const data =
      config.url === '/api/sites/initialization-presets'
        ? []
        : await send(config.url, config.method, JSON.parse(config.data))
    return { config, status: 200, statusText: 'OK', headers: {}, data }
  }
})
afterEach(() => {
  cleanup()
  client.clear()
  apiClient.defaults.adapter = adapter
  vi.unstubAllGlobals()
})

function create(siteId?: number) {
  const onOpenChange = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <AccountFormDialog
        open
        mode='create'
        initialSiteId={siteId}
        sites={sites}
        onOpenChange={onOpenChange}
      />
    </QueryClientProvider>
  )
  return onOpenChange
}

function enter(label: string | RegExp, value: string) {
  fireEvent.change(screen.getByLabelText(label), { target: { value } })
}
function click(name: string) {
  fireEvent.click(screen.getByRole('button', { name }))
}
async function selectSite(name: string) {
  fireEvent.click(screen.getByRole('combobox', { name: 'Site' }))
  const input = await screen.findByPlaceholderText('Search sites…')
  fireEvent.change(input, { target: { value: name } })
  fireEvent.keyDown(input, { key: 'ArrowDown' })
  fireEvent.keyDown(input, { key: 'Enter' })
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: 'Site' })).toHaveTextContent(
      name
    )
  )
}
function result(label: string) {
  return screen.getByText(label).nextElementSibling?.textContent
}

describe('site-specific credentials', () => {
  it('keeps drafts across sites but excludes hidden credentials and invalid numbers from verification and save', async () => {
    create()
    expect(
      screen.queryByLabelText(
        /Access Token|Refresh Token|User ID|Token expiry|Proxy URL/
      )
    ).toBeNull()
    await selectSite('Site 2')
    enter(/Refresh Token/, 'private-refresh')
    enter(/Token expiry/, '-10')
    expect(screen.queryByLabelText(/User ID/)).toBeNull()
    await selectSite('Site 3')
    enter(/User ID/, '27')
    expect(screen.queryByLabelText(/Refresh Token/)).toBeNull()
    await selectSite('Site 2')
    expect(screen.getByLabelText(/Refresh Token/)).toHaveValue(
      'private-refresh'
    )
    await selectSite('Site 1')
    expect(
      screen.queryByLabelText(/User ID|Refresh Token|Token expiry/)
    ).toBeNull()
    expect(screen.getByRole('tab', { name: 'Personal token' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(screen.getByText(/profile:read/)).toHaveTextContent('wallet:write')
    enter('Personal access token', 'nap_fixture')
    send.mockResolvedValueOnce({ tokenType: 'session' }).mockResolvedValueOnce({
      id: 17,
      tokenType: 'session',
      checkinStatus: 'due',
      tokenSyncStatus: 'synced',
      tokenCount: 2,
      modelRefresh: { success: true, refresh: { modelCount: 7 } },
      accessToken: 'private-response',
    })
    click('Verify')
    expect(await screen.findByText(/Verified the site/)).toHaveAttribute(
      'role',
      'status'
    )
    click('Add account')
    await waitFor(() =>
      expect(
        screen.getByRole('heading', { name: 'Account added #17' })
      ).toHaveFocus()
    )
    expect(send.mock.calls).toEqual([
      [
        '/api/accounts/verify-token',
        'post',
        { siteId: 1, credentialMode: 'session', accessToken: 'nap_fixture' },
      ],
      [
        '/api/accounts',
        'post',
        {
          siteId: 1,
          credentialMode: 'session',
          accessToken: 'nap_fixture',
          status: 'active',
          checkinEnabled: false,
        },
      ],
    ])
    expect(result('Site identity')).toBe('Verified')
    expect(result('Check-in status')).toMatch(/Not checked in today/)
    expect(result('Check-in submission')).toBe('Not verified')
    expect(result('API key sync')).toBe('Synced 2 keys')
    expect(result('Model list')).toBe('Found 7 models')
    expect(result('Model calls')).toBe('Unknown')
    expect(result('Balance')).toBe('Unknown')
    expect(document.body.textContent).not.toMatch(/nap_fixture|private-/)
    click('View check-in status')
    expect(navigate).toHaveBeenCalledWith({
      to: '/checkin',
      search: { view: 'accounts', accountId: 17 },
    })
    click('Configure routes')
    expect(navigate).toHaveBeenCalledWith({
      to: '/token-routes',
      search: { accountId: 17, siteId: 1 },
    })
    expect(send).toHaveBeenCalledTimes(2)
  })

  it('recovers from a password bind error, keeps the exact password and separates sync from the earlier check-in', async () => {
    const onOpenChange = create(1)
    fireEvent.click(await screen.findByRole('tab', { name: 'Password' }))
    expect(screen.getByRole('tab', { name: 'Password' })).toHaveAttribute(
      'aria-selected',
      'true'
    )
    expect(screen.getByLabelText('Password')).toHaveAttribute(
      'type',
      'password'
    )
    expect(screen.queryByRole('switch')).toBeNull()
    enter('Username', 'fixture')
    enter('Password', ' secret ')
    send
      .mockRejectedValueOnce(new Error('fixture failure'))
      .mockResolvedValueOnce({
        account: { id: 22, accessToken: 'hidden', balance: 0 },
        success: true,
        reusedAccount: true,
        checkinStatus: 'confirmed',
        tokenSyncStatus: 'failed',
        tokenSyncMessage: 'hidden',
        modelRefresh: { success: false, refresh: { modelCount: 0 } },
      })
    click('Add account')
    expect(await screen.findByRole('alert')).toHaveTextContent('retry')
    await waitFor(() => expect(screen.getByLabelText('Password')).toHaveFocus())
    expect(screen.getByLabelText('Password')).toHaveValue(' secret ')
    click('Add account')
    await screen.findByRole('heading', {
      name: 'Account session refreshed #22',
    })
    expect(onOpenChange).not.toHaveBeenCalled()
    expect(send).toHaveBeenCalledTimes(2)
    expect(send).toHaveBeenLastCalledWith('/api/accounts/login', 'post', {
      siteId: 1,
      username: 'fixture',
      password: ' secret ',
    })
    expect(result('Check-in status')).toMatch(/Already checked in today/)
    expect(result('Check-in submission')).toBe('Not verified')
    expect(result('API key sync')).toMatch(/Sync failed/)
    expect(result('Model list')).toMatch(/Refresh failed/)
    expect(document.body.textContent).not.toMatch(/hidden|secret/)
    click('Manage account and keys')
    expect(onOpenChange).toHaveBeenCalledWith(false)
    expect(navigate.mock.calls[0][0].search({ page: 2 })).toEqual({
      page: 2,
      accountId: 22,
    })
  })

  it('does not promise identity, check-in or model access for a skipped key import', async () => {
    create(1)
    fireEvent.click(await screen.findByRole('tab', { name: 'API Key' }))
    expect(screen.getByText(/cannot sign in/)).toBeVisible()
    expect(screen.queryByRole('switch', { name: 'Enable check-in' })).toBeNull()
    enter('API Key', 'fixture-key')
    fireEvent.click(screen.getByRole('switch', { name: 'Skip model fetch' }))
    send.mockResolvedValueOnce({
      id: 23,
      tokenType: 'apikey',
      tokenSyncStatus: 'skipped',
      checkinStatus: 'unsupported',
      modelCount: 0,
      modelRefresh: { success: true, skipped: true },
    })
    click('Add account')
    await screen.findByRole('heading', { name: 'Account added #23' })
    expect(result('Site identity')).toBe('API key only')
    expect(result('Check-in status')).toBe('Not supported')
    expect(
      screen.queryByRole('button', { name: 'View check-in status' })
    ).toBeNull()
    expect(result('API key sync')).toBe('Skipped')
    expect(result('Model list')).toBe('Skipped')
    expect(result('Model calls')).toBe('Unknown')
    expect(send).toHaveBeenCalledTimes(1)
  })

  it.each([
    ['auth', /Access denied/],
    ['pending', /earlier submission/],
    ['legacy', /no status check/],
    ['future-value', /Unknown/],
    [undefined, /Unknown/],
  ])(
    'keeps %s independent of identity and never turns missing counts into zero',
    async (checkinStatus, expected) => {
      create(1)
      await screen.findByLabelText('Personal access token')
      enter('Personal access token', 'nap_fixture')
      send.mockResolvedValueOnce({
        id: 19,
        tokenType: 'session',
        checkinStatus,
        tokenSyncStatus: 'synced',
        modelRefresh: { success: true },
      })
      click('Add account')
      await screen.findByRole('heading', { name: 'Account added #19' })
      expect(result('Site identity')).toBe('Verified')
      expect(result('Check-in status')).toMatch(expected)
      expect(result('Check-in submission')).toBe('Not verified')
      expect(result('API key sync')).toBe('Unknown')
      expect(result('Model list')).toBe('Unknown')
      expect(send).toHaveBeenCalledTimes(1)
    }
  )

  it('keeps an unconfirmed creation editable and accepts a later explicit retry', async () => {
    create(1)
    const token = await screen.findByLabelText('Personal access token')
    enter('Personal access token', 'nap_fixture')
    send
      .mockResolvedValueOnce({ success: true, id: -1 })
      .mockResolvedValueOnce({
        id: 31,
        tokenType: 'session',
        checkinStatus: 'unsupported',
        tokenSyncStatus: 'empty',
      })
    click('Add account')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Check the account list'
    )
    await waitFor(() => expect(token).toHaveFocus())
    expect(token).toHaveValue('nap_fixture')
    expect(send).toHaveBeenCalledTimes(1)
    click('Add account')
    await screen.findByRole('heading', { name: 'Account added #31' })
    expect(result('API key sync')).toMatch(/No upstream keys/)
    expect(
      screen.queryByRole('button', { name: 'View check-in status' })
    ).toBeNull()
    expect(send).toHaveBeenCalledTimes(2)
  })

  it('focuses an invalid visible user id instead of verifying a different identity', async () => {
    create(3)
    const userId = await screen.findByLabelText(/User ID/)
    enter('Access Token / Cookie', 'fixture')
    enter(/User ID/, '-1')
    click('Verify')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'positive whole number'
    )
    expect(userId).toHaveFocus()
    expect(send).not.toHaveBeenCalled()
  })

  it('keeps verification errors local, focuses the credential and handles an unexpected response safely', async () => {
    create(1)
    const input = await screen.findByLabelText('Personal access token')
    enter('Personal access token', 'fixture-pat')
    send
      .mockRejectedValueOnce({
        response: { status: 400, data: { error: 'echo fixture-pat' } },
      })
      .mockResolvedValueOnce({ tokenType: 'apikey' })
      .mockResolvedValueOnce({ tokenType: 'session' })
    click('Verify')
    expect(await screen.findByRole('alert')).not.toHaveTextContent(
      'fixture-pat'
    )
    expect(input).toHaveFocus()
    click('Retry verification')
    expect(await screen.findByRole('alert')).toHaveTextContent('Select API Key')
    click('Retry verification')
    expect(await screen.findByText(/Verified the site/)).toHaveAttribute(
      'role',
      'status'
    )
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('omits untouched credentials and proxy configuration when repairing an existing account', async () => {
    const account = accountSchema.parse({
      id: 14,
      siteId: 1,
      accessToken: 'redacted',
      extraConfig: '{"sub2apiAuth":{"refreshToken":"hidden"}}',
    })
    render(
      <QueryClientProvider client={client}>
        <AccountFormDialog
          open
          mode='edit'
          account={account}
          sites={sites}
          onOpenChange={vi.fn()}
        />
      </QueryClientProvider>
    )
    expect(await screen.findByLabelText('Personal access token')).toHaveValue(
      ''
    )
    enter('Connection name (optional)', 'updated')
    send.mockResolvedValueOnce({ success: true })
    click('Save changes')
    await waitFor(() =>
      expect(send).toHaveBeenCalledWith('/api/accounts/14', 'put', {
        siteId: 1,
        credentialMode: 'session',
        username: 'updated',
        status: 'active',
        checkinEnabled: false,
      })
    )
  })
})
