// metapi-go — Browser-level visual alignment, HIG ergonomics & quiet-refresh guards.
//
// Adapts Magpie's optical geometry algorithms (ascent/descent reference box
// compensation for single-line controls, SVG getBBox + stroke + CTM center for
// icons beside text) to Metapi's React/Tailwind/Base UI console, alongside HIG
// user-select and zero-flicker quiet-refresh checks.
//
// Pure DOM measurement functions are kept self-contained so they can execute
// directly inside `page.evaluate(...)` in real Chromium without bundler
// indirection, while evaluation/assertion helpers remain pure JS so Node unit
// tests can exercise both passing baselines and negative cases deterministically.

const ERGONOMICS_ROUTES = [
  '/dashboard/overview',
  '/sites',
  '/channels',
  '/models',
  '/proxy-logs',
]

const ERGONOMICS_LOCALES = ['zh-CN', 'en']

const DEFAULT_BUTTON_LIMITS = {
  maxOffsetPx: 2.0,
  maxOverflowPx: 1.5,
  minMeasured: 1,
}

const DEFAULT_ICON_LIMITS = {
  maxShiftPx: 0.25,
  maxBoxOffsetPx: 2.5,
  minMeasured: 1,
}

const DEFAULT_USER_SELECT_LIMITS = {
  minChromeChecked: 1,
  minDataChecked: 1,
}

/**
 * Measure every visible single-line button/tab control inside `root` (12px–44px
 * height) and compute:
 *  - `d`: vertical center offset (CSS px) of the label's text rects relative to
 *    the control's inner border box, compensated for the font's own ascent vs
 *    descent asymmetry via a hidden flex-centered reference probe.
 *  - `over`: how many CSS px the text rect exceeds the control's padded content
 *    box (0 when it fits cleanly inside padding).
 *
 * Executed inside the browser via `page.evaluate(measureButtonLines)`.
 */
export function measureButtonLines(root = document.body) {
  const out = []
  const describe = (el) => {
    const parts = []
    for (
      let node = el;
      node && node !== document.body && parts.length < 4;
      node = node.parentElement
    ) {
      let tag = node.tagName.toLowerCase()
      if (node.id) {
        tag += `#${node.id}`
        parts.unshift(tag)
        break
      }
      const slot = node.getAttribute?.('data-slot')
      if (slot) {
        tag += `[data-slot="${slot}"]`
      } else {
        const cls = [...node.classList].slice(0, 2).join('.')
        if (cls) tag += `.${cls}`
      }
      parts.unshift(tag)
    }
    return parts.join(' > ')
  }

  const isShown = (el) => {
    const r = el.getBoundingClientRect()
    if (!r.width || !r.height) return false
    for (let node = el; node; node = node.parentElement) {
      const cs = getComputedStyle(node)
      if (
        cs.visibility === 'hidden' ||
        cs.display === 'none' ||
        Number(cs.opacity) === 0
      ) {
        return false
      }
    }
    return true
  }

  const SELECTOR = 'button, [role="tab"]'
  for (const control of root.querySelectorAll(SELECTOR)) {
    if (!isShown(control) || control.closest('[data-ink-own]')) continue
    const cs = getComputedStyle(control)
    const r = control.getBoundingClientRect()
    if (r.height > 44 || r.height < 12) continue

    // Collect visible text nodes owned directly by this control (not nested
    // buttons/icons/inputs/aria-hidden decorative spans/sr-only text).
    const texts = []
    const walk = document.createTreeWalker(control, NodeFilter.SHOW_TEXT)
    for (let node = walk.nextNode(); node; node = walk.nextNode()) {
      if (!node.data.trim()) continue
      const pe = node.parentElement
      if (!pe) continue
      if (pe.closest('svg, input, textarea, select, [aria-hidden="true"]')) {
        continue
      }
      if (pe.closest(SELECTOR) !== control) continue
      const pcs = getComputedStyle(pe)
      // Skip sr-only text (1px clip box)
      if (
        (pcs.position === 'absolute' &&
          parseFloat(pcs.width) <= 2 &&
          parseFloat(pcs.height) <= 2) ||
        pcs.visibility === 'hidden'
      ) {
        continue
      }
      texts.push(node)
    }
    if (!texts.length) continue

    const rects = []
    for (const node of texts) {
      const rg = document.createRange()
      rg.selectNodeContents(node)
      for (const x of rg.getClientRects()) {
        if (x.width > 0 && x.height > 0) rects.push(x)
      }
    }
    if (!rects.length) continue

    // Single-line controls only: wrapped labels are multi-line on purpose.
    const top = Math.min(...rects.map((x) => x.top))
    const bottom = Math.max(...rects.map((x) => x.bottom))
    if (
      rects.some(
        (x) =>
          x.top > rects[0].top + rects[0].height / 2 ||
          x.bottom < rects[0].bottom - rects[0].height / 2
      )
    ) {
      continue
    }
    // Skip labels explicitly clipped on both sides by a scroll container.
    if (top < r.top - 1 && bottom > r.bottom + 1) continue

    const bt = parseFloat(cs.borderTopWidth) || 0
    const bb = parseFloat(cs.borderBottomWidth) || 0
    const pt = parseFloat(cs.paddingTop) || 0
    const pb = parseFloat(cs.paddingBottom) || 0
    const inTop = r.top + bt
    const inBottom = r.bottom - bb

    // Reference probe: where the browser places the exact same text in the same
    // font when flex-centered inside a box of identical inner height. Compensates
    // for font ascent/descent asymmetry so only layout defects show up in `d`.
    const fe = texts[0].parentElement
    const fs = getComputedStyle(fe)
    const probe = document.createElement('div')
    probe.style.cssText = `position:fixed;left:0;top:0;visibility:hidden;display:flex;align-items:center;padding:0;border:0;height:${inBottom - inTop}px;font:${fs.fontStyle} ${fs.fontWeight} ${fs.fontSize}/${fs.lineHeight} ${fs.fontFamily};letter-spacing:${fs.letterSpacing};white-space:nowrap`
    const ps = document.createElement('span')
    ps.textContent = texts.map((n) => n.data).join('')
    probe.append(ps)
    document.body.append(probe)
    const pr = document.createRange()
    pr.selectNodeContents(ps.firstChild)
    const pb2 = probe.getBoundingClientRect()
    const prs = [...pr.getClientRects()].filter(
      (x) => x.width > 0 && x.height > 0
    )
    const ref = prs.length
      ? (Math.min(...prs.map((x) => x.top)) +
          Math.max(...prs.map((x) => x.bottom))) /
          2 -
        (pb2.top + pb2.bottom) / 2
      : 0
    probe.remove()

    const d = (top + bottom) / 2 - (inTop + inBottom) / 2 - ref
    const over = Math.max(0, inTop + pt - top, bottom - (inBottom - pb))
    out.push({
      where: describe(control),
      words: texts
        .map((n) => n.data.trim())
        .join(' ')
        .slice(0, 32),
      d: Number(d.toFixed(3)),
      over: Number(over.toFixed(3)),
      h: Number(r.height.toFixed(2)),
      line: Number((bottom - top).toFixed(2)),
    })
  }
  return out
}

