import '@testing-library/jest-dom/vitest'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import '@/i18n/config'

import { AccountsPage } from '../components/accounts-page'
import type { Account } from '../types'

const DEFAULT_SEARCH = { page: 1, pageSize: 20, create: true, siteId: 7 }
const DEFAULT_SNAPSHOT = {
  generatedAt: '',
  accounts: [] as Array<Partial<Account>>,
  sites: [
    {
      id: 7,
      name: 'Primary site',
      url: 'https://primary.example',
      platform: 'openai',
      status: 'active',
    },
  ],
}

const testState = vi.hoisted(() => ({
  search: { page: 1, pageSize: 20, create: true, siteId: 7 } as Record<
    string,
    unknown
  >,
  snapshot: {
    generatedAt: '',
    accounts: [] as Array<Partial<Account>>,
    sites: [
      {
        id: 7,
        name: 'Primary site',
        url: 'https://primary.example',
        platform: 'openai',
        status: 'active',
      },
    ],
  },
  navigate: vi.fn(),
  lookup: vi.fn(),
  isFetching: false,
  error: null as Error | null,
  formOpenCount: 0,
  formSiteIds: [] as Array<number | undefined>,
  previousFormOpen: undefined as boolean | undefined,
  detailSheetProps: null as {
    account: Account | null
    open: boolean
  } | null,
}))

vi.mock('@/components/common/use-probe-history', () => ({
  useProbeHistory: () => ({ data: undefined }),
}))
vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => testState.navigate,
  useSearch: () => testState.search,
}))

vi.mock('@/components/data-table', () => ({
  DataTableBulkActions: () => null,
  DataTablePage: () => null,
  useUrlTableState: () => ({
    globalFilter: '',
    onGlobalFilterChange: vi.fn(),
    columnFilters: [],
    onColumnFiltersChange: vi.fn(),
    filters: { status: '', site: '' },
    pagination: { pageIndex: 0, pageSize: 20 },
    onPaginationChange: vi.fn(),
    ensurePageInRange: vi.fn(),
  }),
  useDataTable: () => ({
    table: {
      getFilteredSelectedRowModel: () => ({ rows: [] }),
      resetRowSelection: vi.fn(),
    },
  }),
}))

vi.mock('@/features/checkin', () => ({
  useCheckinAccount: () => ({ mutateAsync: vi.fn(), isPending: false }),
  notifyCheckinResult: vi.fn(),
}))

vi.mock('@/features/import', () => ({
  ImportWizardDialog: () => null,
}))

vi.mock('../api', () => ({
  useAccounts: testState.lookup,
  useAccountsPage: () => ({
    data: testState.snapshot,
    isLoading: false,
    isFetching: testState.isFetching,
    error: testState.error,
  }),
  useBatchUpdateAccounts: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useDeleteAccount: () => ({ mutateAsync: vi.fn(), isPending: false }),
  useRefreshAccount: () => ({ mutate: vi.fn(), isPending: false }),
  useToggleAccountCheckin: () => ({ mutate: vi.fn(), isPending: false }),
  useToggleAccountPin: () => ({ mutate: vi.fn(), isPending: false }),
  useToggleAccountStatus: () => ({ mutate: vi.fn(), isPending: false }),
}))

vi.mock('../components/account-detail-sheet', () => ({
  AccountDetailSheet: (props: { account: Account | null; open: boolean }) => {
    testState.detailSheetProps = props
    return null
  },
}))

vi.mock('../components/account-form-dialog', () => ({
  AccountFormDialog: (props: { open: boolean; initialSiteId?: number }) => {
    if (props.open && testState.previousFormOpen !== true) {
      testState.formOpenCount += 1
      testState.formSiteIds.push(props.initialSiteId)
    }
    testState.previousFormOpen = props.open
    return null
  },
}))

vi.mock('../components/accounts-columns', () => ({
  useAccountsColumns: () => [],
}))

afterEach(() => cleanup())

beforeEach(() => {
  testState.search = { ...DEFAULT_SEARCH }
  testState.snapshot = {
    ...DEFAULT_SNAPSHOT,
    accounts: [...DEFAULT_SNAPSHOT.accounts],
    sites: [...DEFAULT_SNAPSHOT.sites],
  }
  testState.navigate.mockReset()
  testState.lookup.mockReset()
  testState.isFetching = false
  testState.error = null
  testState.formOpenCount = 0
  testState.formSiteIds.length = 0
  testState.previousFormOpen = undefined
  testState.detailSheetProps = null
})

