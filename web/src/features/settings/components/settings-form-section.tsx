// metapi-go/features/settings/components — declarative shell for settings
// sections backed by a dirty-tracked form. Owns the loading card, error card,
// SectionCard chrome, RHF <Form>/<form>, SettingsFormActions footer, and
// FormNavigationGuard so each section renders only its domain fields and
// optional surrounding chrome.

import type { ReactNode } from 'react'
import type { FieldValues, UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { SectionCard } from '@/components/common/section-card'
import { SectionError } from '@/components/common/section-error'
import { SectionSkeleton } from '@/components/common/section-skeleton'
import { Form } from '@/components/ui/form'

import { FormNavigationGuard } from './form-navigation-guard'
import { SettingsFormActions } from './settings-form-actions'

type SettingsFormSectionProps<TValues extends FieldValues> = {
  title: string
  description?: string
  hideHeaderCopy?: boolean
  headerActions?: ReactNode
  loadingStyle?: 'text' | 'skeleton'
  isLoading: boolean
  isError: boolean
  hasData: boolean
  onRetry: () => void
  formId: string
  form: UseFormReturn<TValues, unknown, TValues>
  isDirty: boolean
  isPending: boolean
  onSubmit: (values: TValues) => void
  onReset: () => void
  saveLabel?: string
  /** Optional content rendered inside the card above the <form>. */
  beforeForm?: ReactNode
  /** Optional content rendered inside the card below the <form>. */
  afterForm?: ReactNode
  /** Optional extra control placed before SettingsFormActions in the footer row. */
  footerLeadingAction?: ReactNode
  formClassName?: string
  /** Optional wrapper class around beforeForm + form + afterForm. */
  bodyClassName?: string
  children: ReactNode
}

export function SettingsFormSection<TValues extends FieldValues>({
  title,
  description,
  hideHeaderCopy,
  headerActions,
  loadingStyle = 'text',
  isLoading,
  isError,
  hasData,
  onRetry,
  formId,
  form,
  isDirty,
  isPending,
  onSubmit,
  onReset,
  saveLabel,
  beforeForm,
  afterForm,
  footerLeadingAction,
  formClassName = 'space-y-4',
  bodyClassName,
  children,
}: SettingsFormSectionProps<TValues>) {
  const { t } = useTranslation()

  if (isLoading) {
    if (loadingStyle === 'skeleton') {
      return <SectionSkeleton />
    }
    return (
      <SectionCard title={title} description={description}>
        <p className='text-muted-foreground text-sm'>
          {t('settings.common.loading')}
        </p>
      </SectionCard>
    )
  }

  if (isError || !hasData) {
    return (
      <SectionError
        title={title}
        messageKey='settings.common.loadFailed'
        onRetry={onRetry}
      />
    )
  }

  const actionsRow = (
    <SettingsFormActions
      formId={formId}
      isDirty={isDirty}
      isPending={isPending}
      onReset={onReset}
      saveLabel={saveLabel}
    />
  )

  const content = (
    <>
      {beforeForm}
      <Form {...form}>
        <form
          id={formId}
          onSubmit={form.handleSubmit(onSubmit)}
          className={formClassName}
        >
          {children}
          {footerLeadingAction ? (
            <div className='flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between'>
              {footerLeadingAction}
              {actionsRow}
            </div>
          ) : (
            actionsRow
          )}
        </form>
      </Form>
      {afterForm}
    </>
  )

  return (
    <SectionCard
      title={title}
      description={description}
      hideHeaderCopy={hideHeaderCopy}
      actions={headerActions}
    >
      {bodyClassName ? <div className={bodyClassName}>{content}</div> : content}
      <FormNavigationGuard enabled={isDirty} />
    </SectionCard>
  )
}