/**
 * Measure small SVG icons (6px–22px) sitting directly beside a single line of
 * text (buttons, tabs, badges, table rows, nav items, headings).
 *
 * Reports:
 *  - `inkOffsetPx` / `inkUnits`: SVG ink center (via getBBox + stroke + CTM)
 *    minus the SVG box center (diagnostic for icon glyph balance).
 *  - `boxOffsetPx`: vertical center of the icon box minus vertical center of the
 *    adjacent text line (catches missing `items-center` / baseline drift).
 *  - `shift`: manual vertical nudge (CSS `transform: translateY`, `translate`,
 *    or `position: relative; top/bottom`) applied to the SVG or its wrapper.
 *
 * Executed inside the browser via `page.evaluate(measureIconTextPairs)`.
 */
export function measureIconTextPairs(root = document.body) {
  const out = []
  const describe = (el) => {
    const parts = []
    for (
      let node = el;
      node && node !== document.body && parts.length < 4;
      node = node.parentElement
    ) {
      let tag = node.tagName.toLowerCase()
      if (node.id) {
        tag += `#${node.id}`
        parts.unshift(tag)
        break
      }
      const slot = node.getAttribute?.('data-slot')
      if (slot) {
        tag += `[data-slot="${slot}"]`
      } else {
        const cls = [...node.classList].slice(0, 2).join('.')
        if (cls) tag += `.${cls}`
      }
      parts.unshift(tag)
    }
    return parts.join(' > ')
  }

  const isShown = (el) => {
    const r = el.getBoundingClientRect()
    if (!r.width || !r.height) return false
    for (let node = el; node; node = node.parentElement) {
      const cs = getComputedStyle(node)
      if (
        cs.visibility === 'hidden' ||
        cs.display === 'none' ||
        Number(cs.opacity) === 0
      ) {
        return false
      }
    }
    return true
  }

  const firstText = (node) => {
    if (node.nodeType === 3) return node.data.trim() ? node : null
    if (
      node.nodeType !== 1 ||
      node.matches('svg, img, input, textarea, select, [aria-hidden="true"]')
    ) {
      return null
    }
    const cs = getComputedStyle(node)
    if (
      cs.display === 'none' ||
      cs.visibility === 'hidden' ||
      (cs.position === 'absolute' &&
        parseFloat(cs.width) <= 2 &&
        parseFloat(cs.height) <= 2)
    ) {
      return null
    }
    for (const c of node.childNodes) {
      const t = firstText(c)
      if (t) return t
    }
    return null
  }

  for (const svg of root.querySelectorAll('svg')) {
    if (svg.parentElement?.closest('svg')) continue
    // Skip recharts / data visualization SVGs
    if (svg.closest('[data-slot="chart"], .recharts-wrapper')) continue
    if (svg.closest('[data-ink-own]')) continue

    const r = svg.getBoundingClientRect()
    if (r.width < 6 || r.height < 6 || r.height > 22 || !isShown(svg)) continue

    // Climb single-child wrappers that hold only this SVG
    let hold = svg
    while (
      hold.parentElement &&
      hold.parentElement.childNodes.length === 1 &&
      hold.parentElement !== root
    ) {
      hold = hold.parentElement
    }

    const near = (dir) => {
      for (let node = hold[dir]; node; node = node[dir]) {
        if (node.nodeType === 3 && !node.data.trim()) continue
        return firstText(node) ? node : null
      }
      return null
    }
    const sib = near('nextSibling') || near('previousSibling')
    if (!sib) continue

    const tn = firstText(sib)
    if (!tn) continue
    const rg = document.createRange()
    rg.selectNodeContents(tn)
    const rects = [...rg.getClientRects()].filter(
      (x) => x.width > 0 && x.height > 0
    )
    if (!rects.length) continue

    // Require single-line adjacent text horizontally near the icon
    const line = rects[0]
    if (rects.some((x) => Math.abs(x.top - line.top) > 2)) continue
    const gap =
      line.left > r.right
        ? line.left - r.right
        : r.left - rects[rects.length - 1].right
    if (gap < -1 || gap > 16) continue
    if (line.bottom < r.top - 2 || line.top > r.bottom + 2) continue

    // Ink center via SVG getBBox + stroke + screen CTM (Magpie ink-align algorithm)
    let inkOffsetPx = 0
    let inkUnits = 0
    let bb = null
    try {
      bb = svg.getBBox()
    } catch {
      bb = null
    }
    if (bb && (bb.height || bb.width)) {
      let sw = 0
      for (const shape of svg.querySelectorAll(
        'path, circle, rect, line, polyline, polygon, ellipse'
      )) {
        const scs = getComputedStyle(shape)
        if (scs.stroke && scs.stroke !== 'none') {
          sw = Math.max(sw, parseFloat(scs.strokeWidth) || 0)
        }
      }
      const ctm = svg.getScreenCTM?.()
      if (ctm) {
        const ys = []
        for (const x of [bb.x - sw / 2, bb.x + bb.width + sw / 2]) {
          for (const y of [bb.y - sw / 2, bb.y + bb.height + sw / 2]) {
            ys.push(ctm.b * x + ctm.d * y + ctm.f)
          }
        }
        const inkCenter = (Math.min(...ys) + Math.max(...ys)) / 2
        inkOffsetPx = inkCenter - (r.top + r.height / 2)
        inkUnits = (inkOffsetPx / r.height) * 16
      }
    }

    // Visual vertical centering between the icon's box and the adjacent text line
    const textTop = Math.min(...rects.map((x) => x.top))
    const textBottom = Math.max(...rects.map((x) => x.bottom))
    const boxOffsetPx = r.top + r.height / 2 - (textTop + textBottom) / 2

    // Detect manual vertical shift patches (translateY / relative top/bottom)
    // applied to the icon or its dedicated wrapper inside the common parent.
    let shift = 0
    for (
      let node = svg;
      node && !node.contains(sib);
      node = node.parentElement
    ) {
      const ncs = getComputedStyle(node)
      if (ncs.transform && ncs.transform !== 'none') {
        try {
          shift += new DOMMatrixReadOnly(ncs.transform).m42
        } catch {
          // Ignore unparseable transforms
        }
      }
      if (ncs.translate && ncs.translate !== 'none') {
        const parts = ncs.translate.trim().split(/\s+/)
        if (parts.length >= 2) {
          shift += parseFloat(parts[1]) || 0
        }
      }
      if (ncs.position === 'relative') {
        const topVal = ncs.top === 'auto' ? 0 : parseFloat(ncs.top) || 0
        const bottomVal =
          ncs.top === 'auto' && ncs.bottom !== 'auto'
            ? parseFloat(ncs.bottom) || 0
            : 0
        shift += topVal - bottomVal
      }
    }

    out.push({
      where: describe(svg),
      words: tn.data.trim().slice(0, 32),
      boxOffsetPx: Number(boxOffsetPx.toFixed(3)),
      inkOffsetPx: Number(inkOffsetPx.toFixed(3)),
      inkUnits: Number(inkUnits.toFixed(3)),
      shift: Number(shift.toFixed(3)),
      size: Number(r.height.toFixed(2)),
    })
  }
  return out
}

