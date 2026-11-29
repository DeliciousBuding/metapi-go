// metapi-go/features/settings/sections/operations/components — shared dialect
// / connection-string / SSL fields reused by the runtime database section and
// the database migration form.

import { useFormContext } from 'react-hook-form'
import { useTranslation } from 'react-i18next'

import { Checkbox } from '@/components/ui/checkbox'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

type DatabaseTargetFields = {
  dialect: 'sqlite' | 'postgres'
  connectionString: string
  ssl: boolean
}

export function DatabaseTargetFormFields({
  dialect,
  disabled = false,
  dialectLabel,
  connectionLabel,
  connectionPlaceholder,
  connectionHint,
  sslLabel,
  sslHint,
}: {
  dialect: 'sqlite' | 'postgres'
  disabled?: boolean
  dialectLabel: string
  connectionLabel: string
  connectionPlaceholder: string
  connectionHint: string
  sslLabel: string
  sslHint: string
}) {
  const { t } = useTranslation()
  const form = useFormContext<DatabaseTargetFields>()

  return (
    <>
      <FormField
        control={form.control}
        name='dialect'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t(dialectLabel)}</FormLabel>
            <Select
              value={field.value}
              disabled={disabled}
              onValueChange={(value) => {
                field.onChange(value)
                if (value === 'sqlite') {
                  form.setValue('ssl', false, { shouldDirty: true })
                }
              }}
            >
              <FormControl>
                <SelectTrigger>
                  <SelectValue>
                    {(selected) => {
                      if (selected === 'sqlite') return 'SQLite'
                      if (selected === 'postgres') return 'PostgreSQL'
                      return ''
                    }}
                  </SelectValue>
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                <SelectItem value='sqlite'>SQLite</SelectItem>
                <SelectItem value='postgres'>PostgreSQL</SelectItem>
              </SelectContent>
            </Select>
            <FormMessage />
          </FormItem>
        )}
      />
      <FormField
        control={form.control}
        name='connectionString'
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t(connectionLabel)}</FormLabel>
            <FormControl>
              <Input
                {...field}
                value={field.value ?? ''}
                className='font-mono'
                // Infrastructure DSN, not a user credential — WCAG 1.3.5
                // input purposes do not apply, and 'off' keeps password
                // managers from capturing or autofilling connection strings.
                autoComplete='off'
                spellCheck={false}
                disabled={disabled}
                placeholder={connectionPlaceholder}
              />
            </FormControl>
            <FormDescription>{t(connectionHint)}</FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />
      {dialect === 'postgres' ? (
        <FormField
          control={form.control}
          name='ssl'
          render={({ field }) => (
            <FormItem className='flex flex-row items-start gap-3 rounded-lg border p-3'>
              <FormControl>
                <Checkbox
                  checked={field.value}
                  disabled={disabled}
                  onCheckedChange={field.onChange}
                />
              </FormControl>
              <div className='space-y-1'>
                <FormLabel className='cursor-pointer'>{t(sslLabel)}</FormLabel>
                <FormDescription>{t(sslHint)}</FormDescription>
              </div>
            </FormItem>
          )}
        />
      ) : null}
    </>
  )
}
