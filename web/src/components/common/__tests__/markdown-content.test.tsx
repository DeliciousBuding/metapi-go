import '@testing-library/jest-dom/vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import { MarkdownContent } from '../markdown-content'

afterEach(cleanup)

describe('shared Markdown content', () => {
  it('renders code and useful links while dropping scripts and unsafe destinations', () => {
    const { container } = render(
      <MarkdownContent>
        {
          '## Example\n\n```ts\nconst greeting = "你好"\n```\n\n[Documentation](https://example.com/docs)\n\n[Unsafe](javascript:alert%281%29)\n\n<script>alert(1)</script>\n\n<img src="https://example.com/tracker" onerror="alert(1)">\n\n![diagram](https://example.com/remote.png)'
        }
      </MarkdownContent>
    )
    expect(screen.getByRole('heading', { name: 'Example' })).toBeInTheDocument()
    expect(container.querySelector('code')).toHaveTextContent(
      'const greeting = "你好"'
    )
    const codeBlock = container.querySelector('pre')
    codeBlock?.focus()
    expect(codeBlock).toHaveFocus()
    expect(screen.getByRole('link', { name: 'Documentation' })).toHaveAttribute(
      'href',
      'https://example.com/docs'
    )
    expect(container.querySelector('a[href^="javascript:"]')).toBeNull()
    expect(container.querySelector('script, img, [onerror]')).toBeNull()
    expect(screen.getByText('diagram')).toBeInTheDocument()
  })

  it('renders headings h1-h6, paragraphs, inline styles, blockquotes, horizontal rules, and mailto links', () => {
    const { container } = render(
      <MarkdownContent>
        {[
          '# H1 Title',
          '## H2 Title',
          '### H3 Title',
          '#### H4 Title',
          '##### H5 Title',
          '###### H6 Title',
          '',
          'Normal **bold** and *italic* and ~~strike~~ and `inline()` plus ***both***.',
          '',
          '> Quoted line 1',
          '> Quoted **strong-quote** line 2',
          '',
          '---',
          '',
          'Contact [support](mailto:ops@example.com) or visit http://example.com/status.',
        ].join('\n')}
      </MarkdownContent>
    )

    for (let level = 1; level <= 6; level++) {
      expect(
        screen.getByRole('heading', { level, name: `H${level} Title` })
      ).toBeInTheDocument()
    }

    const strong = screen.getByText('bold')
    expect(strong.tagName).toBe('STRONG')
    expect(strong).toHaveClass('font-semibold')

    expect(screen.getByText('italic').tagName).toBe('EM')
    expect(screen.getByText('strike').tagName).toBe('DEL')
    expect(screen.getByText('inline()').tagName).toBe('CODE')

    const quote = container.querySelector('blockquote')
    expect(quote).not.toBeNull()
    expect(quote).toHaveTextContent('Quoted line 1')
    expect(quote).toHaveTextContent('Quoted strong-quote line 2')

    expect(container.querySelector('hr')).not.toBeNull()

    const mailto = screen.getByRole('link', { name: 'support' })
    expect(mailto).toHaveAttribute('href', 'mailto:ops@example.com')
    expect(mailto).toHaveAttribute('target', '_blank')
    expect(mailto).toHaveAttribute('rel', 'noopener noreferrer')

    const autolink = screen.getByRole('link', {
      name: 'http://example.com/status',
    })
    expect(autolink).toHaveAttribute('href', 'http://example.com/status')
    expect(autolink).toHaveAttribute('target', '_blank')
    expect(autolink).toHaveAttribute('rel', 'noopener noreferrer')
  })

  it('renders ordered and unordered lists including basic nesting', () => {
    const { container } = render(
      <MarkdownContent>
        {[
          '- Parent A',
          '  - Child A1',
          '  - Child A2',
          '- Parent B',
          '',
          '3. Step three',
          '4. Step four',
        ].join('\n')}
      </MarkdownContent>
    )

    const topUl = container.querySelector(':scope > div > ul')
    expect(topUl).not.toBeNull()
    expect(
      within(topUl as HTMLElement).getByText('Parent A')
    ).toBeInTheDocument()
    expect(
      within(topUl as HTMLElement).getByText('Child A1')
    ).toBeInTheDocument()
    expect(
      within(topUl as HTMLElement).getByText('Child A2')
    ).toBeInTheDocument()
    expect(
      within(topUl as HTMLElement).getByText('Parent B')
    ).toBeInTheDocument()
    expect(topUl?.querySelector('ul')).not.toBeNull()

    const ol = container.querySelector('ol')
    expect(ol).not.toBeNull()
    expect(ol).toHaveAttribute('start', '3')
    expect(
      within(ol as HTMLElement).getByText('Step three')
    ).toBeInTheDocument()
    expect(within(ol as HTMLElement).getByText('Step four')).toBeInTheDocument()
  })

  it('renders GFM tables with alignment and escaped pipes', () => {
    const { container } = render(
      <MarkdownContent>
        {[
          '| Model | Status | Notes |',
          '| :--- | :---: | ---: |',
          '| **gpt-4** | `ok` | a \\| b |',
          '| claude | [docs](https://example.com/claude) | 42 |',
        ].join('\n')}
      </MarkdownContent>
    )

    const table = screen.getByRole('table')
    expect(
      within(table).getByRole('columnheader', { name: 'Model' })
    ).toHaveClass('text-left')
    expect(
      within(table).getByRole('columnheader', { name: 'Status' })
    ).toHaveClass('text-center')
    expect(
      within(table).getByRole('columnheader', { name: 'Notes' })
    ).toHaveClass('text-right')
    expect(
      within(table).getByRole('cell', { name: 'gpt-4' })
    ).toBeInTheDocument()
    expect(
      within(table).getByRole('cell', { name: 'a | b' })
    ).toBeInTheDocument()
    expect(within(table).getByRole('link', { name: 'docs' })).toHaveAttribute(
      'href',
      'https://example.com/claude'
    )
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2)
  })

  it('blocks XSS vectors, dangerous protocols, and obfuscated protocol bypasses', () => {
    const hostilePayloads = [
      '[js-basic](javascript:alert(1))',
      '[js-upper](JaVaScRiPt:alert(1))',
      '[js-entity-tab](java&#x09;script:alert(1))',
      '[js-entity-nl](java&#10;script:alert(1))',
      '[js-percent](javascript%3Aalert(1))',
      '[js-whitespace](   javascript:alert(1))',
      '[js-angle](<javascript:alert(1)>)',
      '[data-uri](data:text/html,<script>alert(1)</script>)',
      '[vb-uri](vbscript:msgbox(1))',
      '[file-uri](file:///etc/passwd)',
      '[proto-relative](//evil.example/phish)',
      '[relative-route](/admin/delete)',
      '<script>window.__xss = 1</script>',
      '<SCRIPT SRC="https://evil.example/x.js"></SCRIPT>',
      '<img src=x onerror=alert(1)>',
      '<svg onload="alert(1)"><circle r="10"/></svg>',
      '<iframe src="https://evil.example"></iframe>',
      '<a href="javascript:alert(1)">raw-html-link</a>',
      '![img-xss](javascript:alert(1))',
      '![tracker](https://evil.example/pixel.gif)',
      '<!-- secret comment -->',
    ]

    const { container } = render(
      <MarkdownContent>{hostilePayloads.join('\n\n')}</MarkdownContent>
    )

    // No clickable links should survive from any hostile payload.
    expect(container.querySelectorAll('a')).toHaveLength(0)
    // No dangerous or executable HTML elements may ever exist in the DOM.
    expect(
      container.querySelector(
        'script, style, img, svg, iframe, object, embed, [onerror], [onload], [onclick], [onmouseover]'
      )
    ).toBeNull()
    // Script bodies and HTML comments must not leak.
    expect(container.textContent).not.toContain('window.__xss')
    expect(container.textContent).not.toContain('secret comment')
    // Link labels and image alt text degrade cleanly to visible text.
    expect(screen.getByText('js-basic')).toBeInTheDocument()
    expect(screen.getByText('data-uri')).toBeInTheDocument()
    expect(screen.getByText('img-xss')).toBeInTheDocument()
    expect(screen.getByText('tracker')).toBeInTheDocument()
  })

  it('never crashes on unclosed fences, unclosed inline markers, deep nesting, or arbitrary inputs', () => {
    const edgeCases = [
      '',
      '```ts\nconst unclosed = true',
      '~~~bash\necho "also unclosed',
      '**unclosed bold *and italic ~~and strike `and code',
      '[unclosed link(https://example.com',
      '![unclosed image(https://example.com/a.png',
      '[broken](https://example.com/a(b(c)',
      '> '.repeat(40) + 'deeply nested quote',
      '**'.repeat(40) + 'deeply nested bold',
      '| header only |\n| --- |',
      '| mismatched | cols |\n| --- |\n| a | b |',
      '\\*escaped\\* \\[not a link\\](https://example.com)',
      '<script>unclosed script tag without closing',
      '<!-- unclosed html comment',
    ]

    for (const sample of edgeCases) {
      const { container, unmount } = render(
        <MarkdownContent>{sample}</MarkdownContent>
      )
      expect(container.firstElementChild).not.toBeNull()
      expect(
        container.querySelector('script, img, iframe, svg, [onerror]')
      ).toBeNull()
      unmount()
    }
  })

  it('preserves raw code text verbatim inside fenced blocks without executing or stripping HTML', () => {
    const { container } = render(
      <MarkdownContent>
        {
          '```html\n<script>console.log("literal")</script>\n<img src="x" onerror="y">\n```'
        }
      </MarkdownContent>
    )

    expect(container.querySelector('script, img')).toBeNull()
    const code = container.querySelector('pre code')
    expect(code).not.toBeNull()
    expect(code?.textContent).toBe(
      '<script>console.log("literal")</script>\n<img src="x" onerror="y">'
    )
  })
})