/**
 * Inspect computed `userSelect` across chrome/controls (must be `none`) and
 * diagnostic/data surfaces (must be `text`).
 *
 * Executed inside the browser via `page.evaluate(measureUserSelectContract)`.
 */
export function measureUserSelectContract(root = document.body) {
  const isShown = (el) => {
    const r = el.getBoundingClientRect()
    if (!r.width || !r.height) return false
    for (let node = el; node; node = node.parentElement) {
      const cs = getComputedStyle(node)
      if (
        cs.visibility === 'hidden' ||
        cs.display === 'none' ||
        Number(cs.opacity) === 0
      ) {
        return false
      }
    }
    return true
  }

  const readUserSelect = (el) => {
    const cs = getComputedStyle(el)
    return cs.userSelect || cs.webkitUserSelect || ''
  }

  const describe = (el) => {
    const tag = el.tagName.toLowerCase()
    const slot = el.getAttribute('data-slot')
    const role = el.getAttribute('role')
    const text = (el.textContent || '').trim().slice(0, 24)
    return `${tag}${slot ? `[data-slot="${slot}"]` : ''}${role ? `[role="${role}"]` : ''}(${JSON.stringify(text)})`
  }

  const chromeSelector = 'nav, button, [role="tab"], th'
  const dataSelector =
    'td, code, pre, [data-slot="sheet-description"], [data-slot="dialog-description"], [data-selectable="true"]'

  const chromeSamples = []
  const chromeViolations = []
  for (const el of root.querySelectorAll(chromeSelector)) {
    if (!isShown(el)) continue
    // Allow explicit opt-in selectable elements inside chrome if marked.
    if (el.closest('[data-selectable="true"]')) continue
    const userSelect = readUserSelect(el)
    chromeSamples.push({ where: describe(el), userSelect })
    if (userSelect !== 'none') {
      chromeViolations.push({
        where: describe(el),
        expected: 'none',
        actual: userSelect,
      })
    }
  }

  const dataSamples = []
  const dataViolations = []
  for (const el of root.querySelectorAll(dataSelector)) {
    if (!isShown(el)) continue
    // Skip cells/codes that exclusively host an interactive button or badge
    // without selectable copyable text, or cells inside chrome controls.
    if (el.closest('button, [role="tab"], nav')) continue
    const userSelect = readUserSelect(el)
    dataSamples.push({ where: describe(el), userSelect })
    if (userSelect !== 'text') {
      dataViolations.push({
        where: describe(el),
        expected: 'text',
        actual: userSelect,
      })
    }
  }

  return {
    chromeCount: chromeSamples.length,
    dataCount: dataSamples.length,
    chromeViolations,
    dataViolations,
  }
}

