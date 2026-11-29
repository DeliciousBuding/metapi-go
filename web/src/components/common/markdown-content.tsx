// Zero-dependency static Markdown renderer backed by a pure React element tree.
// Never uses dangerouslySetInnerHTML; raw HTML is dropped/escaped, remote
// images degrade to plain alt text, and links are restricted to safe protocols.
import { Fragment, memo, type ReactNode } from 'react'

type InlineNode =
  | { type: 'text'; value: string }
  | { type: 'break' }
  | { type: 'code'; value: string }
  | { type: 'strong'; children: InlineNode[] }
  | { type: 'em'; children: InlineNode[] }
  | { type: 'del'; children: InlineNode[] }
  | { type: 'link'; href: string | null; children: InlineNode[] }
  | { type: 'image'; alt: string }

type ListItemNode = {
  children: BlockNode[]
}

type TableAlign = 'left' | 'center' | 'right' | null

type BlockNode =
  | { type: 'heading'; level: 1 | 2 | 3 | 4 | 5 | 6; content: InlineNode[] }
  | { type: 'paragraph'; content: InlineNode[] }
  | { type: 'code'; lang: string; value: string }
  | { type: 'blockquote'; children: BlockNode[] }
  | { type: 'list'; ordered: boolean; start: number; items: ListItemNode[] }
  | { type: 'hr' }
  | {
      type: 'table'
      headers: InlineNode[][]
      aligns: TableAlign[]
      rows: InlineNode[][][]
    }

const SAFE_PROTOCOLS = new Set(['http:', 'https:', 'mailto:'])

const MAX_INLINE_DEPTH = 16
const MAX_BLOCK_DEPTH = 12

// ASCII punctuation eligible for backslash escaping in CommonMark.
const ESCAPABLE_PUNCTUATION = new Set(
  Array.from('!"#$%&\'()*+,-./:;<=>?@[\\]^_`{|}~')
)

const NAMED_HTML_ENTITIES: Record<string, string> = {
  amp: '&',
  lt: '<',
  gt: '>',
  quot: '"',
  apos: "'",
  nbsp: ' ',
}

function decodeHtmlEntities(input: string): string {
  return input.replaceAll(
    /&(#x[0-9a-f]+|#[0-9]+|[a-z]+);/gi,
    (full, body: string) => {
      if (body.startsWith('#x') || body.startsWith('#X')) {
        const cp = Number.parseInt(body.slice(2), 16)
        if (!Number.isFinite(cp) || cp <= 0 || cp > 0x10ffff) return ''
        try {
          return String.fromCodePoint(cp)
        } catch {
          return ''
        }
      }
      if (body.startsWith('#')) {
        const cp = Number.parseInt(body.slice(1), 10)
        if (!Number.isFinite(cp) || cp <= 0 || cp > 0x10ffff) return ''
        try {
          return String.fromCodePoint(cp)
        } catch {
          return ''
        }
      }
      return NAMED_HTML_ENTITIES[body.toLowerCase()] ?? full
    }
  )
}

function stripAsciiControlAndSpaces(input: string): string {
  let out = ''
  for (let i = 0; i < input.length; i++) {
    const code = input.charCodeAt(i)
    if (code <= 0x20 || code === 0x7f) continue
    out += input[i]
  }
  return out
}

/**
 * Validates a Markdown link destination against an explicit protocol allowlist
 * (`http:`, `https:`, `mailto:`). Strips ASCII control chars / whitespace and
 * decodes HTML entities and percent-encoding before checking the scheme so
 * obfuscations like `java&#x09;script:`, `javascript%3a`, or `data:` are
 * rejected. Relative URLs and protocol-relative URLs (`//evil.example`) are
 * also rejected so untrusted Markdown cannot hijack app routes or inherit
 * schemes.
 */
function sanitizeHref(raw: string): string | null {
  const trimmed = raw.trim()
  if (!trimmed) return null

  const unboxed =
    trimmed.startsWith('<') && trimmed.endsWith('>')
      ? trimmed.slice(1, -1).trim()
      : trimmed
  if (!unboxed) return null

  // Decode entities and reject control-char / whitespace scheme smuggling.
  const entityDecoded = decodeHtmlEntities(unboxed)
  const compact = stripAsciiControlAndSpaces(entityDecoded)
  if (!compact || compact.startsWith('//')) return null

  // Inspect scheme before any percent-decoded sneaky scheme bypass.
  let percentDecoded = compact
  try {
    percentDecoded = decodeURIComponent(compact)
  } catch {
    // Malformed percent-encoding: still validate raw compact form below.
  }

  const candidateToCheck = stripAsciiControlAndSpaces(percentDecoded)
  const colonIdx = candidateToCheck.indexOf(':')
  if (colonIdx <= 0) return null

  const scheme = candidateToCheck.slice(0, colonIdx + 1).toLowerCase()
  if (!SAFE_PROTOCOLS.has(scheme)) return null

  // Ensure the URL itself parses cleanly with the exact same allowlisted scheme.
  try {
    const parsed = new URL(entityDecoded.trim())
    if (!SAFE_PROTOCOLS.has(parsed.protocol.toLowerCase())) return null
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      if (!parsed.hostname) return null
    }
    return parsed.href
  } catch {
    return null
  }
}

