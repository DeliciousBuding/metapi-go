import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { beforeEach, afterEach, describe, it, expect, vi } from 'vitest'

import i18n from '@/i18n/config'

import { checkinRouteSearchSchema } from '../../lib/checkin-schema'
import type { CheckinAccountStatus } from '../../overview'
import { CheckinPage } from '../checkin-page'

const api = vi.hoisted(() => ({
  getCheckinAccounts: vi.fn(),
  getCheckinLogs: vi.fn(),
  getAccountsSnapshot: vi.fn(),
  getSites: vi.fn(),
  reconcileCheckin: vi.fn(),
  triggerCheckin: vi.fn(),
  triggerCheckinAll: vi.fn(),
  retryFailedCheckins: vi.fn(),
}))
const toast = vi.hoisted(() => ({
  error: vi.fn(),
  warning: vi.fn(),
  success: vi.fn(),
  info: vi.fn(),
}))
vi.mock('@/lib/api', () => ({ api }))
vi.mock('@/lib/toast', () => ({ toast }))

const account: CheckinAccountStatus = {
  accountId: 5,
  site: 'Site',
  username: 'Reader',
  credential: 'pat',
  protocol: 'new-api',
  day: '2026-12-26',
  dayTimeZone: 'UTC',
  status: 'pending',
  lastAttempt: 1798292900,
  verifiedAt: 1798293000,
  attempts: 1,
  nextRetry: 1798293200,
  nextRun: 1798293200,
  readAccess: 'allowed',
  writeAccess: 'unknown',
  totalCheckins: 3,
  totalQuota: 5000,
  records: [
    { date: '2026-12-24', quota: 1000 },
    { date: '2026-11-01', quota: 0 },
  ],
  missed: ['2026-12-25'],
  canRetry: false,
  canReconcile: true,
}
const due: CheckinAccountStatus = {
  ...account,
  accountId: 7,
  username: 'Writer',
  status: 'due',
  nextRetry: 0,
}
const failed: CheckinAccountStatus = {
  ...account,
  accountId: 8,
  username: 'Retryable',
  status: 'failed',
  canRetry: true,
  lastFailureCode: 'network_timeout',
}
function overview(...items: Partial<CheckinAccountStatus>[]) {
  return {
    items: items.map((item) => ({ ...account, ...item })),
    automatic: true,
    maxAttempts: 3,
  }
}
const logs = { items: [], total: 0, page: 1, pageSize: 20 }