/**
 * Pure evaluator for button/tab single-line alignment results.
 * Fails vacuously-empty scans (0 measured controls) as required by AGENTS.md.
 */
export function evaluateButtonLines(
  entries,
  {
    context = 'page',
    maxOffsetPx = DEFAULT_BUTTON_LIMITS.maxOffsetPx,
    maxOverflowPx = DEFAULT_BUTTON_LIMITS.maxOverflowPx,
    minMeasured = DEFAULT_BUTTON_LIMITS.minMeasured,
  } = {}
) {
  if (!Array.isArray(entries)) {
    return [`${context}: button alignment measurement returned non-array`]
  }
  if (entries.length < minMeasured) {
    return [
      `${context}: button alignment scan measured ${entries.length} control(s), expected >= ${minMeasured} (empty scan must not pass)`,
    ]
  }
  const failures = []
  for (const item of entries) {
    const absD = Math.abs(item.d)
    if (absD > maxOffsetPx) {
      failures.push(
        `${context}: button/tab ${item.where} ${JSON.stringify(item.words)} vertical offset ${absD.toFixed(2)}px (${item.d > 0 ? 'low' : 'high'}) > ${maxOffsetPx}px (box ${item.h}px, line ${item.line}px)`
      )
    }
    if (item.over > maxOverflowPx) {
      failures.push(
        `${context}: button/tab ${item.where} ${JSON.stringify(item.words)} text overflows padded box by ${item.over.toFixed(2)}px > ${maxOverflowPx}px (box ${item.h}px, line ${item.line}px)`
      )
    }
  }
  return failures
}

/**
 * Pure evaluator for icon + adjacent text alignment results.
 * Fails vacuously-empty scans (0 measured pairs) as required by AGENTS.md.
 */
export function evaluateIconTextPairs(
  entries,
  {
    context = 'page',
    maxShiftPx = DEFAULT_ICON_LIMITS.maxShiftPx,
    maxBoxOffsetPx = DEFAULT_ICON_LIMITS.maxBoxOffsetPx,
    minMeasured = DEFAULT_ICON_LIMITS.minMeasured,
  } = {}
) {
  if (!Array.isArray(entries)) {
    return [`${context}: icon-text measurement returned non-array`]
  }
  if (entries.length < minMeasured) {
    return [
      `${context}: icon-text scan measured ${entries.length} pair(s), expected >= ${minMeasured} (empty scan must not pass)`,
    ]
  }
  const failures = []
  for (const item of entries) {
    const absShift = Math.abs(item.shift)
    if (absShift > maxShiftPx) {
      failures.push(
        `${context}: icon ${item.where} beside ${JSON.stringify(item.words)} has manual vertical shift ${item.shift.toFixed(2)}px (exceeds ${maxShiftPx}px)`
      )
    }
    const absBoxOffset = Math.abs(item.boxOffsetPx)
    if (absBoxOffset > maxBoxOffsetPx) {
      failures.push(
        `${context}: icon ${item.where} beside ${JSON.stringify(item.words)} vertical center offset ${absBoxOffset.toFixed(2)}px > ${maxBoxOffsetPx}px`
      )
    }
  }
  return failures
}

/**
 * Pure evaluator for HIG `user-select` contract measurements.
 * Fails vacuously-empty scans.
 */
