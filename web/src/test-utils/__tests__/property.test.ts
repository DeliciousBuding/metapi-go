// @vitest-environment node

import { describe, expect, it } from 'vitest'

import { createRng, forAll, shrinkArray, shrinkNumber } from '../property'

describe('test-utils/property', () => {
  it('createRng produces identical sequences for identical seeds', () => {
    const a = createRng(0x123456)
    const b = createRng(0x123456)
    const seqA = Array.from({ length: 20 }, () => a.int(-100, 100))
    const seqB = Array.from({ length: 20 }, () => b.int(-100, 100))
    expect(seqA).toEqual(seqB)
  })

  it('forAll reports seed, failing label, and shrunk counterexample on failure', () => {
    expect(() =>
      forAll(
        (rng) => rng.int(10, 500),
        (n) => {
          expect(n).toBeLessThan(20)
        },
        { runs: 50, seed: 42, shrink: shrinkNumber }
      )
    ).toThrow(/seed=42[\s\S]*shrunk in \d+ step\(s\)[\s\S]*Counterexample:/)
  })

  it('shrinkArray yields empty array and smaller slices', () => {
    const candidates = [...shrinkArray(['a', 'b', 'c'])]
    expect(candidates[0]).toEqual([])
    expect(candidates).toContainEqual(['b', 'c'])
    expect(candidates).toContainEqual(['a', 'c'])
    expect(candidates).toContainEqual(['a', 'b'])
  })
})