/**
 * Finds the matching closing `]` for an opening `[` at `openIdx`, respecting
 * backslash escapes, inline code spans, and nested brackets.
 */
function findMatchingBracket(text: string, openIdx: number): number {
  let depth = 0
  let i = openIdx
  while (i < text.length) {
    const ch = text[i]
    if (ch === '\\' && i + 1 < text.length) {
      i += 2
      continue
    }
    if (ch === '`') {
      const tickEnd = skipCodeSpan(text, i)
      if (tickEnd > i) {
        i = tickEnd
        continue
      }
    }
    if (ch === '[') {
      depth++
    } else if (ch === ']') {
      depth--
      if (depth === 0) return i
    }
    i++
  }
  return -1
}

function skipCodeSpan(text: string, start: number): number {
  let ticks = 0
  while (start + ticks < text.length && text[start + ticks] === '`') ticks++
  const delimiter = '`'.repeat(ticks)
  let pos = start + ticks
  while (pos < text.length) {
    const idx = text.indexOf(delimiter, pos)
    if (idx === -1) return -1
    // Closing delimiter must have exact same backtick count.
    const beforeOk = idx === 0 || text[idx - 1] !== '`'
    const afterOk = idx + ticks >= text.length || text[idx + ticks] !== '`'
    if (beforeOk && afterOk) {
      return idx + ticks
    }
    pos = idx + 1
  }
  return -1
}

/**
 * Parses a link/image destination starting immediately after `(`.
 * Supports `<dest>`, balanced nested parens like `javascript:alert(1)` or
 * `https://en.wikipedia.org/wiki/Foo_(bar)`, and optional quoted title.
 */
function parseLinkDestination(
  text: string,
  parenIdx: number
): { destination: string; endIdx: number } | null {
  if (text[parenIdx] !== '(') return null
  let i = parenIdx + 1
  while (i < text.length && (text[i] === ' ' || text[i] === '\t')) i++
  if (i >= text.length) return null

  let dest = ''
  if (text[i] === '<') {
    const closeAngle = text.indexOf('>', i + 1)
    if (closeAngle === -1) return null
    dest = text.slice(i + 1, closeAngle)
    i = closeAngle + 1
  } else {
    let parenDepth = 0
    const start = i
    while (i < text.length) {
      const ch = text[i]
      if (ch === '\\' && i + 1 < text.length) {
        i += 2
        continue
      }
      if (ch === '(') {
        parenDepth++
      } else if (ch === ')') {
        if (parenDepth === 0) break
        parenDepth--
      } else if (ch === ' ' || ch === '\t' || ch === '\n') {
        break
      }
      i++
    }
    dest = text.slice(start, i)
  }

  // Skip whitespace and optional title ("..." or '...' or (...)).
  while (i < text.length && (text[i] === ' ' || text[i] === '\t')) i++
  if (i < text.length && (text[i] === '"' || text[i] === "'")) {
    const quote = text[i]
    i++
    while (i < text.length && text[i] !== quote) {
      if (text[i] === '\\' && i + 1 < text.length) i += 2
      else i++
    }
    if (i >= text.length) return null
    i++
    while (i < text.length && (text[i] === ' ' || text[i] === '\t')) i++
  }

  if (text[i] !== ')') return null
  return { destination: dest, endIdx: i + 1 }
}

/**
 * Matches a raw HTML tag/comment/declaration/processing-instruction at `start`
 * so it can be stripped safely (matching `skipHtml`). Also drops `<script>` and
 * `<style>` blocks including their body text so script payloads never leak into
 * the DOM or text content.
 */