describe('AccountsPage site create deep link', () => {
  it('opens a blank form once when a general create link has sites', async () => {
    testState.search = { create: true, q: 'alice' }
    const { rerender } = render(<AccountsPage />)
    rerender(<AccountsPage />)
    await waitFor(() => expect(testState.formSiteIds).toEqual([undefined]))
    expect(testState.navigate).toHaveBeenCalledTimes(1)
    expect(testState.navigate).toHaveBeenCalledWith(
      expect.objectContaining({
        to: '/accounts',
        replace: true,
        search: expect.objectContaining({ q: 'alice', create: undefined }),
      })
    )
  })

  it('waits for a successful site list before sending empty installations to site creation', async () => {
    testState.search = { create: true }
    testState.snapshot.sites = []
    testState.isFetching = true
    const { rerender } = render(<AccountsPage />)
    expect(testState.navigate).not.toHaveBeenCalled()
    testState.isFetching = false
    testState.error = new Error('fixture failed')
    rerender(<AccountsPage />)
    expect(testState.navigate).not.toHaveBeenCalled()
    testState.error = null
    rerender(<AccountsPage />)
    await waitFor(() =>
      expect(testState.navigate).toHaveBeenCalledWith({
        to: '/sites',
        search: { create: true },
        replace: true,
      })
    )
    expect(testState.formOpenCount).toBe(0)
  })

  it('opens once with the referenced site and clears transient parameters', async () => {
    const { rerender } = render(<AccountsPage />)

    await waitFor(() => {
      expect(testState.formOpenCount).toBe(1)
    })

    rerender(<AccountsPage />)

    await waitFor(() => {
      expect(testState.formOpenCount).toBe(1)
    })
    expect(testState.formSiteIds).toEqual([7])
    expect(testState.navigate).toHaveBeenCalledTimes(1)
    expect(testState.navigate).toHaveBeenCalledWith(
      expect.objectContaining({
        to: '/accounts',
        replace: true,
        search: expect.objectContaining({
          siteId: undefined,
          create: undefined,
        }),
      })
    )
  })
})

function makeAccount(id: number): Account {
  return {
    id,
    siteId: 7,
    username: `account-${id}`,
    status: 'active',
  } as unknown as Account
}

// Dashboard attention items link `/accounts?accountId=N` for expired /
// low-balance accounts; the page opens the detail sheet once and strips
// the param. Mirrors the channels page's channelId drilldown tests.
describe('AccountsPage account attention deep link', () => {
  it('opens the detail sheet for the referenced account and clears the parameter', async () => {
    testState.search = { page: 1, pageSize: 20, accountId: 3 }
    testState.snapshot.accounts = [makeAccount(3), makeAccount(4)]
    const { rerender } = render(<AccountsPage />)

    await waitFor(() => {
      expect(testState.detailSheetProps?.open).toBe(true)
    })

    rerender(<AccountsPage />)

    await waitFor(() => {
      expect(testState.detailSheetProps?.open).toBe(true)
    })
    expect(testState.detailSheetProps?.account?.id).toBe(3)
    expect(testState.navigate).toHaveBeenCalledTimes(1)
    expect(testState.navigate).toHaveBeenCalledWith(
      expect.objectContaining({
        to: '/accounts',
        replace: true,
        search: expect.objectContaining({ accountId: undefined }),
      })
    )
  })

  it('shows a missing account and clears the link on dismissal', async () => {
    testState.search = { page: 1, pageSize: 20, accountId: 99 }
    testState.snapshot.accounts = [makeAccount(3)]
    testState.lookup.mockReturnValue({
      data: testState.snapshot,
      error: null,
      isFetching: false,
    })

    render(<AccountsPage />)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'could not be found'
    )
    expect(testState.navigate).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))

    await waitFor(() => {
      expect(testState.navigate).toHaveBeenCalled()
    })
    expect(testState.detailSheetProps?.open).toBe(false)
    expect(testState.detailSheetProps?.account).toBeNull()
  })

  it('retries a failed lookup without showing stale data or losing filters', async () => {
    testState.search = { page: 3, q: 'different', accountId: 77 }
    const refetch = vi.fn()
    testState.lookup.mockReturnValue({
      data: { accounts: [makeAccount(77)] },
      error: new Error('lookup failed'),
      isFetching: false,
      refetch,
    })
    const { rerender } = render(<AccountsPage />)
    expect(testState.detailSheetProps?.open).toBe(false)
    expect(testState.navigate).not.toHaveBeenCalled()
    fireEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    expect(refetch).toHaveBeenCalledTimes(1)
    testState.lookup.mockReturnValue({
      data: { accounts: [makeAccount(77)] },
      isFetching: false,
      error: null,
    })
    rerender(<AccountsPage />)
    await waitFor(() =>
      expect(testState.detailSheetProps?.account?.id).toBe(77)
    )
    expect(testState.navigate).toHaveBeenCalledWith({
      to: '/accounts',
      search: { page: 3, q: 'different', accountId: undefined },
      replace: true,
    })
  })

  it('does not navigate when no account deep link is present', async () => {
    testState.search = { page: 1, pageSize: 20 }
    testState.snapshot.accounts = [makeAccount(3)]
    testState.snapshot.sites = []

    render(<AccountsPage />)

    await waitFor(() => {
      expect(testState.detailSheetProps).not.toBeNull()
    })
    expect(testState.navigate).not.toHaveBeenCalled()
    expect(testState.detailSheetProps?.open).toBe(false)
  })
})