export function evaluateUserSelectContract(
  report,
  {
    context = 'page',
    minChromeChecked = DEFAULT_USER_SELECT_LIMITS.minChromeChecked,
    minDataChecked = DEFAULT_USER_SELECT_LIMITS.minDataChecked,
  } = {}
) {
  if (!report || typeof report !== 'object') {
    return [`${context}: user-select measurement returned invalid payload`]
  }
  const failures = []
  if (report.chromeCount < minChromeChecked) {
    failures.push(
      `${context}: user-select scan checked ${report.chromeCount} chrome node(s), expected >= ${minChromeChecked} (empty scan must not pass)`
    )
  }
  if (report.dataCount < minDataChecked) {
    failures.push(
      `${context}: user-select scan checked ${report.dataCount} data node(s), expected >= ${minDataChecked} (empty scan must not pass)`
    )
  }
  for (const v of report.chromeViolations ?? []) {
    failures.push(
      `${context}: chrome ${v.where} user-select=${JSON.stringify(v.actual)}, expected "none"`
    )
  }
  for (const v of report.dataViolations ?? []) {
    failures.push(
      `${context}: data ${v.where} user-select=${JSON.stringify(v.actual)}, expected "text"`
    )
  }
  return failures
}

/**
 * Pure evaluator for quiet-refresh MutationObserver stability measurements.
 */
export function evaluateQuietRefreshReport(report, { context = 'page' } = {}) {
  if (!report || typeof report !== 'object') {
    return [`${context}: quiet-refresh report missing`]
  }
  const failures = []
  if (!report.observed) {
    failures.push(
      `${context}: quiet-refresh observer did not run (empty/skipped check must not pass)`
    )
  }
  if ((report.skeletonFlashes ?? 0) > 0) {
    failures.push(
      `${context}: quiet-refresh triggered ${report.skeletonFlashes} [data-slot="skeleton"] flash(es)`
    )
  }
  if ((report.opacityDimFlashes ?? 0) > 0) {
    failures.push(
      `${context}: background refresh flashed opacity-80 (${report.opacityDimFlashes} occurrence(s))`
    )
  }
  if (
    typeof report.scrollDriftPx === 'number' &&
    Math.abs(report.scrollDriftPx) > 2
  ) {
    failures.push(
      `${context}: quiet-refresh scrollTop drifted by ${report.scrollDriftPx}px`
    )
  }
  return failures
}

function buildMockGatewayRequestsPayload(count = 12) {
  const items = []
  for (let i = 1; i <= count; i++) {
    items.push({
      id: `req_smoke_${i}`,
      externalRequestId: `ext_smoke_${i}`,
      downstreamPath: '/v1/chat/completions',
      transport: 'http',
      modelRequested: i % 2 === 0 ? 'claude-sonnet-4-5' : 'gpt-4o',
      downstreamApiKeyId: 1,
      terminalStatus: 'completed',
      reasonCode: null,
      httpStatus: 200,
      outputStarted: true,
      firstByteLatencyMs: 40,
      firstOutputLatencyMs: 55,
      latencyMs: 120 + i * 10,
      startedAt: `2026-11-29T00:${String(i).padStart(2, '0')}:00Z`,
      endedAt: `2026-11-29T00:${String(i).padStart(2, '0')}:01Z`,
      downstreamKeyName: 'smoke-key',
      promptTokens: 50,
      completionTokens: 25,
      totalTokens: 75,
      estimatedCost: 0.0012,
      attemptCount: 1,
    })
  }
  return {
    items,
    total: count,
    page: 1,
    pageSize: 20,
    summary: {
      totalCount: count,
      completedCount: count,
      failedCount: 0,
      cancelledCount: 0,
      rejectedCount: 0,
    },
    coverageStartedAt: '2026-11-29T00:00:00Z',
  }
}

function buildMockGatewayRequestDetail(id) {
  return {
    id,
    externalRequestId: `ext_${id}`,
    downstreamPath: '/v1/chat/completions',
    transport: 'http',
    modelRequested: 'gpt-4o',
    downstreamApiKeyId: 1,
    terminalStatus: 'completed',
    reasonCode: null,
    httpStatus: 200,
    outputStarted: true,
    firstByteLatencyMs: 40,
    firstOutputLatencyMs: 55,
    latencyMs: 130,
    startedAt: '2026-11-29T00:01:00Z',
    endedAt: '2026-11-29T00:01:01Z',
    downstreamKeyName: 'smoke-key',
    promptTokens: 50,
    completionTokens: 25,
    totalTokens: 75,
    estimatedCost: 0.0012,
    attemptCount: 1,
    attempts: [],
    partial: false,
  }
}

