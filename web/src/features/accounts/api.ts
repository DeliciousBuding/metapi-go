/**
 * Post-create token sync statuses reported truthfully by the backend
 * (handler/admin/account_tokens_sync.go). `synced`/`empty`/`skipped` are
 * informational; `failed` means partial initialization — the account row is
 * persisted but its upstream tokens did not sync.
 */
type TokenSyncStatus = 'synced' | 'empty' | 'failed' | 'skipped'

export interface VerifyTokenResult {
  tokenType?: string
  modelCount?: number
  models?: unknown[]
  userInfo?: unknown
  balance?: unknown
  apiToken?: string
  apiTokenFound?: boolean
}

interface AccountInitialization {
  checkinStatus?: string
  tokenCount?: number
  tokenSyncStatus?: TokenSyncStatus
  modelRefresh?: {
    success?: boolean
    skipped?: boolean
    refresh?: { modelCount?: number }
  }
}

export interface CreateAccountResult extends AccountInitialization {
  success?: boolean
  tokenType?: string
  modelCount?: number
  id?: number
  items?: Array<{
    id?: number
    status?: 'created' | 'failed'
  }>
}

export interface LoginAccountResult extends AccountInitialization {
  success?: boolean
  account?: { id?: number }
  reusedAccount?: boolean
}

export interface BatchAccountResult {
  successIds?: number[]
  failedItems?: Array<{ id: number; message?: string }>
}

export {
  accountQueryKeys,
  useAccounts,
  useAccountsPage,
  fetchAccountsPage,
  type AccountsPageData,
} from './account-queries'
export {
  useCreateAccount,
  useDeleteAccount,
  useLoginAccount,
  useUpdateAccount,
  resolveCreatedAccountId,
} from './account-mutations'
export { useVerifyAccountToken } from './account-token-verification'
export {
  useRefreshAccount,
  useBatchUpdateAccounts,
  type BatchAccountAction,
} from './account-maintenance'
export {
  useToggleAccountCheckin,
  useToggleAccountPin,
  useToggleAccountStatus,
} from './account-toggles'
