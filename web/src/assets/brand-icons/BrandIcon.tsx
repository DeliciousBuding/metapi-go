/* eslint-disable react/only-export-components -- icon component co-located with brand helpers */
import {
  useEffect,
  useState,
  useSyncExternalStore,
  type CSSProperties,
} from 'react'

import {
  avatarLetters,
  getBrand,
  getBrandIconUrl,
  normalizeBrandIconKey,
  type BrandInfo,
} from './brandRegistry.js'

export { getBrand } from './brandRegistry.js'

// Module-level shared observer for `data-theme` so a 100-row table mounts ONE
// MutationObserver instead of N per-cell observers.
const themeListeners = new Set<() => void>()
let sharedThemeObserver: MutationObserver | null = null

function getDarkThemeSnapshot(): boolean {
  if (typeof document === 'undefined') return false
  return document.documentElement.getAttribute('data-theme') === 'dark'
}

function getServerDarkThemeSnapshot(): boolean {
  return false
}

function subscribeDarkTheme(listener: () => void): () => void {
  themeListeners.add(listener)
  if (
    sharedThemeObserver === null &&
    typeof document !== 'undefined' &&
    typeof MutationObserver !== 'undefined'
  ) {
    sharedThemeObserver = new MutationObserver(() => {
      for (const callback of themeListeners) callback()
    })
    sharedThemeObserver.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    })
  }
  return () => {
    themeListeners.delete(listener)
    if (themeListeners.size === 0 && sharedThemeObserver !== null) {
      sharedThemeObserver.disconnect()
      sharedThemeObserver = null
    }
  }
}

/**
 * Tracks the active theme so brand glyphs can pick the matching dark/light
 * variant of the vendored icon set (see scripts/fetch-brand-icons.mjs).
 */
function useIsDarkTheme(): boolean {
  return useSyncExternalStore(
    subscribeDarkTheme,
    getDarkThemeSnapshot,
    getServerDarkThemeSnapshot
  )
}

/**
 * Vendored icons whose artwork fills a solid circular/rounded-square tile to
 * the canvas edge. Scaling them to 82% inside the requested box equalizes
 * their optical weight beside open-silhouette marks (OpenAI, Claude, Gemini).
 */
const FULL_BLEED_TILE_ICONS = new Set<string>([
  'hunyuan-color',
  'cohere-color',
  'microsoft-color',
  'cline',
])

const FULL_BLEED_OPTICAL_SCALE = 0.82

type BrandGlyphProps = {
  brand?: Pick<BrandInfo, 'name' | 'icon'> | null
  model?: string | null
  icon?: string | null
  alt?: string
  size?: number
  fallbackText?: string | null
  style?: CSSProperties
}

export function BrandGlyph({
  brand,
  model,
  icon,
  alt,
  size = 16,
  fallbackText,
  style,
}: BrandGlyphProps) {
  const isDark = useIsDarkTheme()
  const resolvedBrand = brand || (model ? getBrand(model) : null)
  const resolvedIcon = normalizeBrandIconKey(
    icon || resolvedBrand?.icon || null
  )
  const [imgError, setImgError] = useState(false)

  useEffect(() => {
    setImgError(false)
  }, [resolvedIcon])

  if (resolvedIcon && !imgError) {
    const src = getBrandIconUrl(resolvedIcon, isDark ? 'dark' : 'light')
    if (src) {
      const opticalInset = FULL_BLEED_TILE_ICONS.has(resolvedIcon)
        ? Math.round((size * (1 - FULL_BLEED_OPTICAL_SCALE)) / 2)
        : 0
      return (
        <img
          src={src}
          alt={alt || resolvedBrand?.name || model || 'brand'}
          width={size}
          height={size}
          style={{
            width: size,
            height: size,
            padding: opticalInset > 0 ? opticalInset : undefined,
            boxSizing: opticalInset > 0 ? 'border-box' : undefined,
            objectFit: 'contain',
            flexShrink: 0,
            verticalAlign: 'middle',
            ...style,
          }}
          onError={() => setImgError(true)}
        />
      )
    }
  }

  const fallback = (fallbackText ?? resolvedBrand?.name ?? model ?? '').trim()
  if (!fallback) return null

  return (
    <span
      aria-hidden='true'
      style={{
        width: size,
        height: size,
        borderRadius: Math.max(4, Math.round(size * 0.33)),
        background: 'var(--color-secondary)',
        color: 'var(--color-secondary-foreground)',
        display: 'inline-flex',
        alignItems: 'center',
        justifyContent: 'center',
        fontSize: Math.max(8, Math.floor(size * 0.4)),
        fontWeight: 700,
        lineHeight: 1,
        flexShrink: 0,
        overflow: 'hidden',
        ...style,
      }}
    >
      {avatarLetters(fallback)}
    </span>
  )
}

export function BrandIcon({
  model,
  size = 44,
}: {
  model: string
  size?: number
}) {
  return <BrandGlyph model={model} size={size} />
}
