import assert from 'node:assert/strict'
import test from 'node:test'

import { JSDOM } from 'jsdom'

import {
  evaluateButtonLines,
  evaluateIconTextPairs,
  evaluateQuietRefreshReport,
  evaluateUserSelectContract,
  measureButtonLines,
  measureIconTextPairs,
  measureUserSelectContract,
} from '../ui-ergonomics-checks.mjs'

/**
 * Helper: mount an HTML snippet inside JSDOM with deterministic bounding boxes
 * and CSS computed styles so the real DOM measurement functions
 * (`measureButtonLines`, `measureIconTextPairs`, `measureUserSelectContract`)
 * run directly against real DOM trees without needing a live browser binary in
 * fast CI static runs.
 */
function withMockDom(html, setupLayout, fn) {
  const dom = new JSDOM(`<!doctype html><html><body>${html}</body></html>`, {
    pretendToBeVisual: true,
  })
  const { window } = dom
  const prev = {
    window: globalThis.window,
    document: globalThis.document,
    NodeFilter: globalThis.NodeFilter,
    Element: globalThis.Element,
    getComputedStyle: globalThis.getComputedStyle,
    DOMMatrixReadOnly: globalThis.DOMMatrixReadOnly,
  }

  // Minimal DOMMatrixReadOnly shim for transform: translateY(Npx) / matrix(...)
  class MockDOMMatrixReadOnly {
    constructor(transform) {
      this.m42 = 0
      if (!transform || transform === 'none') return
      const ty = /translateY\(\s*([+-]?\d*\.?\d+)px\s*\)/i.exec(transform)
      if (ty) {
        this.m42 = parseFloat(ty[1])
        return
      }
      const mat =
        /matrix\(\s*[^,]+,\s*[^,]+,\s*[^,]+,\s*[^,]+,\s*[^,]+,\s*([+-]?\d*\.?\d+)\s*\)/i.exec(
          transform
        )
      if (mat) this.m42 = parseFloat(mat[1])
    }
  }

  const rectMap = new WeakMap()
  const setRect = (node, { left = 0, top = 0, width = 0, height = 0 }) => {
    const rect = {
      left,
      top,
      right: left + width,
      bottom: top + height,
      width,
      height,
      x: left,
      y: top,
    }
    rectMap.set(node, rect)
    if (node.nodeType === 1) {
      node.getBoundingClientRect = () => rect
    }
    return rect
  }

  // Range.prototype.getClientRects uses rectMap when assigned to a text node,
  // and auto-centers probe text nodes inside `measureButtonLines`'s hidden
  // flex reference box so font-metric compensation runs faithfully.
  window.Range.prototype.getClientRects = function getClientRects() {
    const node = this.startContainer
    const mapped = rectMap.get(node)
    if (mapped) return [mapped]
    const parent = node.parentElement
    if (parent && parent.parentElement?.style?.visibility === 'hidden') {
      const h = parseFloat(parent.parentElement.style.height) || 32
      const lineH = 16
      const top = (h - lineH) / 2
      return [
        {
          left: 0,
          top,
          right: 60,
          bottom: top + lineH,
          width: 60,
          height: lineH,
        },
      ]
    }
    return []
  }

  // Default hidden probe box geometry
  const origGetRect = window.HTMLElement.prototype.getBoundingClientRect
  window.HTMLElement.prototype.getBoundingClientRect = function () {
    const mapped = rectMap.get(this)
    if (mapped) return mapped
    if (this.style?.visibility === 'hidden' && this.style?.height) {
      const h = parseFloat(this.style.height) || 32
      return { left: 0, top: 0, right: 120, bottom: h, width: 120, height: h }
    }
    return origGetRect.call(this)
  }

  try {
    globalThis.window = window
    globalThis.document = window.document
    globalThis.NodeFilter = window.NodeFilter
    globalThis.Element = window.Element
    globalThis.getComputedStyle = window.getComputedStyle.bind(window)
    globalThis.DOMMatrixReadOnly = MockDOMMatrixReadOnly

    setupLayout({ document: window.document, setRect })
    return fn({ document: window.document })
  } finally {
    globalThis.window = prev.window
    globalThis.document = prev.document
    globalThis.NodeFilter = prev.NodeFilter
    globalThis.Element = prev.Element
    globalThis.getComputedStyle = prev.getComputedStyle
    globalThis.DOMMatrixReadOnly = prev.DOMMatrixReadOnly
    dom.window.close()
  }
}

