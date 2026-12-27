import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Cable, RefreshCw, Search, Users, Plus, Puzzle } from 'lucide-react'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { useUpstreamDeletion } from '@/components/common/upstream-deletion'
import { Button } from '@/components/ui/button'
import {
  Empty,
  EmptyContent,
  EmptyDescription,
  EmptyHeader,
  EmptyMedia,
  EmptyTitle,
} from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api } from '@/lib/api'
import type {
  ImportedUpstream,
  ImportedUpstreamInventory,
} from '@/lib/api/imported-upstreams'
import { toast } from '@/lib/toast'
import { useUndoableDelete } from '@/lib/undoable-delete'

import { useUpstreamClock } from '../hooks/use-upstream-clock'
import { upstreamKeys } from '../lib/upstream-config'
import type { UpstreamDetailTab } from '../lib/upstream-view'
import { ChannelPluginManager } from './channel-plugin-manager'
import { UpstreamChoice } from './upstream-choice'
import { UpstreamConnectionCard } from './upstream-connection-card'
import { UpstreamCreateSheet } from './upstream-create-sheet'
import { UpstreamDetailSheet } from './upstream-detail-sheet'

export function ImportedUpstreamsPanel(props: {
  children?: ReactNode
  accountCount?: number
  accountsLoading?: boolean
  forceAccounts?: boolean
  connect?: boolean
  upstreamId?: number
  onIntentConsumed?: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const deletion = useUpstreamDeletion()
  const undoDelete = useUndoableDelete()
  const query = useQuery({
    queryKey: upstreamKeys.all,
    queryFn: api.getImportedUpstreams,
  })
  const [selectedTab, setSelectedTab] = useState<string | null>(null)
  const [search, setSearch] = useState('')
  const [detailId, setDetailId] = useState<number | null>(null)
  const [detailTab, setDetailTab] = useState<UpstreamDetailTab>('connection')
  const [adding, setAdding] = useState<'choose' | 'direct' | null>(null)
  const { connect, upstreamId, onIntentConsumed } = props
  const consumed = useRef(false)
  useEffect(() => {
    if (!connect && !upstreamId) {
      consumed.current = false
      return
    }
    if (consumed.current) return
    if (connect) {
      setAdding('choose')
    } else {
      if (!query.data || query.isError) return
      setSelectedTab('upstreams')
      // Direct IDs are independent of account channel IDs.
      const match = query.data.items.find((item) => item.id === upstreamId)
      if (match) {
        setDetailTab('connection')
        setDetailId(match.id)
      } else toast.error(t('channels.connect.missing'))
    }
    consumed.current = true
    onIntentConsumed?.()
  }, [connect, upstreamId, query.data, query.isError, onIntentConsumed, t])
  const mutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setImportedUpstreamEnabled(id, enabled),
    onSuccess: async (result) => {
      if (!result.success) return
      await queryClient.invalidateQueries({ queryKey: upstreamKeys.all })
      toast.success(t('channels.imported.updated'))
    },
  })
  const items = query.data?.items ?? []
  const members = query.data?.members ?? []
  const now = useUpstreamClock(members)
  const detail = items.find((item) => item.id === detailId)
  async function deleteChannel(item: ImportedUpstream) {
    await deletion.requestDeletion(
      { kind: 'channel', id: item.id, name: item.name },
      (_, commit) => {
        undoDelete<ImportedUpstreamInventory, ImportedUpstream>({
          item,
          queryKey: upstreamKeys.all,
          removeFromCache: (data, deleted) => ({
            ...data,
            items: data.items.filter((row) => row.id !== deleted.id),
          }),
          deleteFn: commit,
          title: t('channels.catalog.deleted', { name: item.name }),
          undoLabel: t('common.undo'),
          errorTitle: t('channels.catalog.deleteError'),
          alsoInvalidate: [['routes']],
        })
        setDetailId(null)
      },
      () => {
        setDetailId(null)
        void queryClient.invalidateQueries({ queryKey: upstreamKeys.all })
      }
    )
  }
  const tab =
    selectedTab ??
    (!props.forceAccounts &&
    !props.accountsLoading &&
    (props.accountCount ?? 0) === 0
      ? 'upstreams'
      : 'accounts')
  const needle = search.trim().toLowerCase()
  const filtered = items.filter((item) =>
    [
      item.name,
      item.provider,
      item.baseUrl,
      ...members
        .filter((member) => member.channelId === item.id)
        .map((member) => member.modelName),
    ].some((value) => value?.toLowerCase().includes(needle))
  )
  return (
    <>
      <Tabs
        value={tab}
        onValueChange={(value) => setSelectedTab(String(value))}
        className='min-h-0 flex-1 gap-3'
      >
        <div className='flex shrink-0 flex-wrap items-center justify-between gap-2 border-b pb-2'>
          <TabsList
            variant='line'
            className='max-w-full shrink-0 gap-2 border-0 pb-0 sm:gap-4 [&>button]:text-xs sm:[&>button]:text-sm'
          >
            <TabsTrigger value='accounts'>
              <Users />
              {t('channels.upstream.accountsTab')}
              <span className='text-muted-foreground text-xs tabular-nums'>
                {props.accountCount ?? 0}
              </span>
            </TabsTrigger>
            <TabsTrigger value='upstreams'>
              <Cable />
              {t('channels.upstream.upstreamsTab')}
              <span className='text-muted-foreground text-xs tabular-nums'>
                {items.length}
              </span>
            </TabsTrigger>
            <TabsTrigger value='plugins'>
              <Puzzle />
              {t('channels.plugins.title')}
            </TabsTrigger>
          </TabsList>
          <Button size='sm' onClick={() => setAdding('choose')}>
            <Plus aria-hidden='true' className='size-4' />
            {t('channels.connect.title')}
          </Button>
        </div>
        <TabsContent value='accounts' className='flex min-h-0 flex-col gap-3'>
          {props.children}
        </TabsContent>
        <TabsContent value='plugins' className='min-h-0 overflow-auto'>
          <ChannelPluginManager />
        </TabsContent>
        <TabsContent value='upstreams' className='flex min-h-0 flex-col gap-3'>
          <div className='flex shrink-0 items-center gap-3'>
            <div className='relative max-w-sm flex-1'>
              <Search
                className='text-muted-foreground absolute top-2.5 left-3 size-4'
                aria-hidden='true'
              />
              <Input
                aria-label={t('channels.upstream.search')}
                placeholder={t('channels.upstream.search')}
                className='pl-9'
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
            </div>
            <Button
              variant='outline'
              size='icon'
              aria-label={t('channels.imported.refresh')}
              disabled={query.isFetching}
              onClick={() => void query.refetch()}
            >
              <RefreshCw className='size-4' />
            </Button>
          </div>
          {query.error && (
            <QueryErrorBanner
              error={query.error}
              messageKey='channels.imported.loadError'
              onRetry={() => query.refetch()}
              isRetrying={query.isFetching}
            />
          )}
          <div
            className='min-h-0 flex-1 overflow-y-auto'
            role='region'
            aria-label={t('channels.imported.region')}
            tabIndex={0}
          >
            <div className='grid gap-3 xl:grid-cols-2'>
              {filtered.map((item) => {
                const bindings = members.filter(
                  (member) => member.channelId === item.id
                )
                return (
                  <UpstreamConnectionCard
                    key={item.id}
                    item={item}
                    members={bindings}
                    now={now}
                    updating={mutation.isPending}
                    onManage={(tab) => {
                      setDetailTab(tab)
                      setDetailId(item.id)
                    }}
                    onToggle={() =>
                      mutation.mutate({ id: item.id, enabled: !item.enabled })
                    }
                  />
                )
              })}
            </div>
            {!filtered.length &&
              (items.length === 0 ? (
                <Empty className='border py-12'>
                  <EmptyHeader>
                    <EmptyMedia variant='icon'>
                      <Cable className='size-5' aria-hidden='true' />
                    </EmptyMedia>
                    <EmptyTitle>{t('channels.upstream.emptyTitle')}</EmptyTitle>
                    <EmptyDescription>
                      {t('channels.upstream.emptyDescription')}
                    </EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent>
                    <Button size='sm' onClick={() => setAdding('direct')}>
                      <Plus aria-hidden='true' className='size-4' />
                      {t('channels.upstream.emptyAction')}
                    </Button>
                  </EmptyContent>
                </Empty>
              ) : (
                <Empty className='py-12'>
                  <EmptyHeader>
                    <EmptyMedia variant='icon'>
                      <Search className='size-5' aria-hidden='true' />
                    </EmptyMedia>
                    <EmptyTitle>{t('channels.upstream.noMatches')}</EmptyTitle>
                    <EmptyDescription>
                      {t('channels.upstream.noMatchesHint')}
                    </EmptyDescription>
                  </EmptyHeader>
                  <EmptyContent>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => setSearch('')}
                    >
                      {t('channels.upstream.clearSearch')}
                    </Button>
                  </EmptyContent>
                </Empty>
              ))}
          </div>
        </TabsContent>
      </Tabs>
      {detail && (
        <UpstreamDetailSheet
          key={detail.id}
          item={detail}
          initialTab={detailTab}
          members={members.filter((member) => member.channelId === detail.id)}
          inventory={query.data}
          onClose={() => setDetailId(null)}
          onDelete={() => void deleteChannel(detail)}
          deleting={deletion.isPending}
        />
      )}
      {deletion.dialog}
      {adding === 'choose' && (
        <UpstreamChoice
          onDirect={() => setAdding('direct')}
          onClose={() => setAdding(null)}
        />
      )}
      {adding === 'direct' && (
        <UpstreamCreateSheet
          onClose={() => setAdding(null)}
          onCreated={(id) => {
            setAdding(null)
            setSelectedTab('upstreams')
            setDetailTab('models')
            setDetailId(id)
          }}
        />
      )}
    </>
  )
}
