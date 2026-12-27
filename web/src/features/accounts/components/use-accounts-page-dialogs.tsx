import { useNavigate, useSearch } from '@tanstack/react-router'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/spinner'
import { ImportWizardDialog } from '@/features/import'

import { type AccountsPageData, useDeleteAccount } from '../api'
import {
  resolveDeepLinkCredentialMode,
  resolveDeepLinkPreselect,
} from '../lib/accounts-deep-link'
import type { Account, CredentialMode } from '../types'
import { AccountDetailSheet } from './account-detail-sheet'
import { AccountFormDialog } from './account-form-dialog'
import { AccountLookup } from './account-lookup'

export function useAccountsPageDialogs(
  accounts: Account[],
  {
    data,
    isLoading,
    isFetching,
    error,
    refetch,
  }: {
    data: AccountsPageData | undefined
    isLoading: boolean
    isFetching: boolean
    error: Error | null
    refetch: () => Promise<unknown>
  }
) {
  const { t } = useTranslation()
  const search = useSearch({ from: '/_authenticated/accounts' })
  const navigate = useNavigate()
  const deleteMutation = useDeleteAccount()
  const [formOpen, setFormOpen] = useState(false)
  const [formMode, setFormMode] = useState<'create' | 'edit'>('create')
  const [editAccount, setEditAccount] = useState<Account | null>(null)
  const [detailOpen, setDetailOpen] = useState(false)
  const [detailAccount, setDetailAccount] = useState<Account | null>(null)
  const [deleteOpen, setDeleteOpen] = useState(false)
  const [deleteAccount, setDeleteAccount] = useState<Account | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [preselectedSiteId, setPreselectedSiteId] = useState<
    number | undefined
  >(undefined)
  const [preselectedCredentialMode, setPreselectedCredentialMode] = useState<
    CredentialMode | undefined
  >(undefined)

  const openCreate = () => {
    setFormMode('create')
    setEditAccount(null)
    setPreselectedSiteId(undefined)
    setPreselectedCredentialMode(undefined)
    setFormOpen(true)
  }

  // Consume the one-shot site → account deep link exactly once: resolve the
  // referenced site against the loaded snapshot, open the create dialog with
  // it preselected (apikey mode when the CTA passed the segment hint), then
  // strip the transient params from the URL so a refetch or remount never
  // reopens the dialog. Waits for the snapshot so a stale or unknown
  // `siteId` falls back safely instead of creating data. The snapshot query
  // is shared with the sites page (10s staleTime), so right after a guided
  // create the cached snapshot may still miss the new site — retry with a
  // refetch (bounded) before treating the id as unknown.
  const deepLinkConsumed = useRef(false)
  const deepLinkRefetchAttempts = useRef(0)
  useEffect(() => {
    if (search.create !== true) {
      deepLinkConsumed.current = false
      deepLinkRefetchAttempts.current = 0
      return
    }
    if (deepLinkConsumed.current || isLoading || isFetching || error || !data)
      return

    if (search.siteId === undefined && data.sites.length === 0) {
      deepLinkConsumed.current = true
      void navigate({ to: '/sites', search: { create: true }, replace: true })
      return
    }

    const stripDeepLink = () => {
      deepLinkConsumed.current = true
      navigate({
        to: '/accounts',
        search: {
          ...search,
          accountId: undefined,
          siteId: undefined,
          create: undefined,
          segment: undefined,
        },
        replace: true,
      })
    }

    const resolvedSiteId = resolveDeepLinkPreselect(
      search.create,
      search.siteId,
      data?.sites ?? []
    )
    if (search.siteId === undefined || resolvedSiteId !== null) {
      const resolvedMode = resolveDeepLinkCredentialMode(search.segment)
      setPreselectedSiteId(resolvedSiteId ?? undefined)
      setPreselectedCredentialMode(resolvedMode ?? undefined)
      setFormMode('create')
      setEditAccount(null)
      setFormOpen(true)
      stripDeepLink()
      return
    }

    // Site missing from the snapshot. Refetch once, a few times max, so a
    // just-created site resolves; an unknown stays silently consumed.
    if (deepLinkRefetchAttempts.current >= 3) {
      stripDeepLink()
      return
    }
    deepLinkRefetchAttempts.current += 1
    void refetch().catch(() => {
      // Fetch failures fall through; the next data change re-runs this
      // effect and eventually the retry bound consumes the link.
    })
  }, [search, isLoading, isFetching, error, data, refetch, navigate])

  // The server page may exclude a newly bound account or a filtered-out row.
  // Only a miss needs the unpaged snapshot. Never change the table filters.
  const targetId =
    !search.create && !isLoading && !isFetching && !error && data
      ? search.accountId
      : undefined
  const target = accounts.find((account) => account.id === targetId)
  const consumedId = useRef<number | undefined>(undefined)
  const consumeAccount = useCallback(
    (account?: Account) => {
      if (!targetId || consumedId.current === targetId) return
      consumedId.current = targetId
      if (account) {
        setDetailAccount(account)
        setDetailOpen(true)
      }
      void navigate({
        to: '/accounts',
        search: { ...search, accountId: undefined },
        replace: true,
      })
    },
    [navigate, search, targetId]
  )
  useEffect(() => {
    if (!search.accountId) consumedId.current = undefined
    if (target) consumeAccount(target)
  }, [search.accountId, target, consumeAccount])

  const openEdit = useCallback((account: Account) => {
    setFormMode('edit')
    setEditAccount(account)
    setFormOpen(true)
  }, [])

  const openDelete = useCallback((account: Account) => {
    setDeleteAccount(account)
    setDeleteOpen(true)
  }, [])
  const openDetail = useCallback((account: Account) => {
    setDetailAccount(account)
    setDetailOpen(true)
  }, [])

  const confirmDelete = async () => {
    if (!deleteAccount) return
    try {
      await deleteMutation.mutateAsync(deleteAccount.id)
      setDeleteOpen(false)
      setDeleteAccount(null)
    } catch {
      // http-client toasted
    }
  }
  return {
    openCreate,
    openEdit,
    openDelete,
    openDetail,
    openImport: () => setImportOpen(true),
    lookup:
      targetId && !target ? (
        <AccountLookup accountId={targetId} onResolved={consumeAccount} />
      ) : null,
    dialogs: (
      <>
        <ImportWizardDialog open={importOpen} onOpenChange={setImportOpen} />

        {/* Create / edit form (Sheet) */}
        <AccountFormDialog
          open={formOpen}
          onOpenChange={setFormOpen}
          mode={formMode}
          account={editAccount}
          sites={data?.sites ?? []}
          initialSiteId={preselectedSiteId}
          initialCredentialMode={preselectedCredentialMode}
        />

        {/* Detail sheet (embeds the tokens sub-module) */}
        <AccountDetailSheet
          account={detailAccount}
          open={detailOpen}
          onOpenChange={setDetailOpen}
          onEdit={openEdit}
        />

        {/* Delete confirmation (Dialog) */}
        <Dialog open={deleteOpen} onOpenChange={setDeleteOpen}>
          <DialogContent>
            <DialogHeader>
              <DialogTitle>{t('accounts.page.deleteTitle')}</DialogTitle>
              <DialogDescription>
                {t('accounts.page.deleteDescription', {
                  name: deleteAccount?.username || `#${deleteAccount?.id}`,
                })}
              </DialogDescription>
            </DialogHeader>
            <DialogFooter>
              <Button
                variant='outline'
                onClick={() => setDeleteOpen(false)}
                disabled={deleteMutation.isPending}
              >
                {t('common.cancel')}
              </Button>
              <Button
                variant='destructive'
                onClick={confirmDelete}
                disabled={deleteMutation.isPending}
              >
                {deleteMutation.isPending && <Spinner />}
                {t('common.delete')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </>
    ),
  }
}
