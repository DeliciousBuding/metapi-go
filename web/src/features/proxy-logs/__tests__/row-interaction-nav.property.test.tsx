// metapi-go/features/proxy-logs — property-based tests for row interaction,
// selection guards, and j/k detail-sheet keyboard navigation.

import { cleanup, fireEvent, render } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { forAll, shrinkArray, type Rng } from '@/test-utils/property'

import {
  isEditableKeyboardTarget,
  resolveDetailNavigation,
  useDetailSheetKeyboardNav,
} from '../lib/detail-navigation'
import {
  handleProxyLogRowClick,
  handleProxyLogRowKeyDown,
  isInteractiveRowTarget,
} from '../lib/row-interaction'

afterEach(() => {
  vi.restoreAllMocks()
  cleanup()
})

const NAV_KEYS = [
  'j',
  'k',
  'ArrowDown',
  'ArrowUp',
  'Enter',
  'Escape',
  'a',
] as const

function SheetNavHarness({
  length,
  initialIndex,
  onIndexChange,
}: {
  length: number
  initialIndex: number
  onIndexChange: (index: number) => void
}) {
  const [index, setIndex] = useState(initialIndex)
  const nav = resolveDetailNavigation(index, length)
  useDetailSheetKeyboardNav({
    open: true,
    hasPrev: nav.hasPrev,
    hasNext: nav.hasNext,
    onPrev: () => {
      if (nav.prevIndex !== null) {
        setIndex(nav.prevIndex)
        onIndexChange(nav.prevIndex)
      }
    },
    onNext: () => {
      if (nav.nextIndex !== null) {
        setIndex(nav.nextIndex)
        onIndexChange(nav.nextIndex)
      }
    },
  })
  return (
    <div data-testid='harness' data-index={index}>
      <input data-testid='editable-input' />
      <textarea data-testid='editable-textarea' />
    </div>
  )
}

