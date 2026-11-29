import { useQuery } from '@tanstack/react-query'
import { ChevronDown, Route, Search } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { ModelPicker } from '@/components/common/model-picker'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Spinner } from '@/components/ui/spinner'
import {
  admissionAnchorField,
  downstreamKeysQueryKeys,
  type DownstreamKeysResponse,
  KeyContextAdmissionResult,
} from '@/features/downstream-keys'
import { useModels } from '@/features/models'
import { api, type KeyContextDecisionResponse } from '@/lib/api'
import { assertBusinessOk } from '@/lib/assert-business-ok'

import { routeCheckEndpoints } from '../lib/route-check-endpoints'
import type { RouteDecision } from '../types'
import { RouteDecisionResult } from './route-decision-result'

const ROUTE_CHECK_ENDPOINT_ITEMS = routeCheckEndpoints.map(
  ([value, label]) => ({
    value,
    label,
  })
)

export type RouteWorkspaceFilters = {
  workspaceModel: string
  workspaceEndpoint: string
  workspaceKeyId: string
  workspaceClientIp: string
}

type RouteWorkspaceProps = {
  filters: RouteWorkspaceFilters
  onFiltersChange: (filters: Partial<RouteWorkspaceFilters>) => void
  onOpenRoute: (routeId: number) => void
  onOpenKeyLogs: (keyId: number) => void
  onOpenKeyEdit: (keyId: number, locateField: string | null) => void
  onEditRoute?: (id: number) => void
}