function buildMockOverviewReport(period) {
  let factor = 30
  let from = '2026-11-01T00:00:00Z'
  if (period === '24h') {
    factor = 1
    from = '2026-11-28T00:00:00Z'
  } else if (period === '7d') {
    factor = 7
    from = '2026-11-22T00:00:00Z'
  }
  const bucket1 = period === '24h' ? '2026-11-28T23:00:00Z' : '2026-11-28'
  const bucket2 = period === '24h' ? '2026-11-29T00:00:00Z' : '2026-11-29'
  return {
    period,
    window: {
      from,
      to: '2026-11-29T00:00:00Z',
    },
    points: [
      { date: bucket1, requests: 4 * factor, successRate: 1 },
      { date: bucket2, requests: 6 * factor, successRate: 1 },
    ],
    requestPoints: [
      { date: bucket1, requests: 4 * factor, successRate: 1 },
      { date: bucket2, requests: 6 * factor, successRate: 1 },
    ],
    requestSummary: {
      totalCount: 10 * factor,
      successCount: 10 * factor,
      failedCount: 0,
      legacyAttemptCount: 0,
      partial: false,
      partialReasons: [],
    },
    summary: {
      totalCount: 10 * factor,
      successCount: 10 * factor,
      failedCount: 0,
      totalTokensAll: 1200 * factor,
      totalCost: 0.25 * factor,
      averageLatencyMs: 240,
      averageFirstByteMs: 85,
    },
    gatewayRequestSummary: {
      totalCount: 10 * factor,
      completedCount: 10 * factor,
      failedCount: 0,
      cancelledCount: 0,
      rejectedCount: 0,
      coverageStartedAt: from,
    },
    gatewayRequestPoints: [
      {
        date: bucket1,
        requests: 4 * factor,
        completedCount: 4 * factor,
        failedCount: 0,
        cancelledCount: 0,
        rejectedCount: 0,
      },
      {
        date: bucket2,
        requests: 6 * factor,
        completedCount: 6 * factor,
        failedCount: 0,
        cancelledCount: 0,
        rejectedCount: 0,
      },
    ],
    models: [
      {
        model: 'gpt-4o',
        calls: 6 * factor,
        cost: 0.15 * factor,
        tokens: 720 * factor,
      },
      {
        model: 'claude-sonnet-4-5',
        calls: 4 * factor,
        cost: 0.1 * factor,
        tokens: 480 * factor,
      },
    ],
    siteAvailability: [
      {
        siteId: 1,
        siteName: 'Browser Smoke Site',
        totalRequests: 10 * factor,
        successCount: 10 * factor,
        failedCount: 0,
        averageLatencyMs: 240,
        averageFirstByteMs: 85,
        recentSamples: [
          {
            bucketTs: '2026-11-29T00:00:00Z',
            total: 10,
            success: 10,
            avgLatencyMs: 240,
          },
        ],
      },
    ],
  }
}

/**
 * Scan optical alignment (single-line button/tab vertical centering + icon-text
 * pairing) across representative pages in both `zh-CN` and `en`.
 */
async function runOpticalAlignmentChecks(
  browser,
  {
    baseUrl,
    seedAuth,
    routes = ERGONOMICS_ROUTES,
    locales = ERGONOMICS_LOCALES,
    collectPageFailures,
    failures,
  }
) {
  let totalButtons = 0
  let totalIconPairs = 0

  await Promise.all(
    locales.map(async (locale) => {
      const context = await browser.newContext({
        viewport: { width: 1440, height: 900 },
        locale,
        reducedMotion: 'reduce',
      })
      await seedAuth(context, locale)
      const page = await context.newPage()
      if (collectPageFailures) {
        collectPageFailures(page, failures, `ergonomics alignment (${locale})`)
      }
      try {
        for (const route of routes) {
          const label = `ergonomics[${locale}] ${route}`
          await page.goto(`${baseUrl}${route}`, {
            waitUntil: 'domcontentloaded',
            timeout: 15_000,
          })
          await page
            .locator('#content')
            .waitFor({ state: 'visible', timeout: 8_000 })
          await page.evaluate(() => document.fonts.ready)
          await page.waitForTimeout(150)

          const buttons = await page.evaluate(measureButtonLines)
          const iconPairs = await page.evaluate(measureIconTextPairs)
          totalButtons += buttons.length
          totalIconPairs += iconPairs.length

          failures.push(
            ...evaluateButtonLines(buttons, { context: label }),
            ...evaluateIconTextPairs(iconPairs, { context: label })
          )
        }
      } finally {
        await page.close().catch(() => {})
        await context.close().catch(() => {})
      }
    })
  )

  return { totalButtons, totalIconPairs }
}

/**
 * Verify HIG `user-select` contract on `/proxy-logs` and `/dashboard/overview`,
 * AND verify that clicking a `/proxy-logs` row while a non-empty text selection
 * exists does NOT open the detail sheet.
 */