describe('proxy-logs row interaction & detail navigation — property-based invariants', () => {
  it('resolveDetailNavigation keeps indices strictly within [0, length - 1] for any (index, length) pair', () => {
    forAll(
      (rng: Rng) => ({
        length: rng.pick([-5, 0, 1, 2, rng.int(0, 100), Number.NaN, 1.5]),
        currentIndex: rng.pick([
          -10,
          -1,
          0,
          1,
          rng.int(-5, 110),
          Number.NaN,
          0.5,
        ]),
      }),
      ({ currentIndex, length }) => {
        const nav = resolveDetailNavigation(currentIndex, length)
        if (
          !Number.isInteger(length) ||
          length <= 0 ||
          !Number.isInteger(currentIndex) ||
          currentIndex < 0 ||
          currentIndex >= length
        ) {
          expect(nav).toEqual({
            hasPrev: false,
            hasNext: false,
            prevIndex: null,
            nextIndex: null,
          })
          return
        }
        if (nav.hasPrev) {
          expect(nav.prevIndex).toBe(currentIndex - 1)
          expect(nav.prevIndex).toBeGreaterThanOrEqual(0)
          expect(nav.prevIndex).toBeLessThan(length)
        } else {
          expect(nav.prevIndex).toBeNull()
        }
        if (nav.hasNext) {
          expect(nav.nextIndex).toBe(currentIndex + 1)
          expect(nav.nextIndex).toBeGreaterThanOrEqual(0)
          expect(nav.nextIndex).toBeLessThan(length)
        } else {
          expect(nav.nextIndex).toBeNull()
        }
      },
      { runs: 400, seed: 0x4001 }
    )
  })

  it('random j/k/ArrowUp/ArrowDown navigation sequences never leave [0, length - 1] and ignore modifiers/editable targets', () => {
    type KeyEventSpec = {
      key: (typeof NAV_KEYS)[number]
      withModifier: boolean
      fromEditable: boolean
    }
    type SequenceCase = {
      length: number
      startIndex: number
      events: KeyEventSpec[]
    }

    forAll<SequenceCase>(
      (rng) => {
        const length = rng.int(1, 12)
        const startIndex = rng.int(0, length - 1)
        const events = rng.array<KeyEventSpec>(
          (r) => ({
            key: r.pick(NAV_KEYS),
            withModifier: r.bool(0.25),
            fromEditable: r.bool(0.2),
          }),
          1,
          16
        )
        return { length, startIndex, events }
      },
      ({ length, startIndex, events }) => {
        let expectedIndex = startIndex
        const observed: number[] = []
        const { getByTestId, unmount } = render(
          <SheetNavHarness
            length={length}
            initialIndex={startIndex}
            onIndexChange={(next) => observed.push(next)}
          />
        )
        try {
          const input = getByTestId('editable-input')
          for (const spec of events) {
            const target = spec.fromEditable ? input : window
            fireEvent.keyDown(target, {
              key: spec.key,
              ctrlKey: spec.withModifier,
            })
            if (!spec.withModifier && !spec.fromEditable) {
              if (
                (spec.key === 'k' || spec.key === 'ArrowUp') &&
                expectedIndex > 0
              ) {
                expectedIndex -= 1
              } else if (
                (spec.key === 'j' || spec.key === 'ArrowDown') &&
                expectedIndex < length - 1
              ) {
                expectedIndex += 1
              }
            }
            const actualIndex = Number(
              getByTestId('harness').getAttribute('data-index')
            )
            expect(actualIndex).toBe(expectedIndex)
            expect(actualIndex).toBeGreaterThanOrEqual(0)
            expect(actualIndex).toBeLessThan(length)
          }
          for (const idx of observed) {
            expect(idx).toBeGreaterThanOrEqual(0)
            expect(idx).toBeLessThan(length)
          }
        } finally {
          unmount()
        }
      },
      { runs: 60, seed: 0x4002 }
    )
  })

  it('row click selection guard strictly blocks activation iff selection text is non-empty or target is interactive', () => {
    const selectionPool = [
      '',
      ' ',
      'gpt-5-mini',
      'req_01JXYZ',
      '2026-08-21 15:04:05',
      '\n',
      'a',
      null,
    ] as const
    const interactiveTags = [
      'button',
      'a',
      'input',
      'select',
      'textarea',
    ] as const
    const passiveTags = ['span', 'div', 'code', 'time', 'td'] as const

    forAll(
      (rng) => ({
        selectionText: rng.bool(0.5)
          ? rng.pick(selectionPool)
          : rng.string(0, 20),
        isInteractive: rng.bool(),
        tag: rng.pick(interactiveTags),
        passiveTag: rng.pick(passiveTags),
        nestedSpan: rng.bool(),
      }),
      ({ selectionText, isInteractive, tag, passiveTag, nestedSpan }) => {
        const container = document.createElement('div')
        const node = document.createElement(isInteractive ? tag : passiveTag)
        let target: HTMLElement = node
        if (
          nestedSpan &&
          tag !== 'input' &&
          tag !== 'textarea' &&
          tag !== 'select'
        ) {
          const child = document.createElement('span')
          node.appendChild(child)
          target = child
        }
        container.appendChild(node)

        expect(isInteractiveRowTarget(target)).toBe(isInteractive)

        vi.spyOn(window, 'getSelection').mockReturnValue(
          selectionText === null
            ? null
            : ({ toString: () => selectionText } as Selection)
        )

        const onActivate = vi.fn()
        handleProxyLogRowClick(
          { target } as unknown as React.MouseEvent<HTMLElement>,
          onActivate
        )

        const hasSelection = Boolean(selectionText)
        if (isInteractive || hasSelection) {
          expect(onActivate).not.toHaveBeenCalled()
        } else {
          expect(onActivate).toHaveBeenCalledTimes(1)
        }
      },
      { runs: 300, seed: 0x4003 }
    )
  })

  it('row keyDown activates only for Enter/Space on non-interactive targets and detects editable targets', () => {
    const keys = [
      'Enter',
      ' ',
      'Escape',
      'Tab',
      'j',
      'k',
      'a',
      'ArrowDown',
    ] as const
    const editableRoles = ['combobox', 'listbox', 'slider', 'textbox'] as const

    forAll(
      (rng) => ({
        key: rng.pick(keys),
        interactive: rng.bool(),
        role: rng.bool(0.5) ? rng.pick(editableRoles) : 'button',
      }),
      ({ key, interactive, role }) => {
        const el = document.createElement(interactive ? 'button' : 'div')
        el.setAttribute('role', role)
        const expectedEditable = (editableRoles as readonly string[]).includes(
          role
        )
        expect(isEditableKeyboardTarget(el)).toBe(expectedEditable)

        const preventDefault = vi.fn()
        const onActivate = vi.fn()
        handleProxyLogRowKeyDown(
          {
            key,
            target: el,
            preventDefault,
          } as unknown as React.KeyboardEvent<HTMLElement>,
          onActivate
        )

        const shouldActivate = (key === 'Enter' || key === ' ') && !interactive
        if (shouldActivate) {
          expect(onActivate).toHaveBeenCalledTimes(1)
          expect(preventDefault).toHaveBeenCalledTimes(1)
        } else {
          expect(onActivate).not.toHaveBeenCalled()
          expect(preventDefault).not.toHaveBeenCalled()
        }
      },
      { runs: 250, seed: 0x4004 }
    )
  })

  it('shrinkArray helper reduces failing sequences cleanly (smoke check on test-utils)', () => {
    const shrunk = [...shrinkArray([1, 2, 3, 4])]
    expect(shrunk[0]).toEqual([])
    expect(shrunk).toContainEqual([1, 2])
    expect(shrunk).toContainEqual([3, 4])
  })
})
