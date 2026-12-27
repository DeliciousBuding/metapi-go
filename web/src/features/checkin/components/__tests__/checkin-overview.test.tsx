import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { beforeEach, afterEach, describe, it, expect, vi } from 'vitest'

import i18n from '@/i18n/config'

import { CheckinOverview } from '../checkin-overview'

const mocks = vi.hoisted(() => ({
  load: vi.fn(),
  verify: vi.fn(),
  retry: vi.fn(),
  error: vi.fn(),
  warning: vi.fn(),
  success: vi.fn(),
  info: vi.fn(),
}))
vi.mock('@/lib/api', () => ({
  api: {
    getCheckinAccounts: mocks.load,
    reconcileCheckin: mocks.verify,
    retryFailedCheckins: mocks.retry,
  },
}))
vi.mock('@/lib/toast', () => ({ toast: mocks }))

const account = {
  accountId: 5,
  site: 'Site',
  username: 'Reader',
  credential: 'pat',
  protocol: 'new-api',
  day: '2026-12-26',
  status: 'pending',
  lastAttempt: 0,
  verifiedAt: 0,
  attempts: 1,
  nextRetry: 1798293200,
  nextRun: 1798293200,
  readAccess: 'allowed',
  writeAccess: 'unknown',
  totalCheckins: 3,
  totalQuota: 5000,
  records: [{ date: '2026-12-24', quota: 1000 }],
  missed: ['2026-12-25'],
  canRetry: false,
  canReconcile: true,
}
function draw() {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  const onFocusChange = vi.fn()
  render(
    <QueryClientProvider client={client}>
      <CheckinOverview focus='' onFocusChange={onFocusChange} />
    </QueryClientProvider>
  )
  return onFocusChange
}
beforeEach(async () => {
  vi.resetAllMocks()
  await i18n.changeLanguage('en')
})
afterEach(cleanup)

describe('Check-in account status', () => {
  it('formats verified dates and awarded quota in the Chinese UI', async () => {
    await i18n.changeLanguage('zhCN')
    mocks.load.mockResolvedValue({
      items: [{ ...account, verifiedAt: 1798293000, lastAttempt: 1798292900 }],
      automatic: true,
      maxAttempts: 3,
    })
    draw()
    fireEvent.click(await screen.findByText(/上游记录与权限/))
    expect(screen.getByText('+1,000')).toBeVisible()
    expect(screen.getByText(/上次核验/)).toHaveTextContent('2026')
  })
  it('only verifies a pending result and shows upstream history', async () => {
    mocks.load.mockResolvedValue({
      items: [account],
      automatic: true,
      maxAttempts: 3,
    })
    mocks.verify.mockResolvedValue({ success: true, status: 'confirmed' })
    const filter = draw()
    expect(screen.getByRole('status')).toHaveTextContent('Loading')
    expect(await screen.findByText('Unconfirmed')).toBeVisible()
    expect(
      screen.getByRole('button', { name: /Retry failed accounts/ })
    ).toBeDisabled()
    fireEvent.click(screen.getByText(/Upstream history/))
    expect(screen.getByText('2026-12-24')).toBeVisible()
    expect(screen.getByText(/2026-12-25/)).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: /Needs attention/ }))
    expect(filter).toHaveBeenCalledWith('attention')
    fireEvent.click(screen.getByRole('button', { name: /Verify Reader/ }))
    await waitFor(() => expect(mocks.verify).toHaveBeenCalledWith(5))
    await waitFor(() => expect(mocks.load).toHaveBeenCalledTimes(2))
    expect(mocks.retry).not.toHaveBeenCalled()
  })
  it('reports partial failures and rejects malformed retry summaries', async () => {
    mocks.load.mockResolvedValue({
      items: [{ ...account, status: 'failed', canRetry: true }],
      automatic: true,
      maxAttempts: 3,
    })
    mocks.retry
      .mockResolvedValueOnce({
        success: false,
        summary: { total: 1, failed: 1, success: 0, skipped: 0 },
      })
      .mockResolvedValueOnce({ success: true, summary: {} })
    draw()
    const retry = await screen.findByRole('button', {
      name: /Retry failed accounts \(1\)/,
    })
    fireEvent.click(retry)
    await waitFor(() => expect(mocks.warning).toHaveBeenCalledOnce())
    await waitFor(() => expect(retry).toBeEnabled())
    fireEvent.click(retry)
    await waitFor(() => expect(mocks.error).toHaveBeenCalledOnce())
    expect(mocks.success).not.toHaveBeenCalled()
  })
  it('distinguishes invalid data from an empty list and allows refresh', async () => {
    mocks.load
      .mockResolvedValueOnce({ items: [{}] })
      .mockResolvedValue({ items: [], automatic: false, maxAttempts: 3 })
    draw()
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load')
    fireEvent.click(screen.getByRole('button', { name: /Refresh/ }))
    expect(await screen.findByText('No matching accounts.')).toBeVisible()
    expect(screen.getByText(/Automatic check-in is off/)).toBeVisible()
  })
})