async function checkUserSelectContract(
  context,
  { baseUrl, collectPageFailures, failures }
) {
  const page = await context.newPage()
  if (collectPageFailures) {
    collectPageFailures(page, failures, 'ergonomics user-select')
  }
  try {
    // Provide synthetic gateway requests & overview report so data cells (td,
    // code/model pills, sheet description) are present and deterministic.
    await page.route(/\/api\/stats\/requests(\/|\?|$)/, (route) => {
      const url = new URL(route.request().url())
      if (url.pathname === '/api/stats/requests') {
        return route.fulfill({ json: buildMockGatewayRequestsPayload(6) })
      }
      const id = decodeURIComponent(
        url.pathname.slice('/api/stats/requests/'.length)
      )
      return route.fulfill({ json: buildMockGatewayRequestDetail(id) })
    })
    await page.route(/\/api\/stats\/overview(\?|$)/, (route) =>
      route.fulfill({ json: buildMockOverviewReport('7d') })
    )

    // 1. /dashboard/overview — has nav, buttons, th, td
    await page.goto(`${baseUrl}/dashboard/overview`, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    })
    await page
      .locator('table tbody td')
      .first()
      .waitFor({ state: 'visible', timeout: 8_000 })
    const overviewReport = await page.evaluate(measureUserSelectContract)
    failures.push(
      ...evaluateUserSelectContract(overviewReport, {
        context: 'user-select /dashboard/overview',
      })
    )

    // 2. /proxy-logs — has nav, buttons, th, td, and row-click selection guard
    await page.goto(`${baseUrl}/proxy-logs`, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    })
    const firstRow = page.locator('table tbody tr').first()
    await firstRow.waitFor({ state: 'visible', timeout: 8_000 })
    const logsReport = await page.evaluate(measureUserSelectContract)
    failures.push(
      ...evaluateUserSelectContract(logsReport, {
        context: 'user-select /proxy-logs',
      })
    )

    // Select text inside the first row's cell, then dispatch a click on that
    // cell and assert the detail sheet stays closed.
    const selectedText = await page.evaluate(() => {
      const cell = document.querySelector('table tbody tr td')
      if (!cell) return ''
      const range = document.createRange()
      range.selectNodeContents(cell)
      const selection = window.getSelection()
      selection?.removeAllRanges()
      selection?.addRange(range)
      cell.dispatchEvent(new MouseEvent('click', { bubbles: true }))
      return window.getSelection()?.toString().trim() ?? ''
    })
    if (!selectedText) {
      failures.push(
        'user-select /proxy-logs: failed to create non-empty selection on row cell'
      )
    } else {
      await page.waitForTimeout(150)
      const sheetOpenWithSelection = await page
        .locator('[data-slot="sheet-content"]')
        .isVisible()
        .catch(() => false)
      if (sheetOpenWithSelection) {
        failures.push(
          'user-select /proxy-logs: clicking a row with active text selection opened the detail sheet'
        )
      }
    }

    // Clear selection and confirm normal click DOES open the detail sheet, and
    // its sheet-description carries user-select: text.
    await page.evaluate(() => {
      window.getSelection()?.removeAllRanges()
    })
    await firstRow.locator('td').first().click({ timeout: 5_000 })
    const sheetDesc = page.locator('[data-slot="sheet-description"]').first()
    await sheetDesc.waitFor({ state: 'visible', timeout: 5_000 })
    const sheetDescSelect = await sheetDesc.evaluate((el) => {
      const cs = getComputedStyle(el)
      return cs.userSelect || cs.webkitUserSelect || ''
    })
    if (sheetDescSelect !== 'text') {
      failures.push(
        `user-select /proxy-logs sheet-description: got ${JSON.stringify(sheetDescSelect)}, expected "text"`
      )
    }
  } catch (error) {
    failures.push(
      `user-select contract: ${String(error?.message ?? error).split('\n')[0]}`
    )
  } finally {
    await page.close().catch(() => {})
  }
}

/**
 * Verify zero-flicker quiet-refresh stability:
 *  1. On `/dashboard/overview`, switching periods (`24h` -> `7d` -> `30d`) with
 *     keepPreviousData / placeholderData must not flash any `[data-slot="skeleton"]`.
 *  2. On `/proxy-logs`, triggering a background refresh must not flash
 *     `[data-slot="skeleton"]`, must not flash `opacity-80` on the table, and
 *     must preserve `scrollTop`.
 */