test('button/tab 居中与 padding 负例检测：正常控件通过，偏移与 padding 裁剪失败', () => {
  const { entries } = withMockDom(
    `
      <button id="good" style="height:32px;padding:4px 10px;border:1px solid #ccc;font-size:14px;line-height:20px;">Save</button>
      <button id="bad-offset" style="height:36px;padding:2px 10px;border:1px solid #ccc;font-size:14px;line-height:20px;">Low Label</button>
      <button id="bad-pad" style="height:32px;padding:8px 10px;border:1px solid #ccc;font-size:14px;line-height:20px;">Clipped</button>
    `,
    ({ document, setRect }) => {
      const good = document.getElementById('good')
      setRect(good, { left: 0, top: 0, width: 80, height: 32 })
      // Inner box: 1..31 (center 16), padded box: 5..27 -> text 8..24 fits cleanly
      setRect(good.firstChild, { left: 10, top: 8, width: 40, height: 16 })

      const badOffset = document.getElementById('bad-offset')
      setRect(badOffset, { left: 0, top: 40, width: 100, height: 36 })
      // Inner box: 41..75 (center 58), text sits low at 55..71 (center 63 => d = +5px)
      setRect(badOffset.firstChild, {
        left: 10,
        top: 55,
        width: 60,
        height: 16,
      })

      const badPad = document.getElementById('bad-pad')
      setRect(badPad, { left: 0, top: 90, width: 100, height: 32 })
      // Inner box: 91..121, padding 8px => content box 99..113 (14px tall);
      // 18px text 97..115 overflows padded box by 2.0px (> 1.5px)
      setRect(badPad.firstChild, { left: 10, top: 97, width: 55, height: 18 })
    },
    ({ document }) => ({
      entries: measureButtonLines(document.body),
    })
  )

  assert.equal(entries.length, 3)

  const goodFailures = evaluateButtonLines([entries[0]], { context: 'good' })
  assert.deepEqual(goodFailures, [])

  const offsetFailures = evaluateButtonLines([entries[1]], {
    context: 'offset',
  })
  assert.equal(offsetFailures.length, 1)
  assert.match(offsetFailures[0], /vertical offset 5\.00px \(low\) > 2px/)

  const padFailures = evaluateButtonLines([entries[2]], { context: 'pad' })
  assert.equal(padFailures.length, 1)
  assert.match(padFailures[0], /overflows padded box by 2\.00px > 1\.5px/)
})

test('icon + text 对齐负例检测：正常对齐通过，手动 translateY 与纵向偏移失败', () => {
  const { entries } = withMockDom(
    `
      <div id="row-good"><svg id="ic-good"><path d="M0 0h16v16H0z"/></svg><span>Aligned</span></div>
      <div id="row-shift"><svg id="ic-shift" style="transform:translateY(2px)"><path d="M0 0h16v16H0z"/></svg><span>Shifted</span></div>
      <div id="row-drift"><svg id="ic-drift"><path d="M0 0h12v12H0z"/></svg><span>Drifted</span></div>
    `,
    ({ document, setRect }) => {
      const wireIcon = (svgId, iconRect, textRect) => {
        const svg = document.getElementById(svgId)
        setRect(svg, iconRect)
        svg.getBBox = () => ({ x: 0, y: 0, width: 16, height: 16 })
        svg.getScreenCTM = () => ({
          b: 0,
          d: iconRect.height / 16,
          f: iconRect.top,
        })
        const span = svg.nextElementSibling
        setRect(span, textRect)
        setRect(span.firstChild, textRect)
      }

      wireIcon(
        'ic-good',
        { left: 0, top: 2, width: 16, height: 16 },
        { left: 22, top: 2, width: 60, height: 16 }
      )
      wireIcon(
        'ic-shift',
        { left: 0, top: 34, width: 16, height: 16 },
        { left: 22, top: 32, width: 60, height: 16 }
      )
      wireIcon(
        'ic-drift',
        { left: 0, top: 60, width: 12, height: 12 },
        { left: 18, top: 68, width: 60, height: 16 }
      )
    },
    ({ document }) => ({
      entries: measureIconTextPairs(document.body),
    })
  )

  assert.equal(entries.length, 3)

  assert.deepEqual(
    evaluateIconTextPairs([entries[0]], { context: 'good-icon' }),
    []
  )

  const shiftFailures = evaluateIconTextPairs([entries[1]], {
    context: 'shift-icon',
  })
  assert.equal(shiftFailures.length, 1)
  assert.match(shiftFailures[0], /manual vertical shift 2\.00px/)

  const driftFailures = evaluateIconTextPairs([entries[2]], {
    context: 'drift-icon',
  })
  assert.equal(driftFailures.length, 1)
  assert.match(driftFailures[0], /vertical center offset 10\.00px > 2\.5px/)
})