function draw(href = '/checkin') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const root = createRootRoute()
  const route = createRoute({
    getParentRoute: () => root,
    path: '/checkin',
    component: CheckinPage,
    validateSearch: checkinRouteSearchSchema,
  })
  const accounts = createRoute({
    getParentRoute: () => root,
    path: '/accounts',
  })
  const router = createRouter({
    routeTree: root.addChildren([route, accounts]),
    history: createMemoryHistory({ initialEntries: [href] }),
  })
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  )
  return router
}
beforeEach(async () => {
  vi.resetAllMocks()
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  vi.stubGlobal('matchMedia', (media: string) => ({
    matches: false,
    media,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
  api.getCheckinAccounts.mockResolvedValue(overview(account))
  api.getCheckinLogs.mockResolvedValue(logs)
  api.getAccountsSnapshot.mockResolvedValue({
    accounts: [],
    sites: [{ name: 'demo' }],
  })
  api.getSites.mockResolvedValue([])
  await i18n.changeLanguage('en')
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('Check-in workspace', () => {
  it('loads only the overview, never offers a batch during loading, and links an empty fleet to accounts', async () => {
    let finish!: (result: unknown) => void
    api.getCheckinAccounts.mockReturnValue(
      new Promise((resolve) => {
        finish = resolve
      })
    )
    draw()
    expect(await screen.findByText('Loading check-in status')).toBeVisible()
    expect(screen.queryByText('Run all check-ins')).toBeNull()
    expect(screen.queryByText('Manage accounts')).toBeNull()
    finish({ ...overview(), automatic: false })
    expect(
      await screen.findByRole('button', { name: 'Manage accounts' })
    ).toHaveAttribute('href', '/accounts')
    expect(screen.getByText(/Automatic check-in is off/)).toBeVisible()
    expect(screen.queryByText('Run all check-ins')).toBeNull()
    expect(api.getCheckinAccounts).toHaveBeenCalledOnce()
    expect(api.getCheckinLogs).not.toHaveBeenCalled()
    expect(api.getAccountsSnapshot).not.toHaveBeenCalled()
    expect(api.getSites).not.toHaveBeenCalled()
  })

  it('protects against an invalid overview and retries without presenting a stale action', async () => {
    api.getCheckinAccounts.mockResolvedValueOnce({ items: [{}] })
    draw()
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load')
    expect(screen.queryByText('Run all check-ins')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('Reader')).toBeVisible()
    expect(api.getCheckinAccounts).toHaveBeenCalledTimes(2)
  })

  it('uses only read-back for pending and manual accounts, even alongside a due account', async () => {
    api.getCheckinAccounts.mockResolvedValue(
      overview(
        account,
        {
          ...account,
          status: 'manual',
          siteOrigin: 'https://wallet.example.org',
          accountId: 6,
          username: 'Manual',
        },
        due
      )
    )
    api.reconcileCheckin.mockResolvedValue({ success: true, status: 'pending' })
    draw()
    const verify = await screen.findByRole('button', { name: /Verify Reader/ })
    expect(screen.queryByText('Run all check-ins')).toBeNull()
    expect(screen.queryByText(/Retry failed accounts/)).toBeNull()
    fireEvent.click(verify)
    await waitFor(() => expect(api.getCheckinAccounts).toHaveBeenCalledTimes(2))
    expect(screen.getByRole('link', { name: 'Open site' })).toHaveAttribute(
      'href',
      'https://wallet.example.org'
    )
    const manual = screen.getByRole('button', { name: /Verify Manual/ })
    await waitFor(() => expect(manual).toBeEnabled())
    fireEvent.click(manual)
    await waitFor(() =>
      expect(api.reconcileCheckin.mock.calls).toEqual([[5], [6]])
    )
    expect(api.triggerCheckin).not.toHaveBeenCalled()
    expect(api.triggerCheckinAll).not.toHaveBeenCalled()
  })

  it('keeps an unconfirmed account on read-back when verification fails', async () => {
    api.reconcileCheckin.mockResolvedValue({
      success: false,
      status: 'unknown',
    })
    draw()
    fireEvent.click(
      await screen.findByRole('button', { name: /Verify Reader/ })
    )
    await waitFor(() => expect(toast.error).toHaveBeenCalledOnce())
    expect(api.reconcileCheckin.mock.calls).toEqual([[5]])
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: /Verify Reader/ })
      ).toBeEnabled()
    )
    expect(api.triggerCheckin).not.toHaveBeenCalled()
    expect(api.triggerCheckinAll).not.toHaveBeenCalled()
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('never offers submission for running, disabled or unsupported accounts', async () => {
    api.getCheckinAccounts.mockResolvedValue(
      overview(
        { status: 'running' },
        { status: 'disabled', accountId: 6 },
        { status: 'unsupported', accountId: 7 }
      )
    )
    draw()
    expect(await screen.findByText('Running')).toBeVisible()
    expect(screen.queryByText('Check in now')).toBeNull()
    expect(screen.queryByText('Run all check-ins')).toBeNull()
    expect(screen.queryByText('Verify')).toBeNull()
  })

  it('submits the deep-linked account and waits for its new status before enabling another action', async () => {
    let finish!: (result: unknown) => void
    api.getCheckinAccounts
      .mockResolvedValueOnce(overview(account, due))
      .mockReturnValue(
        new Promise((resolve) => {
          finish = resolve
        })
      )
    api.triggerCheckin.mockResolvedValue({
      id: 7,
      success: true,
      status: 'success',
      reward: '+4',
    })
    const router = draw('/checkin?view=accounts&accountId=7')
    const submit = await screen.findByRole('button', { name: 'Check in now' })
    fireEvent.click(submit)
    await waitFor(() => expect(api.getCheckinAccounts).toHaveBeenCalledTimes(2))
    expect(submit).toBeDisabled()
    finish(overview(account, { ...due, status: 'confirmed' }))
    expect(screen.queryByText('Reader')).toBeNull()
    expect(
      await screen.findByRole('button', { name: 'View rewards' })
    ).toBeVisible()
    expect(api.triggerCheckin.mock.calls).toEqual([[7]])
    expect(api.getCheckinLogs).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: /Show all/ }))
    expect(await screen.findByText('Reader')).toBeVisible()
    expect(router.state.location.search).not.toHaveProperty('accountId')
  })

  it('keeps missing accounts explicit instead of showing a different target', async () => {
    draw('/checkin?view=accounts&accountId=77')
    expect(await screen.findByText('Account #77 was not found.')).toBeVisible()
    expect(screen.queryByText('Reader')).toBeNull()
    expect(screen.queryByText('Run all check-ins')).toBeNull()
  })

  it('shows the latest reason, targets credentials and retry, and retains the attention filter', async () => {
    api.getCheckinAccounts.mockResolvedValue(
      overview({ ...account, status: 'auth' }, failed, due)
    )
    api.triggerCheckin.mockResolvedValue({ success: true, status: 'success' })
    const router = draw('/checkin?view=accounts&focus=attention')
    expect(await screen.findByText('Request timed out')).toBeVisible()
    expect(screen.queryByText('Writer')).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Update credentials' })
    ).toHaveAttribute('href', '/accounts?accountId=5')
    expect(screen.getByRole('button', { name: 'View reason' })).toHaveAttribute(
      'href',
      '/checkin?view=logs&accountId=8'
    )
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(api.triggerCheckin.mock.calls).toEqual([[8]]))
    expect(router.state.location.search).toEqual({
      view: 'accounts',
      focus: 'attention',
    })
  })

  it('reads only recorded months, keeps zero rewards and never invents a missed day', async () => {
    await i18n.changeLanguage('zhCN')
    api.getCheckinAccounts.mockResolvedValue(
      overview({ ...account, status: 'confirmed' })
    )
    draw()
    expect(await screen.findByText('2026-12-26 · UTC')).toBeVisible()
    expect(screen.queryByText('奖励月历')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: '查看奖励' }))
    expect(screen.getByText('+1,000')).toBeVisible()
    expect(screen.getByText('2026-12-25 漏签')).toBeInTheDocument()
    expect(screen.getAllByText(/\d{4}-\d\d-\d\d 漏签/)).toHaveLength(1)
    expect(screen.getByText('2026-12-23 未确认')).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: '上个有记录的月份' }))
    expect(screen.getByText('+0')).toBeVisible()
    expect(screen.getByText('2026-11-01')).toBeVisible()
    expect(screen.queryByText(/\d{4}-\d\d-\d\d 漏签/)).toBeNull()
    expect(api.getCheckinAccounts).toHaveBeenCalledOnce()
  })

  it('shows unknown totals and absent coverage without inferring gaps', async () => {
    api.getCheckinAccounts.mockResolvedValue(
      overview({
        status: 'confirmed',
        records: null,
        missed: null,
        totalQuota: null,
        totalCheckins: null,
      })
    )
    draw()
    fireEvent.click(await screen.findByRole('button', { name: 'View rewards' }))
    expect(screen.getByText('No upstream history available.')).toBeVisible()
    expect(
      screen.getByText('Lifetime check-ins').nextElementSibling
    ).toHaveTextContent('—')
    expect(screen.queryByText('Run all check-ins')).toBeNull()
  })

  it('keeps legacy links on logs, switches without log-only filters, and supports Back', async () => {
    const router = draw('/checkin?accountId=5&status=failed&pageSize=200')
    await waitFor(() =>
      expect(api.getCheckinLogs).toHaveBeenCalledWith(
        expect.objectContaining({ accountId: 5, status: 'failed', limit: 200 })
      )
    )
    expect(api.getCheckinAccounts).not.toHaveBeenCalled()
    expect(api.getAccountsSnapshot).toHaveBeenCalledOnce()
    expect(api.getSites).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByRole('tab', { name: 'Accounts' }))
    expect(await screen.findByText('Reader')).toBeVisible()
    expect(router.state.location.search).toEqual({
      view: 'accounts',
      accountId: 5,
    })
    act(() => router.history.back())
    await waitFor(() =>
      expect(router.state.location.search).toEqual({
        accountId: 5,
        status: 'failed',
        pageSize: 200,
      })
    )
    expect(
      await screen.findByRole('tab', { name: 'Run history', selected: true })
    ).toBeVisible()
  })

  it('shows log load errors in place of controls and retries malformed data', async () => {
    api.getCheckinLogs.mockResolvedValueOnce({ items: null, total: 0 })
    draw('/checkin?view=logs')
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Failed to load check-in records'
    )
    expect(screen.queryByLabelText('Start time')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByLabelText('Start time')).toBeVisible()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(api.getCheckinLogs).toHaveBeenCalledTimes(2)
    expect(
      await screen.findByRole('button', { name: 'Accounts' })
    ).toBeVisible()
  })

  it('runs only failed accounts with pending items and rejects malformed retry results', async () => {
    api.getCheckinAccounts.mockResolvedValue(overview(account, failed))
    api.retryFailedCheckins
      .mockResolvedValueOnce({
        success: false,
        summary: { total: 1, failed: 1, success: 0, skipped: 0 },
      })
      .mockResolvedValue({ success: true, summary: {} })
    draw()
    const retry = await screen.findByRole('button', {
      name: 'Retry failed accounts (1)',
    })
    fireEvent.click(retry)
    await waitFor(() => expect(toast.warning).toHaveBeenCalledOnce())
    await waitFor(() => expect(retry).toBeEnabled())
    fireEvent.click(retry)
    await waitFor(() => expect(toast.error).toHaveBeenCalledOnce())
    expect(api.triggerCheckinAll).not.toHaveBeenCalled()
    expect(toast.success).not.toHaveBeenCalled()
  })

  it.each([true, false])(
    'confirms the global scope, then preserves the outcome (success=%s)',
    async (success) => {
      api.getCheckinAccounts.mockResolvedValue(overview(due, failed))
      api.triggerCheckinAll.mockResolvedValue({
        success,
        summary: {
          total: 2,
          success: success ? 2 : 1,
          failed: success ? 0 : 1,
          skipped: 0,
        },
        results: [
          { AccountID: 7, Result: { Status: 'success' } },
          { AccountID: 8, Result: { Status: success ? 'success' : 'failed' } },
        ],
      })
      const router = draw()
      const button = await screen.findByRole('button', {
        name: 'Run all check-ins',
      })
      fireEvent.click(button)
      const dialog = await screen.findByRole('alertdialog')
      expect(dialog).toHaveTextContent(/every active account/)
      expect(api.triggerCheckinAll).not.toHaveBeenCalled()
      fireEvent.click(
        within(dialog).getByRole('button', { name: 'Run all check-ins' })
      )
      await waitFor(() => expect(api.triggerCheckinAll).toHaveBeenCalledOnce())
      if (success) {
        await waitFor(() => expect(toast.success).toHaveBeenCalledOnce())
        expect(toast.warning).not.toHaveBeenCalled()
      } else {
        expect(
          await screen.findByText(/1 succeeded, 1 failed, 0 skipped/)
        ).toBeVisible()
        expect(toast.warning).toHaveBeenCalledOnce()
        expect(toast.success).not.toHaveBeenCalled()
        fireEvent.click(screen.getByText('Failed in this run'))
        fireEvent.click(screen.getByRole('link', { name: '#8' }))
        await waitFor(() =>
          expect(router.state.location.search).toEqual({
            view: 'accounts',
            accountId: 8,
          })
        )
        expect(
          screen.getByText(/1 succeeded, 1 failed, 0 skipped/)
        ).toBeVisible()
      }
    }
  )
})