async function checkQuietRefreshStability(
  context,
  { baseUrl, collectPageFailures, failures }
) {
  const page = await context.newPage()
  if (collectPageFailures) {
    collectPageFailures(page, failures, 'ergonomics quiet-refresh')
  }
  try {
    // 1. /dashboard/overview period switch stability
    await page.route(/\/api\/stats\/overview(\?|$)/, async (route) => {
      const url = new URL(route.request().url())
      const period = url.searchParams.get('period') || '7d'
      // Small deterministic delay so any unwanted skeleton flash during fetch
      // would be caught by the MutationObserver.
      await new Promise((resolve) => setTimeout(resolve, 60))
      return route.fulfill({ json: buildMockOverviewReport(period) })
    })

    await page.goto(`${baseUrl}/dashboard/overview`, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    })
    const periodGroup = page
      .locator('[role="group"]')
      .filter({ has: page.locator('button[aria-pressed]') })
      .first()
    await periodGroup.waitFor({ state: 'visible', timeout: 8_000 })
    // Wait until initial load finishes and no initial skeletons remain
    await page
      .waitForFunction(
        () => document.querySelectorAll('[data-slot="skeleton"]').length === 0,
        undefined,
        { timeout: 8_000 }
      )
      .catch(() => {})

    // Start observing before switching periods: 24h -> 7d -> 30d
    await page.evaluate(() => {
      window.__metapiQuietObs = {
        observed: true,
        skeletonFlashes: 0,
        opacityDimFlashes: 0,
      }
      const obs = new MutationObserver((mutations) => {
        for (const m of mutations) {
          for (const node of m.addedNodes) {
            if (node.nodeType !== 1) continue
            if (
              node.matches?.('[data-slot="skeleton"]') ||
              node.querySelector?.('[data-slot="skeleton"]')
            ) {
              window.__metapiQuietObs.skeletonFlashes++
            }
          }
        }
      })
      obs.observe(document.body, { childList: true, subtree: true })
      window.__metapiQuietObsStop = () => obs.disconnect()
    })

    const periodButtons = periodGroup.locator('button[aria-pressed]')
    for (const idx of [0, 1, 2]) {
      await periodButtons.nth(idx).click({ timeout: 5_000 })
      await page.waitForTimeout(150)
    }

    const overviewReport = await page.evaluate(() => {
      window.__metapiQuietObsStop?.()
      return window.__metapiQuietObs
    })
    failures.push(
      ...evaluateQuietRefreshReport(overviewReport, {
        context: 'quiet-refresh /dashboard/overview (24h->7d->30d)',
      })
    )

    // 2. /proxy-logs background refresh stability (no skeleton, no opacity-80,
    // stable scrollTop)
    let logFetchCount = 0
    await page.route(/\/api\/stats\/requests(\?|$)/, async (route) => {
      const url = new URL(route.request().url())
      if (url.pathname !== '/api/stats/requests') {
        return route.continue()
      }
      logFetchCount++
      await new Promise((resolve) => setTimeout(resolve, 60))
      return route.fulfill({ json: buildMockGatewayRequestsPayload(24) })
    })

    await page.goto(`${baseUrl}/proxy-logs`, {
      waitUntil: 'domcontentloaded',
      timeout: 15_000,
    })
    await page
      .locator('table tbody tr')
      .nth(5)
      .waitFor({ state: 'visible', timeout: 8_000 })

    // Scroll the table scroll container (or window) to a non-zero offset so
    // scrollTop stability is genuinely exercised.
    const initialScroll = await page.evaluate(() => {
      const scroller =
        document.querySelector('[data-scroll-fade]') ||
        document.scrollingElement
      if (!scroller) return { found: false, before: 0 }
      scroller.scrollTop = 120
      const before = scroller.scrollTop
      window.__metapiQuietObs = {
        observed: true,
        skeletonFlashes: 0,
        opacityDimFlashes: 0,
      }
      const obs = new MutationObserver((mutations) => {
        for (const m of mutations) {
          if (m.type === 'attributes' && m.attributeName === 'class') {
            const target = m.target
            if (
              target instanceof Element &&
              target.classList.contains('opacity-80') &&
              target.querySelector('[data-slot="table"]')
            ) {
              window.__metapiQuietObs.opacityDimFlashes++
            }
          }
          for (const node of m.addedNodes) {
            if (node.nodeType !== 1) continue
            if (
              node.matches?.('[data-slot="skeleton"]') ||
              node.querySelector?.('[data-slot="skeleton"]')
            ) {
              window.__metapiQuietObs.skeletonFlashes++
            }
          }
        }
      })
      obs.observe(document.body, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ['class'],
      })
      window.__metapiQuietObsStop = () => {
        obs.disconnect()
        const after = scroller.scrollTop
        return {
          ...window.__metapiQuietObs,
          scrollDriftPx: after - before,
        }
      }
      return { found: true, before }
    })

    // Trigger background refresh via the page's Refresh button (exact text,
    // excluding the "自动刷新: ..." dropdown trigger).
    const beforeCount = logFetchCount
    const refreshBtn = page
      .getByRole('button', { name: /^(刷新|Refresh)$/i })
      .first()
    await refreshBtn.click({ timeout: 5_000 })
    const deadline = Date.now() + 4_000
    while (logFetchCount <= beforeCount && Date.now() < deadline) {
      await page.waitForTimeout(50)
    }
    await page.waitForTimeout(150)

    const logsQuietReport = await page.evaluate(() =>
      window.__metapiQuietObsStop?.()
    )
    if (!initialScroll.found) {
      failures.push('quiet-refresh /proxy-logs: scroll container not found')
    } else if (logFetchCount <= beforeCount) {
      failures.push(
        'quiet-refresh /proxy-logs: background refresh did not fire'
      )
    } else {
      failures.push(
        ...evaluateQuietRefreshReport(logsQuietReport, {
          context: 'quiet-refresh /proxy-logs',
        })
      )
    }
  } catch (error) {
    failures.push(
      `quiet-refresh check: ${String(error?.message ?? error).split('\n')[0]}`
    )
  } finally {
    await page.close().catch(() => {})
  }
}

/**
 * Convenience runner called by `route-smoke.mjs`.
 */
export async function runUiErgonomicsSuite(
  browser,
  desktopContext,
  { baseUrl, seedAuth, collectPageFailures, failures }
) {
  const [alignment] = await Promise.all([
    runOpticalAlignmentChecks(browser, {
      baseUrl,
      seedAuth,
      collectPageFailures,
      failures,
    }),
    checkUserSelectContract(desktopContext, {
      baseUrl,
      collectPageFailures,
      failures,
    }),
    checkQuietRefreshStability(desktopContext, {
      baseUrl,
      collectPageFailures,
      failures,
    }),
  ])
  return alignment
}