function matchHtmlToken(text: string, start: number): number {
  if (text[start] !== '<') return -1

  // HTML comment: <!-- ... -->
  if (text.startsWith('<!--', start)) {
    const close = text.indexOf('-->', start + 4)
    return close === -1 ? text.length : close + 3
  }

  // Script / style paired tags: drop entire block including content.
  const openRaw = text.slice(start).match(/^<(script|style)(?:\s[^>]*)?>/i)
  if (openRaw) {
    const tagName = openRaw[1]
    const closeRe = new RegExp(`</${tagName}\\s*>`, 'i')
    const rest = text.slice(start + openRaw[0].length)
    const closeMatch = closeRe.exec(rest)
    return closeMatch
      ? start + openRaw[0].length + closeMatch.index + closeMatch[0].length
      : text.length
  }

  // Standard opening, closing, or self-closing HTML tag (e.g. <img ...>, <b>, </b>, <br/>).
  const tagMatch = text
    .slice(start)
    .match(/^<\/?[a-z][a-z0-9-]*(?:\s+(?:[^>"']|"[^"]*"|'[^']*')*)?\s*\/?>/i)
  if (tagMatch) {
    return start + tagMatch[0].length
  }

  return -1
}

function findClosingDelimiter(
  text: string,
  from: number,
  delimiter: string
): number {
  let i = from
  while (i < text.length) {
    if (text[i] === '\\' && i + 1 < text.length) {
      i += 2
      continue
    }
    if (text[i] === '`') {
      const codeEnd = skipCodeSpan(text, i)
      if (codeEnd > i) {
        i = codeEnd
        continue
      }
    }
    if (text.startsWith(delimiter, i)) {
      // Avoid matching `**` as the closing delimiter for single `*` (or `__` for `_`).
      if (
        delimiter.length === 1 &&
        (delimiter === '*' || delimiter === '_') &&
        text[i + 1] === delimiter
      ) {
        i += 2
        continue
      }
      return i
    }
    i++
  }
  return -1
}

function isWordChar(ch: string | undefined): boolean {
  return ch !== undefined && /[a-z0-9]/i.test(ch)
}

function pushText(nodes: InlineNode[], value: string) {
  if (!value) return
  const last = nodes[nodes.length - 1]
  if (last && last.type === 'text') {
    last.value += value
  } else {
    nodes.push({ type: 'text', value })
  }
}

function parseInline(text: string, depth = 0): InlineNode[] {
  if (!text) return []
  if (depth >= MAX_INLINE_DEPTH) {
    return [{ type: 'text', value: text }]
  }

  const nodes: InlineNode[] = []
  let i = 0

  while (i < text.length) {
    const ch = text[i]

    // Backslash escape for Markdown punctuation.
    if (
      ch === '\\' &&
      i + 1 < text.length &&
      ESCAPABLE_PUNCTUATION.has(text[i + 1])
    ) {
      pushText(nodes, text[i + 1])
      i += 2
      continue
    }

    // Hard / soft line break inside a paragraph.
    if (ch === '\n') {
      nodes.push({ type: 'break' })
      i++
      continue
    }

    // Inline code span: `code` or ``code``
    if (ch === '`') {
      let ticks = 0
      while (i + ticks < text.length && text[i + ticks] === '`') ticks++
      const end = skipCodeSpan(text, i)
      if (end > i) {
        let code = text.slice(i + ticks, end - ticks)
        // CommonMark rule: strip one leading and one trailing space if both
        // exist and the span is not entirely spaces.
        if (
          code.length >= 2 &&
          code.startsWith(' ') &&
          code.endsWith(' ') &&
          code.trim().length > 0
        ) {
          code = code.slice(1, -1)
        }
        nodes.push({ type: 'code', value: code })
        i = end
        continue
      }
      pushText(nodes, '`'.repeat(ticks))
      i += ticks
      continue
    }

    // Raw HTML or autolink `<https://...>`
    if (ch === '<') {
      const autolink = text.slice(i).match(/^<([a-z][a-z0-9+.-]*:[^\s<>]+)>/i)
      if (autolink) {
        const safe = sanitizeHref(autolink[1])
        if (safe) {
          nodes.push({
            type: 'link',
            href: safe,
            children: [{ type: 'text', value: autolink[1] }],
          })
          i += autolink[0].length
          continue
        }
      }
      const htmlEnd = matchHtmlToken(text, i)
      if (htmlEnd > i) {
        i = htmlEnd
        continue
      }
    }

    // Image: ![alt](url) -> always render plain alt text, never <img>.
    if (ch === '!' && text[i + 1] === '[') {
      const closeBracket = findMatchingBracket(text, i + 1)
      if (closeBracket !== -1 && text[closeBracket + 1] === '(') {
        const dest = parseLinkDestination(text, closeBracket + 1)
        if (dest) {
          const alt = text.slice(i + 2, closeBracket)
          nodes.push({ type: 'image', alt })
          i = dest.endIdx
          continue
        }
      }
    }

    // Link: [label](url)
    if (ch === '[') {
      const closeBracket = findMatchingBracket(text, i)
      if (closeBracket !== -1 && text[closeBracket + 1] === '(') {
        const dest = parseLinkDestination(text, closeBracket + 1)
        if (dest) {
          const label = text.slice(i + 1, closeBracket)
          const href = sanitizeHref(dest.destination)
          nodes.push({
            type: 'link',
            href,
            children: parseInline(label, depth + 1),
          })
          i = dest.endIdx
          continue
        }
      }
    }

    // Strong + emphasis (***text*** or ___text___)
    if (
      (text.startsWith('***', i) || text.startsWith('___', i)) &&
      text[i + 3] &&
      text[i + 3] !== ' '
    ) {
      const delim = text.slice(i, i + 3)
      const close = findClosingDelimiter(text, i + 3, delim)
      if (close > i + 3) {
        nodes.push({
          type: 'strong',
          children: [
            {
              type: 'em',
              children: parseInline(text.slice(i + 3, close), depth + 1),
            },
          ],
        })
        i = close + 3
        continue
      }
    }

    // Strong (**text** or __text__)
    if (
      (text.startsWith('**', i) || text.startsWith('__', i)) &&
      text[i + 2] &&
      text[i + 2] !== ' '
    ) {
      const delim = text.slice(i, i + 2)
      const boundaryOk =
        delim === '**' || (!isWordChar(text[i - 1]) && text[i + 2] !== '_')
      if (boundaryOk) {
        const close = findClosingDelimiter(text, i + 2, delim)
        if (
          close > i + 2 &&
          text[close - 1] !== ' ' &&
          (delim === '**' || !isWordChar(text[close + 2]))
        ) {
          nodes.push({
            type: 'strong',
            children: parseInline(text.slice(i + 2, close), depth + 1),
          })
          i = close + 2
          continue
        }
      }
    }

    // Strikethrough (~~text~~)
    if (text.startsWith('~~', i) && text[i + 2] && text[i + 2] !== ' ') {
      const close = findClosingDelimiter(text, i + 2, '~~')
      if (close > i + 2 && text[close - 1] !== ' ') {
        nodes.push({
          type: 'del',
          children: parseInline(text.slice(i + 2, close), depth + 1),
        })
        i = close + 2
        continue
      }
    }

    // Emphasis (*text* or _text_)
    if ((ch === '*' || ch === '_') && text[i + 1] && text[i + 1] !== ' ') {
      const boundaryOk =
        ch === '*' || (!isWordChar(text[i - 1]) && text[i + 1] !== '_')
      if (boundaryOk) {
        const close = findClosingDelimiter(text, i + 1, ch)
        if (
          close > i + 1 &&
          text[close - 1] !== ' ' &&
          (ch === '*' || !isWordChar(text[close + 1]))
        ) {
          nodes.push({
            type: 'em',
            children: parseInline(text.slice(i + 1, close), depth + 1),
          })
          i = close + 1
          continue
        }
      }
    }

    // Bare HTTP(S) autolink (GFM).
    if (
      (text.startsWith('https://', i) || text.startsWith('http://', i)) &&
      (i === 0 || /[\s([{]/.test(text[i - 1]))
    ) {
      const urlMatch = text.slice(i).match(/^https?:\/\/[^\s<>()[\]]+/)
      if (urlMatch) {
        let rawUrl = urlMatch[0]
        // Trim trailing sentence punctuation.
        while (rawUrl.length > 0 && /[.,;:!?]$/.test(rawUrl)) {
          rawUrl = rawUrl.slice(0, -1)
        }
        const safe = sanitizeHref(rawUrl)
        if (safe) {
          nodes.push({
            type: 'link',
            href: safe,
            children: [{ type: 'text', value: rawUrl }],
          })
          i += rawUrl.length
          continue
        }
      }
    }

    pushText(nodes, ch)
    i++
  }

  return nodes
}

// --- Block-level parser -----------------------------------------------------

function isBlankLine(line: string): boolean {
  return line.trim().length === 0
}

function matchFenceOpen(
  line: string
): { marker: '`' | '~'; count: number; lang: string } | null {
  const match = line.match(/^\s{0,3}(`{3,}|~{3,})([^\n]*)$/)
  if (!match) return null
  const fence = match[1]
  const info = match[2].trim()
  // CommonMark: backtick fence info string cannot contain backticks.
  if (fence[0] === '`' && info.includes('`')) return null
  const lang = info.split(/\s+/)[0] ?? ''
  return {
    marker: fence[0] as '`' | '~',
    count: fence.length,
    lang,
  }
}

function isFenceClose(line: string, marker: '`' | '~', count: number): boolean {
  const trimmed = line.trim()
  if (trimmed.length < count) return false
  for (let i = 0; i < trimmed.length; i++) {
    if (trimmed[i] !== marker) return false
  }
  return true
}

function matchHeading(
  line: string
): { level: 1 | 2 | 3 | 4 | 5 | 6; text: string } | null {
  const match = line.match(/^\s{0,3}(#{1,6})(?:\s+(.*))?$/)
  if (!match) return null
  const level = match[1].length as 1 | 2 | 3 | 4 | 5 | 6
  const raw = (match[2] ?? '').replace(/\s+#+\s*$/, '').trim()
  return { level, text: raw }
}

function isHorizontalRule(line: string): boolean {
  const trimmed = line.trim()
  if (trimmed.length < 3) return false
  return /^([-*_])(?:\s*\1){2,}$/.test(trimmed)
}

function isBlockquoteLine(line: string): boolean {
  return /^\s{0,3}>/.test(line)
}

function stripBlockquotePrefix(line: string): string {
  return line.replace(/^\s{0,3}>\s?/, '')
}

type ListMarkerMatch = {
  indent: number
  ordered: boolean
  start: number
  contentIndent: number
  rest: string
}

function matchListMarker(line: string): ListMarkerMatch | null {
  const unordered = line.match(/^(\s*)([-*+])\s+(.*)$/)
  if (unordered) {
    const indent = unordered[1].length
    const markerWidth = unordered[2].length + 1
    return {
      indent,
      ordered: false,
      start: 1,
      contentIndent: indent + markerWidth,
      rest: unordered[3],
    }
  }
  const ordered = line.match(/^(\s*)(\d{1,9})[.)]\s+(.*)$/)
  if (ordered) {
    const indent = ordered[1].length
    const markerWidth = ordered[2].length + 2
    return {
      indent,
      ordered: true,
      start: Number.parseInt(ordered[2], 10),
      contentIndent: indent + markerWidth,
      rest: ordered[3],
    }
  }
  return null
}

function splitTableRow(line: string): string[] {
  let trimmed = line.trim()
  if (trimmed.startsWith('|')) trimmed = trimmed.slice(1)
  if (trimmed.endsWith('|') && !trimmed.endsWith('\\|')) {
    trimmed = trimmed.slice(0, -1)
  }

  const cells: string[] = []
  let current = ''
  let i = 0
  while (i < trimmed.length) {
    const ch = trimmed[i]
    if (ch === '\\' && trimmed[i + 1] === '|') {
      current += '|'
      i += 2
      continue
    }
    if (ch === '`') {
      const codeEnd = skipCodeSpan(trimmed, i)
      if (codeEnd > i) {
        current += trimmed.slice(i, codeEnd)
        i = codeEnd
        continue
      }
    }
    if (ch === '|') {
      cells.push(current.trim())
      current = ''
      i++
      continue
    }
    current += ch
    i++
  }
  cells.push(current.trim())
  return cells
}

function parseTableSeparator(line: string): TableAlign[] | null {
  if (!line.includes('|') && !line.includes('-')) return null
  const cells = splitTableRow(line)
  if (cells.length === 0) return null
  const aligns: TableAlign[] = []
  for (const cell of cells) {
    const t = cell.trim()
    if (!/^:?-{1,}:?$/.test(t)) return null
    const left = t.startsWith(':')
    const right = t.endsWith(':')
    if (left && right) aligns.push('center')
    else if (right) aligns.push('right')
    else if (left) aligns.push('left')
    else aligns.push(null)
  }
  return aligns
}

function isTableStart(lines: string[], idx: number): TableAlign[] | null {
  if (idx + 1 >= lines.length) return null
  const headerLine = lines[idx]
  if (!headerLine.includes('|')) return null
  const aligns = parseTableSeparator(lines[idx + 1])
  if (!aligns) return null
  const headerCells = splitTableRow(headerLine)
  if (headerCells.length !== aligns.length) return null
  return aligns
}

function isBlockHtmlStart(line: string): boolean {
  const trimmed = line.trim()
  return (
    trimmed.startsWith('<!--') ||
    /^<(?:script|style)\b/i.test(trimmed) ||
    /^<\/?(?:div|section|article|aside|header|footer|nav|main|table|thead|tbody|tr|td|th|ul|ol|li|p|pre|blockquote|hr|br|img|iframe|object|embed|svg|math|form|input|button|details|summary|figure|figcaption|h[1-6])\b[^>]*\/?>$/i.test(
      trimmed
    )
  )
}

function consumeBlockHtml(lines: string[], start: number): number {
  const trimmed = lines[start].trim()

  if (trimmed.startsWith('<!--')) {
    let i = start
    while (i < lines.length) {
      if (lines[i].includes('-->')) return i + 1
      i++
    }
    return lines.length
  }

  const rawBlock = trimmed.match(/^<(script|style)\b/i)
  if (rawBlock) {
    const closeRe = new RegExp(`</${rawBlock[1]}\\s*>`, 'i')
    let i = start
    while (i < lines.length) {
      if (closeRe.test(lines[i])) return i + 1
      i++
    }
    return lines.length
  }

  return start + 1
}

function startsNewBlock(lines: string[], idx: number): boolean {
  const line = lines[idx]
  if (isBlankLine(line)) return true
  if (matchFenceOpen(line)) return true
  if (matchHeading(line)) return true
  if (isHorizontalRule(line)) return true
  if (isBlockquoteLine(line)) return true
  if (matchListMarker(line)) return true
  if (isTableStart(lines, idx)) return true
  if (isBlockHtmlStart(line)) return true
  return false
}

function parseBlocks(markdown: string, depth = 0): BlockNode[] {
  if (!markdown) return []
  const normalized = markdown.replaceAll('\r\n', '\n').replaceAll('\r', '\n')
  if (depth >= MAX_BLOCK_DEPTH) {
    return [{ type: 'paragraph', content: parseInline(normalized.trim()) }]
  }

  const lines = normalized.split('\n')
  const blocks: BlockNode[] = []
  let i = 0

  while (i < lines.length) {
    const line = lines[i]

    if (isBlankLine(line)) {
      i++
      continue
    }

    // Fenced code block (``` or ~~~)
    const fence = matchFenceOpen(line)
    if (fence) {
      const codeLines: string[] = []
      i++
      while (
        i < lines.length &&
        !isFenceClose(lines[i], fence.marker, fence.count)
      ) {
        codeLines.push(lines[i])
        i++
      }
      if (i < lines.length) i++ // consume closing fence when present
      blocks.push({
        type: 'code',
        lang: fence.lang,
        value: codeLines.join('\n'),
      })
      continue
    }

    // Block HTML (e.g. standalone <script>...</script>, <img ...>, <!-- ... -->)
    if (isBlockHtmlStart(line)) {
      i = consumeBlockHtml(lines, i)
      continue
    }

    // ATX Heading (# .. ######)
    const heading = matchHeading(line)
    if (heading) {
      blocks.push({
        type: 'heading',
        level: heading.level,
        content: parseInline(heading.text),
      })
      i++
      continue
    }

    // Horizontal rule
    if (isHorizontalRule(line)) {
      blocks.push({ type: 'hr' })
      i++
      continue
    }

    // GFM Table
    const tableAligns = isTableStart(lines, i)
    if (tableAligns) {
      const headers = splitTableRow(lines[i]).map((cell) => parseInline(cell))
      i += 2
      const rows: InlineNode[][][] = []
      while (
        i < lines.length &&
        !isBlankLine(lines[i]) &&
        lines[i].includes('|')
      ) {
        if (matchFenceOpen(lines[i]) || matchHeading(lines[i])) break
        const rawCells = splitTableRow(lines[i])
        const normalizedRow: InlineNode[][] = []
        for (let c = 0; c < tableAligns.length; c++) {
          normalizedRow.push(parseInline(rawCells[c] ?? ''))
        }
        rows.push(normalizedRow)
        i++
      }
      blocks.push({
        type: 'table',
        headers,
        aligns: tableAligns,
        rows,
      })
      continue
    }

    // Blockquote
    if (isBlockquoteLine(line)) {
      const quoteLines: string[] = []
      while (i < lines.length && isBlockquoteLine(lines[i])) {
        quoteLines.push(stripBlockquotePrefix(lines[i]))
        i++
      }
      blocks.push({
        type: 'blockquote',
        children: parseBlocks(quoteLines.join('\n'), depth + 1),
      })
      continue
    }

    // Unordered or ordered list (with nested lists and continuation lines)
    const firstList = matchListMarker(line)
    if (firstList) {
      const listIndent = firstList.indent
      const ordered = firstList.ordered
      const start = firstList.start
      const items: ListItemNode[] = []

      while (i < lines.length) {
        const marker = matchListMarker(lines[i])
        if (
          !marker ||
          marker.indent !== listIndent ||
          marker.ordered !== ordered
        ) {
          break
        }
        const itemLines: string[] = [marker.rest]
        const contentIndent = marker.contentIndent
        i++

        while (i < lines.length) {
          const nextLine = lines[i]
          if (isBlankLine(nextLine)) {
            // Look ahead: keep blank line only if followed by indented content
            // belonging to this item.
            let look = i + 1
            while (look < lines.length && isBlankLine(lines[look])) look++
            if (look < lines.length) {
              const nextIndent = nextLineIndent(lines[look])
              if (nextIndent >= contentIndent) {
                itemLines.push('')
                i++
                continue
              }
            }
            break
          }

          const nextIndent = nextLineIndent(nextLine)
          const nextMarker = matchListMarker(nextLine)

          // Same-level sibling item ends current item.
          if (nextMarker && nextMarker.indent <= listIndent) {
            break
          }

          // Indented nested list or continuation line belongs to this item.
          if (nextIndent > listIndent) {
            const strip = Math.min(nextIndent, contentIndent)
            itemLines.push(nextLine.slice(strip))
            i++
            continue
          }

          // Lazy continuation line unless it starts another block construct.
          if (!startsNewBlock(lines, i)) {
            itemLines.push(nextLine.trim())
            i++
            continue
          }
          break
        }

        const parsedItemBlocks = parseBlocks(itemLines.join('\n'), depth + 1)
        items.push({ children: parsedItemBlocks })

        // Skip blank lines between loose list items of the same list.
        let blankScan = i
        while (blankScan < lines.length && isBlankLine(lines[blankScan])) {
          blankScan++
        }
        if (blankScan > i && blankScan < lines.length) {
          const afterBlank = matchListMarker(lines[blankScan])
          if (
            afterBlank &&
            afterBlank.indent === listIndent &&
            afterBlank.ordered === ordered
          ) {
            i = blankScan
          }
        }
      }

      blocks.push({ type: 'list', ordered, start, items })
      continue
    }

    // Paragraph (collect until blank line or next block construct)
    const paraLines: string[] = [line]
    i++
    while (i < lines.length && !startsNewBlock(lines, i)) {
      paraLines.push(lines[i])
      i++
    }
    const content = parseInline(paraLines.join('\n').trim())
    if (content.length > 0) {
      blocks.push({ type: 'paragraph', content })
    }
  }

  return blocks
}

function nextLineIndent(line: string): number {
  let count = 0
  while (count < line.length && (line[count] === ' ' || line[count] === '\t')) {
    count++
  }
  return count
}

// --- React renderer ---------------------------------------------------------

function renderInlineNodes(
  nodes: InlineNode[],
  keyPrefix: string
): ReactNode[] {
  const out: ReactNode[] = []
  let seq = 0
  for (const node of nodes) {
    const key = `${keyPrefix}-${seq++}`
    switch (node.type) {
      case 'text':
        out.push(<Fragment key={key}>{node.value}</Fragment>)
        break
      case 'break':
        out.push(<br key={key} />)
        break
      case 'code':
        out.push(
          <code
            key={key}
            className='bg-muted rounded px-1 py-0.5 font-mono text-[0.85em]'
          >
            {node.value}
          </code>
        )
        break
      case 'strong':
        out.push(
          <strong key={key} className='font-semibold'>
            {renderInlineNodes(node.children, key)}
          </strong>
        )
        break
      case 'em':
        out.push(<em key={key}>{renderInlineNodes(node.children, key)}</em>)
        break
      case 'del':
        out.push(<del key={key}>{renderInlineNodes(node.children, key)}</del>)
        break
      case 'link':
        out.push(
          node.href ? (
            <a
              key={key}
              href={node.href}
              target='_blank'
              rel='noopener noreferrer'
            >
              {renderInlineNodes(node.children, key)}
            </a>
          ) : (
            <span key={key}>{renderInlineNodes(node.children, key)}</span>
          )
        )
        break
      case 'image':
        out.push(<span key={key}>{node.alt}</span>)
        break
    }
  }
  return out
}

function alignmentClass(align: TableAlign): string | undefined {
  if (align === 'center') return 'text-center'
  if (align === 'right') return 'text-right'
  if (align === 'left') return 'text-left'
  return undefined
}

function renderHeading(
  level: 1 | 2 | 3 | 4 | 5 | 6,
  content: InlineNode[],
  key: string
): ReactNode {
  const children = renderInlineNodes(content, key)
  switch (level) {
    case 1:
      return <h1 key={key}>{children}</h1>
    case 2:
      return <h2 key={key}>{children}</h2>
    case 3:
      return <h3 key={key}>{children}</h3>
    case 4:
      return (
        <h4 key={key} className='text-sm font-semibold'>
          {children}
        </h4>
      )
    case 5:
      return (
        <h5 key={key} className='text-xs font-semibold'>
          {children}
        </h5>
      )
    case 6:
      return (
        <h6 key={key} className='text-muted-foreground text-xs font-semibold'>
          {children}
        </h6>
      )
  }
}

function renderBlockNodes(blocks: BlockNode[], keyPrefix: string): ReactNode[] {
  const out: ReactNode[] = []
  let seq = 0

  for (const block of blocks) {
    const key = `${keyPrefix}-b${seq++}`
    switch (block.type) {
      case 'heading':
        out.push(renderHeading(block.level, block.content, key))
        break
      case 'paragraph':
        out.push(<p key={key}>{renderInlineNodes(block.content, key)}</p>)
        break
      case 'code':
        out.push(
          <pre
            key={key}
            tabIndex={0}
            className='bg-muted focus-visible:outline-ring max-w-full overflow-x-auto rounded-lg border p-3 text-xs'
          >
            <code
              className={
                block.lang ? `language-${block.lang} font-mono` : 'font-mono'
              }
            >
              {block.value}
            </code>
          </pre>
        )
        break
      case 'blockquote':
        out.push(
          <blockquote
            key={key}
            className='border-border text-muted-foreground space-y-2 border-l-2 pl-3'
          >
            {renderBlockNodes(block.children, key)}
          </blockquote>
        )
        break
      case 'hr':
        out.push(<hr key={key} className='border-border my-3' />)
        break
      case 'list': {
        const listItems: ReactNode[] = []
        let itemSeq = 0
        for (const item of block.items) {
          const itemKey = `${key}-i${itemSeq++}`
          // Tight single-paragraph list items render inline without an extra <p> wrapper.
          const isSingleParagraph =
            item.children.length === 1 && item.children[0].type === 'paragraph'
          listItems.push(
            <li key={itemKey} className='space-y-1'>
              {isSingleParagraph && item.children[0].type === 'paragraph'
                ? renderInlineNodes(item.children[0].content, itemKey)
                : renderBlockNodes(item.children, itemKey)}
            </li>
          )
        }
        out.push(
          block.ordered ? (
            <ol
              key={key}
              start={block.start !== 1 ? block.start : undefined}
              className='space-y-1'
            >
              {listItems}
            </ol>
          ) : (
            <ul key={key} className='space-y-1'>
              {listItems}
            </ul>
          )
        )
        break
      }
      case 'table': {
        const headerCells: ReactNode[] = []
        let hSeq = 0
        for (const cell of block.headers) {
          const cellKey = `${key}-h${hSeq}`
          headerCells.push(
            <th
              key={cellKey}
              className={`border-border bg-muted/50 border-b px-2.5 py-1.5 text-left font-medium ${alignmentClass(block.aligns[hSeq] ?? null) ?? ''}`}
            >
              {renderInlineNodes(cell, cellKey)}
            </th>
          )
          hSeq++
        }

        const bodyRows: ReactNode[] = []
        let rSeq = 0
        for (const row of block.rows) {
          const rowKey = `${key}-r${rSeq++}`
          const rowCells: ReactNode[] = []
          let cSeq = 0
          for (const cell of row) {
            const cellKey = `${rowKey}-c${cSeq}`
            rowCells.push(
              <td
                key={cellKey}
                className={`border-border border-b px-2.5 py-1.5 align-top ${alignmentClass(block.aligns[cSeq] ?? null) ?? ''}`}
              >
                {renderInlineNodes(cell, cellKey)}
              </td>
            )
            cSeq++
          }
          bodyRows.push(<tr key={rowKey}>{rowCells}</tr>)
        }

        out.push(
          <div key={key} className='max-w-full overflow-x-auto'>
            <table className='border-border w-full border-collapse border'>
              <thead>
                <tr>{headerCells}</tr>
              </thead>
              <tbody>{bodyRows}</tbody>
            </table>
          </div>
        )
        break
      }
    }
  }

  return out
}

export const MarkdownContent = memo(function MarkdownContent({
  children,
}: {
  children: string
}) {
  const blocks = parseBlocks(typeof children === 'string' ? children : '')
  return (
    <div className='[&_pre]:bg-muted [&_a]:text-primary min-w-0 space-y-3 [overflow-wrap:anywhere] [&_a]:underline [&_h1]:text-lg [&_h1]:font-semibold [&_h2]:text-base [&_h2]:font-semibold [&_h3]:text-sm [&_h3]:font-semibold [&_ol]:list-decimal [&_ol]:pl-5 [&_pre]:max-w-full [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:p-3 [&_pre]:text-xs [&_table]:text-xs [&_ul]:list-disc [&_ul]:pl-5'>
      {renderBlockNodes(blocks, 'md')}
    </div>
  )
})