test('HIG user-select 契约：正常通过，控件可选或数据不可选时失败', () => {
  const goodReport = withMockDom(
    `
      <nav id="n" style="user-select:none">Nav</nav>
      <button id="b" style="user-select:none">Action</button>
      <table>
        <thead><tr><th id="h" style="user-select:none">Model</th></tr></thead>
        <tbody><tr><td id="d" style="user-select:text">gpt-4o</td></tr></tbody>
      </table>
      <code id="c" style="user-select:text">req_123</code>
    `,
    ({ document, setRect }) => {
      for (const id of ['n', 'b', 'h', 'd', 'c']) {
        setRect(document.getElementById(id), {
          left: 0,
          top: 0,
          width: 80,
          height: 24,
        })
      }
    },
    ({ document }) => measureUserSelectContract(document.body)
  )

  assert.deepEqual(
    evaluateUserSelectContract(goodReport, { context: 'good-us' }),
    []
  )

  const badReport = withMockDom(
    `
      <button id="b" style="user-select:text">Accidental Select</button>
      <table><tbody><tr><td id="d" style="user-select:none">Unselectable Log</td></tr></tbody></table>
    `,
    ({ document, setRect }) => {
      setRect(document.getElementById('b'), {
        left: 0,
        top: 0,
        width: 80,
        height: 32,
      })
      setRect(document.getElementById('d'), {
        left: 0,
        top: 40,
        width: 120,
        height: 24,
      })
    },
    ({ document }) => measureUserSelectContract(document.body)
  )

  const badFailures = evaluateUserSelectContract(badReport, {
    context: 'bad-us',
  })
  assert.equal(badFailures.length, 2)
  assert.match(badFailures[0], /chrome button.*expected "none"/)
  assert.match(badFailures[1], /data td.*expected "text"/)
})

test('空扫描（0 controls / 0 pairs / 0 nodes / 未观测静默刷新）不得空过', () => {
  const btnEmpty = evaluateButtonLines([], { context: 'empty-btn' })
  assert.equal(btnEmpty.length, 1)
  assert.match(btnEmpty[0], /measured 0 control\(s\).*empty scan must not pass/)

  const iconEmpty = evaluateIconTextPairs([], { context: 'empty-icon' })
  assert.equal(iconEmpty.length, 1)
  assert.match(iconEmpty[0], /measured 0 pair\(s\).*empty scan must not pass/)

  const usEmpty = evaluateUserSelectContract(
    { chromeCount: 0, dataCount: 0, chromeViolations: [], dataViolations: [] },
    { context: 'empty-us' }
  )
  assert.equal(usEmpty.length, 2)
  assert.match(usEmpty[0], /checked 0 chrome node/)
  assert.match(usEmpty[1], /checked 0 data node/)

  const quietUnobserved = evaluateQuietRefreshReport(
    { observed: false, skeletonFlashes: 0, opacityDimFlashes: 0 },
    { context: 'unobserved-quiet' }
  )
  assert.equal(quietUnobserved.length, 1)
  assert.match(quietUnobserved[0], /observer did not run/)
})

test('quiet-refresh 评估器：正常静默刷新通过，骨架屏闪烁/opacity-80 闪烁/scrollTop 漂移失败', () => {
  assert.deepEqual(
    evaluateQuietRefreshReport(
      {
        observed: true,
        skeletonFlashes: 0,
        opacityDimFlashes: 0,
        scrollDriftPx: 0,
      },
      { context: 'quiet-good' }
    ),
    []
  )

  const failures = evaluateQuietRefreshReport(
    {
      observed: true,
      skeletonFlashes: 2,
      opacityDimFlashes: 1,
      scrollDriftPx: -48,
    },
    { context: 'quiet-bad' }
  )
  assert.equal(failures.length, 3)
  assert.match(failures[0], /2 \[data-slot="skeleton"\] flash/)
  assert.match(failures[1], /flashed opacity-80/)
  assert.match(failures[2], /scrollTop drifted by -48px/)
})
