// metapi-go/ui — Toaster: the app-wide sonner toast host.
//
// Wires sonner to the metapi theme (light / dark / system) and the hugeicons
// set, and retints each toast variant onto the design-system soft-fill tokens
// (DESIGN.md §2.4 status semantics, §2.6 glass material) via color-mix, so
// toasts stay theme- and preset-aware instead of hard-coding colors.
'use client'

import {
  CheckmarkCircle02Icon,
  InformationCircleIcon,
  Alert02Icon,
  MultiplicationSignCircleIcon,
  Loading03Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useTranslation } from 'react-i18next'
import { Toaster as Sonner, type ToasterProps } from 'sonner'

// CSP fallback (#1035): sonner injects its stylesheet at import time via
// document.createElement("style") and exposes no nonce hook for that path.
// The Go CSP allows the exact injected string by sha256 hash (see
// router/security.go), and bundling the same rules here as a static
// stylesheet guarantees toast styling even if the hash ever drifts or an
// engine does not honor hashes on DOM-inserted styles — the blocked runtime
// injection then only costs a console violation, not the toast UI.
import 'sonner/dist/styles.css'

import { useTheme } from '@/context/theme-provider'

export function Toaster({ containerAriaLabel, ...props }: ToasterProps) {
  const { resolvedTheme } = useTheme()
  const { t } = useTranslation()

  return (
    <Sonner
      theme={resolvedTheme}
      containerAriaLabel={containerAriaLabel ?? t('common.notifications')}
      className='toaster group'
      icons={{
        success: (
          <HugeiconsIcon
            icon={CheckmarkCircle02Icon}
            strokeWidth={2}
            className='size-4'
          />
        ),
        info: (
          <HugeiconsIcon
            icon={InformationCircleIcon}
            strokeWidth={2}
            className='size-4'
          />
        ),
        warning: (
          <HugeiconsIcon
            icon={Alert02Icon}
            strokeWidth={2}
            className='size-4'
          />
        ),
        error: (
          <HugeiconsIcon
            icon={MultiplicationSignCircleIcon}
            strokeWidth={2}
            className='size-4'
          />
        ),
        loading: (
          <HugeiconsIcon
            icon={Loading03Icon}
            strokeWidth={2}
            className='size-4 animate-spin'
          />
        ),
      }}
      style={
        {
          '--normal-bg': 'var(--popover)',
          '--normal-text': 'var(--popover-foreground)',
          '--normal-border': 'var(--border)',
          '--success-bg':
            'color-mix(in oklch, var(--success) 16%, var(--popover))',
          '--success-border':
            'color-mix(in oklch, var(--success) 35%, var(--border))',
          '--success-text': 'var(--success-soft-fg)',
          '--info-bg': 'color-mix(in oklch, var(--info) 16%, var(--popover))',
          '--info-border':
            'color-mix(in oklch, var(--info) 35%, var(--border))',
          '--info-text': 'var(--info-soft-fg)',
          '--warning-bg':
            'color-mix(in oklch, var(--warning) 18%, var(--popover))',
          '--warning-border':
            'color-mix(in oklch, var(--warning) 38%, var(--border))',
          '--warning-text': 'var(--warning-soft-fg)',
          '--error-bg':
            'color-mix(in oklch, var(--destructive) 16%, var(--popover))',
          '--error-border':
            'color-mix(in oklch, var(--destructive) 35%, var(--border))',
          '--error-text': 'var(--destructive-soft-fg)',
          '--border-radius': 'var(--radius)',
        } as React.CSSProperties
      }
      {...props}
    />
  )
}
