import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ChevronDown, Route, Search } from 'lucide-react'
import { useMemo, useState, type Ref } from 'react'
import { useTranslation } from 'react-i18next'

import { ModelPicker } from '@/components/common/model-picker'
import { Button, buttonVariants } from '@/components/ui/button'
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
import { ModelCallEvidence, useModels } from '@/features/models'
import { api } from '@/lib/api'

import { routeCheckEndpoints } from '../lib/route-check-endpoints'
import { useRouteDecision } from '../route-decisions'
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
  keyTriggerRef?: Ref<HTMLButtonElement>
  onOpenRoute: (routeId: number) => void
  onOpenKeyLogs: (keyId: number) => void
  onOpenKeyEdit: (keyId: number, locateField: string | null) => void
  onEditRoute?: (id: number) => void
}

export function RouteWorkspace(props: RouteWorkspaceProps) {
  // A navigation starts a fresh draft. Editing a draft never updates the URL.
  return <WorkspaceDraft key={JSON.stringify(props.filters)} {...props} />
}

function WorkspaceDraft({
  filters,
  onFiltersChange,
  keyTriggerRef,
  onOpenRoute,
  onOpenKeyLogs,
  onOpenKeyEdit,
  onEditRoute,
}: RouteWorkspaceProps) {
  const { t } = useTranslation()
  const [draft, setDraft] = useState<Partial<RouteWorkspaceFilters>>({})
  const submittedModel = filters.workspaceModel.trim()
  const submittedEndpoint =
    filters.workspaceEndpoint || routeCheckEndpoints[0][0]
  const selectedKeyId = filters.workspaceKeyId
    ? Number(filters.workspaceKeyId)
    : null
  const submittedClientIp =
    selectedKeyId === null ? '' : filters.workspaceClientIp.trim()
  const model = draft.workspaceModel ?? submittedModel
  const endpoint = draft.workspaceEndpoint ?? submittedEndpoint
  const keyId = draft.workspaceKeyId ?? (filters.workspaceKeyId || 'none')
  const clientIp = draft.workspaceClientIp ?? submittedClientIp
  const changed =
    model.trim() !== submittedModel ||
    endpoint !== submittedEndpoint ||
    keyId !== (filters.workspaceKeyId || 'none') ||
    (keyId !== 'none' && clientIp.trim() !== submittedClientIp)
  const [open, setOpen] = useState(Boolean(submittedModel))

  const modelsQuery = useModels()
  const keysQuery = useQuery({
    queryKey: downstreamKeysQueryKeys.list(),
    queryFn: async () =>
      (await api.getDownstreamApiKeys()) as DownstreamKeysResponse,
    staleTime: 60 * 1000,
  })

  const invalidKey =
    selectedKeyId !== null &&
    (!Number.isSafeInteger(selectedKeyId) || selectedKeyId < 1)
  const preview = useRouteDecision(
    submittedModel && !invalidKey
      ? {
          model: submittedModel,
          endpoint: submittedEndpoint,
          keyId: selectedKeyId ?? undefined,
          clientIp: submittedClientIp || undefined,
        }
      : null
  )
  const { isFetching, isError } = preview
  // Neither cached verdicts nor a different input's evidence apply to a draft.
  const result =
    changed || isError || isFetching || invalidKey ? undefined : preview.data
  const decision = result?.decision
  const keyContext = result?.keyResult
  const keyEditAnchor = keyContext?.keyContext.admission.blockers.find(
    (blocker) => admissionAnchorField(blocker.dimension, blocker.code) !== null
  )
  const keyEditLocateField = keyEditAnchor
    ? admissionAnchorField(keyEditAnchor.dimension, keyEditAnchor.code)
    : null

  const keyItems = useMemo(() => {
    const items = (
      keysQuery.isError || !Array.isArray(keysQuery.data?.items)
        ? []
        : keysQuery.data.items
    ).map((key) => ({
      value: String(key.id),
      label: key.name ? `${key.name} · #${key.id}` : `#${key.id}`,
    }))
    if (keyId !== 'none' && !items.some((item) => item.value === keyId)) {
      items.push({
        value: keyId,
        label:
          keyId === 'invalid'
            ? t('tokenRoutes.workspace.invalidKey')
            : `#${keyId}`,
      })
    }
    return [
      { value: 'none', label: t('tokenRoutes.workspace.noKey') },
      ...items,
    ]
  }, [keyId, keysQuery.data?.items, keysQuery.isError, t])

  const submit = () => {
    const nextModel = model.trim()
    if (!nextModel || isFetching) return
    if (keyId === 'invalid') return
    if (!changed) {
      // URL-owned input did not change, so navigation is a no-op. A fresh
      // explicit check still needs to run the active query exactly once.
      void preview.refetch()
      return
    }
    onFiltersChange({
      workspaceModel: nextModel,
      workspaceEndpoint: endpoint,
      workspaceKeyId: keyId === 'none' ? '' : keyId,
      workspaceClientIp: keyId === 'none' ? '' : clientIp.trim(),
    })
  }

  return (
    <Collapsible
      open={open}
      onOpenChange={setOpen}
      className='min-w-0 shrink-0 rounded-lg border'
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
        <div className='grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4 [&>div]:min-w-0'>
          <div className='space-y-1.5'>
            <Label htmlFor='route-workspace-model'>
              {t('tokenRoutes.workspace.model')}
            </Label>
            <ModelPicker
              id='route-workspace-model'
              allowCustom
              models={modelsQuery.data ?? []}
              value={model}
              onValueChange={(value) =>
                setDraft({ ...draft, workspaceModel: value })
              }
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
              onValueChange={(value) =>
                setDraft({ ...draft, workspaceEndpoint: value ?? endpoint })
              }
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
              onValueChange={(value) =>
                setDraft({ ...draft, workspaceKeyId: value ?? 'none' })
              }
            >
              <SelectTrigger
                ref={keyTriggerRef}
                id='route-workspace-key'
                className='w-full min-w-0 overflow-hidden'
              >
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
              onChange={(event) =>
                setDraft({ ...draft, workspaceClientIp: event.target.value })
              }
            />
          </div>
        </div>

        {keysQuery.isError ||
        (keysQuery.isSuccess && !Array.isArray(keysQuery.data?.items)) ? (
          <div
            role='status'
            className='flex flex-wrap items-center gap-2 text-xs'
          >
            {t('tokenRoutes.workspace.keysError')}
            <Button
              variant='outline'
              size='xs'
              onClick={() => void keysQuery.refetch()}
              disabled={keysQuery.isFetching}
            >
              {t('common.retry')}
            </Button>
          </div>
        ) : null}
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <p className='text-muted-foreground text-xs'>
            {keyId === 'none'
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
              disabled={!model.trim() || keyId === 'invalid' || isFetching}
            >
              <Search className='size-4' />
              {t('tokenRoutes.workspace.check')}
            </Button>
          </div>
        </div>

        {keyId === 'invalid' && (
          <p role='alert' className='text-destructive text-xs'>
            {t('tokenRoutes.workspace.invalidKey')}
          </p>
        )}
        {keyId !== 'invalid' && changed && (
          <p role='status' className='text-muted-foreground text-xs'>
            {t('tokenRoutes.workspace.draft')}
          </p>
        )}
        {!changed && isError && (
          <p role='alert' className='text-destructive text-xs'>
            {t('tokenRoutes.workspace.error')}
          </p>
        )}

        {!changed && submittedModel === '' ? (
          <p className='text-muted-foreground text-xs'>
            {t('tokenRoutes.workspace.empty')}
          </p>
        ) : null}

        {decision && (
          <div className='grid min-w-0 grid-cols-1 gap-4 border-t pt-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)]'>
            <section className='min-w-0 space-y-2 [overflow-wrap:anywhere]'>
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
              <div className='flex flex-wrap gap-2'>
                {selectedKeyId !== null && keyContext ? (
                  <>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() =>
                        onOpenKeyEdit(selectedKeyId, keyEditLocateField)
                      }
                    >
                      {t('tokenRoutes.workspace.editKey')}
                    </Button>
                    <Button
                      size='sm'
                      variant='outline'
                      onClick={() => onOpenKeyLogs(selectedKeyId)}
                    >
                      {t('tokenRoutes.workspace.openLogs')}
                    </Button>
                    {keyContext.keyContext.admission.verdict === 'allow' && (
                      <Link
                        to='/downstream-keys'
                        search={() => ({
                          edit: undefined,
                          verify: selectedKeyId,
                          model: submittedModel,
                        })}
                        className={buttonVariants({
                          size: 'sm',
                          variant: 'outline',
                        })}
                      >
                        {t('tokenRoutes.workspace.verify')}
                      </Link>
                    )}
                  </>
                ) : (
                  <Link
                    to='/downstream-keys'
                    className={buttonVariants({
                      size: 'sm',
                      variant: 'outline',
                    })}
                  >
                    {t('downstreamKeys.page.title')}
                  </Link>
                )}
              </div>
              {keyContext?.keyContext.admission.notes?.includes(
                'ipRulesExistButUnchecked'
              ) && (
                <p className='text-warning-soft-fg text-xs'>
                  {t('tokenRoutes.workspace.ipUnchecked')}
                </p>
              )}
              {keyContext?.keyContext.admission.verdict === 'deny' && (
                <p className='text-xs'>{t('tokenRoutes.workspace.denied')}</p>
              )}
              <div className='border-t pt-2'>
                <ModelCallEvidence
                  model={submittedModel}
                  downstreamKeyId={selectedKeyId ?? undefined}
                />
              </div>
            </section>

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
                </div>
              </div>
              {decision.requestedModel !== submittedModel && (
                <p className='text-xs [overflow-wrap:anywhere]'>
                  {t('tokenRoutes.workspace.mapped', {
                    model: submittedModel,
                    mapped: decision.requestedModel,
                  })}
                </p>
              )}
              {selectedKeyId && decision.matched === false ? (
                <p className='text-xs'>
                  {t('tokenRoutes.workspace.noKeyMatch')}
                </p>
              ) : null}
              <RouteDecisionResult
                decision={decision}
                endpoint={submittedEndpoint}
                publicModel={submittedModel}
                onEditRoute={onEditRoute}
              />
            </section>
          </div>
        )}
      </CollapsibleContent>
    </Collapsible>
  )
}