export function RouteWorkspace({
  filters,
  onFiltersChange,
  onOpenRoute,
  onOpenKeyLogs,
  onOpenKeyEdit,
  onEditRoute,
}: RouteWorkspaceProps) {
  const { t } = useTranslation()
  const urlModel = filters.workspaceModel || ''
  const urlEndpoint = filters.workspaceEndpoint || routeCheckEndpoints[0][0]
  const urlKeyId = filters.workspaceKeyId || 'none'
  const urlClientIp = filters.workspaceClientIp || ''
  const [model, setModel] = useState(urlModel)
  const [endpoint, setEndpoint] = useState(urlEndpoint)
  const [keyId, setKeyId] = useState(urlKeyId)
  const [clientIp, setClientIp] = useState(urlClientIp)
  const [open, setOpen] = useState(Boolean(filters.workspaceModel))

  // Sync URL-owned workspace filters into the draft inputs in a single pass
  // (instead of 4 separate state-sync effects) when external navigation updates them.
  useEffect(() => {
    setModel(urlModel)
    setEndpoint(urlEndpoint)
    setKeyId(urlKeyId)
    setClientIp(urlClientIp)
  }, [urlModel, urlEndpoint, urlKeyId, urlClientIp])

  const modelsQuery = useModels()
  const keysQuery = useQuery({
    queryKey: downstreamKeysQueryKeys.list(),
    queryFn: async () =>
      (await api.getDownstreamApiKeys()) as DownstreamKeysResponse,
    staleTime: 60 * 1000,
  })

  const submittedModel = (filters.workspaceModel || '').trim()
  const submittedEndpoint =
    filters.workspaceEndpoint || routeCheckEndpoints[0][0]
  const selectedKeyId =
    filters.workspaceKeyId && filters.workspaceKeyId !== 'none'
      ? Number(filters.workspaceKeyId)
      : null
  const submittedClientIp = (filters.workspaceClientIp || '').trim()

  const adminQuery = useQuery({
    queryKey: [
      'routes',
      'workspace',
      'admin',
      submittedModel,
      submittedEndpoint,
    ],
    queryFn: async () => {
      const response = await api.getRouteDecision({
        model: submittedModel,
        endpoint: submittedEndpoint,
      })
      return assertBusinessOk<{ decision: RouteDecision }>(
        response,
        'tokenRoutes.preview.failed'
      ).decision
    },
    enabled: submittedModel !== '' && selectedKeyId === null,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const keyContextQuery = useQuery({
    queryKey: [
      'routes',
      'workspace',
      'key-context',
      submittedModel,
      submittedEndpoint,
      selectedKeyId,
      submittedClientIp,
    ],
    queryFn: async () => {
      if (selectedKeyId === null) throw new Error('no key selected')
      const response = await api.getRouteDecisionKeyContext({
        keyId: selectedKeyId,
        model: submittedModel,
        endpoint: submittedEndpoint,
        clientIp: submittedClientIp || undefined,
      })
      return assertBusinessOk<KeyContextDecisionResponse>(
        response,
        'tokenRoutes.preview.failed'
      )
    },
    enabled: submittedModel !== '' && selectedKeyId !== null,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const activeQuery = selectedKeyId === null ? adminQuery : keyContextQuery
  const loadedDecision =
    selectedKeyId === null ? adminQuery.data : keyContextQuery.data?.decision
  const isFetching = activeQuery.isFetching
  const isError = activeQuery.isError
  // A failed explicit recheck must not leave a cached verdict beneath the
  // current input. Saved configuration snapshots remain in the detail sheet.
  const decision = isError ? undefined : loadedDecision
  const keyContext =
    isError || selectedKeyId === null ? undefined : keyContextQuery.data
  const keyEditAnchor = keyContext?.keyContext.admission.blockers.find(
    (blocker) => admissionAnchorField(blocker.dimension, blocker.code) !== null
  )
  const keyEditLocateField = keyEditAnchor
    ? admissionAnchorField(keyEditAnchor.dimension, keyEditAnchor.code)
    : null

  const keyItems = useMemo(() => {
    const items = (keysQuery.data?.items ?? []).map((key) => ({
      value: String(key.id),
      label: key.name || `#${key.id}`,
    }))
    return [
      { value: 'none', label: t('tokenRoutes.workspace.noKey') },
      ...items,
    ]
  }, [keysQuery.data?.items, t])

  const submit = () => {
    const nextModel = model.trim()
    if (!nextModel || isFetching) return
    const nextKeyId = keyId === 'none' ? null : Number(keyId)
    const nextClientIp = clientIp.trim()
    if (
      nextModel === submittedModel &&
      endpoint === submittedEndpoint &&
      nextKeyId === selectedKeyId &&
      (nextKeyId === null || nextClientIp === submittedClientIp)
    ) {
      // URL-owned input did not change, so navigation is a no-op. A fresh
      // explicit check still needs to run the active query exactly once.
      void activeQuery.refetch()
      return
    }
    onFiltersChange({
      workspaceModel: nextModel,
      workspaceEndpoint: endpoint,
      workspaceKeyId: keyId,
      workspaceClientIp: nextClientIp,
    })
  }

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className='rounded-lg border'
    >
      <CollapsibleTrigger className='group focus-visible:outline-ring flex w-full items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-2'>
        <span className='flex min-w-0 items-center gap-2'>
          <Route className='size-4 shrink-0' aria-hidden='true' />
          <span className='min-w-0 truncate'>
            {t('tokenRoutes.workspace.title')}
          </span>
        </span>
        <ChevronDown
          className='size-4 shrink-0 transition-transform group-data-[panel-open]:rotate-180'
          aria-hidden='true'
        />
      </CollapsibleTrigger>
      <CollapsibleContent className='space-y-3 border-t p-3'>
        <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
          <div className='space-y-1.5'>
            <Label htmlFor='route-workspace-model'>
              {t('tokenRoutes.workspace.model')}
            </Label>
            <ModelPicker
              id='route-workspace-model'
              allowCustom
              models={modelsQuery.data ?? []}
              value={model}
              onValueChange={setModel}
              placeholder='gpt-4o'
            />
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='route-workspace-endpoint'>
              {t('tokenRoutes.workspace.endpoint')}
            </Label>
            <Select
              items={ROUTE_CHECK_ENDPOINT_ITEMS}
              value={endpoint}
              onValueChange={(value) => setEndpoint(value ?? endpoint)}
            >
              <SelectTrigger id='route-workspace-endpoint' className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {routeCheckEndpoints.map(([value, label]) => (
                  <SelectItem key={value} value={value}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='route-workspace-key'>
              {t('tokenRoutes.workspace.key')}
            </Label>
            <Select
              items={keyItems}
              value={keyId}
              onValueChange={(value) => setKeyId(value ?? 'none')}
            >
              <SelectTrigger id='route-workspace-key' className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {keyItems.map((item) => (
                  <SelectItem key={item.value} value={item.value}>
                    {item.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className='space-y-1.5'>
            <Label htmlFor='route-workspace-client-ip'>
              {t('tokenRoutes.workspace.clientIp')}
            </Label>
            <Input
              id='route-workspace-client-ip'
              value={clientIp}
              placeholder='203.0.113.10'
              disabled={keyId === 'none'}
              onChange={(event) => setClientIp(event.target.value)}
            />
          </div>
        </div>

        <div className='flex flex-wrap items-center justify-between gap-2'>
          <p className='text-muted-foreground text-xs'>
            {selectedKeyId === null
              ? t('tokenRoutes.workspace.adminBoundary')
              : t('tokenRoutes.workspace.keyBoundary')}
          </p>
          <div className='flex items-center gap-2'>
            {isFetching ? (
              <Spinner className='size-3.5' aria-hidden='true' />
            ) : null}
            <Button
              size='sm'
              variant='outline'
              onClick={submit}
              disabled={!model.trim() || isFetching}
            >
              <Search className='size-4' />
              {t('tokenRoutes.workspace.check')}
            </Button>
          </div>
        </div>

        {isError ? (
          <p role='alert' className='text-destructive text-xs'>
            {t('tokenRoutes.workspace.error')}
          </p>
        ) : null}

        {submittedModel === '' ? (
          <p className='text-muted-foreground text-xs'>
            {t('tokenRoutes.workspace.empty')}
          </p>
        ) : null}

        {(keyContext || decision) && (
          <div className='grid gap-4 border-t pt-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]'>
            <section className='min-w-0 space-y-2'>
              <h3 className='text-sm font-medium'>
                {t('tokenRoutes.workspace.admissionHeading')}
              </h3>
              {keyContext ? (
                <KeyContextAdmissionResult result={keyContext} />
              ) : (
                <div className='bg-muted/30 text-muted-foreground rounded-lg border border-dashed p-3 text-xs'>
                  {t('tokenRoutes.workspace.adminAdmissionNote')}
                </div>
              )}
            </section>

            {decision ? (
              <section className='min-w-0 space-y-2'>
                <div className='flex flex-wrap items-center justify-between gap-2'>
                  <h3 className='text-sm font-medium'>
                    {t('tokenRoutes.workspace.topologyHeading')}
                  </h3>
                  <div className='flex flex-wrap gap-2'>
                    {decision.routeId ? (
                      <Button
                        size='xs'
                        variant='outline'
                        onClick={() => onOpenRoute(decision.routeId as number)}
                      >
                        {t('tokenRoutes.workspace.openRoute')}
                      </Button>
                    ) : null}
                    {selectedKeyId !== null ? (
                      <>
                        <Button
                          size='xs'
                          variant='outline'
                          onClick={() =>
                            onOpenKeyEdit(selectedKeyId, keyEditLocateField)
                          }
                        >
                          {t('tokenRoutes.workspace.editKey')}
                        </Button>
                        <Button
                          size='xs'
                          variant='outline'
                          onClick={() => onOpenKeyLogs(selectedKeyId)}
                        >
                          {t('tokenRoutes.workspace.openLogs')}
                        </Button>
                      </>
                    ) : null}
                  </div>
                </div>
                <RouteDecisionResult
                  decision={decision}
                  onEditRoute={onEditRoute}
                />
              </section>
            ) : null}
          </div>
        )}
      </CollapsibleContent>
    </Collapsible>
  )
}
