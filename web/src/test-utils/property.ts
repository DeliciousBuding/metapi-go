// metapi-go/test-utils — zero-dependency deterministic property-based testing
// helper. Uses a seeded Mulberry32 PRNG so every failure is 100% reproducible
// across local runs and CI, prints the failing seed + iteration + serialized
// counterexample, and supports optional shrinking to surface minimal cases.

export interface Rng {
  /** Uniform float in [0, 1). */
  next(): number
  /** Uniform integer in [min, max] (inclusive). */
  int(min: number, max: number): number
  /** Uniform float in [min, max). */
  float(min: number, max: number): number
  /** Bernoulli coin flip with probability `p` of returning true. */
  bool(p?: number): boolean
  /** Pick one element uniformly from a non-empty readonly array. */
  pick<T>(items: readonly T[]): T
  /** Generate an array with length in [minLen, maxLen]. */
  array<T>(gen: (rng: Rng) => T, minLen: number, maxLen: number): T[]
  /** Generate a string of length in [minLen, maxLen] from `alphabet`. */
  string(minLen: number, maxLen: number, alphabet?: string): string
}

const DEFAULT_ALPHABET =
  'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:?&= %'

/** Create a deterministic Mulberry32 PRNG from a 32-bit integer seed. */
export function createRng(seed: number): Rng {
  let state = seed >>> 0

  function next(): number {
    state = (state + 0x6d2b79f5) >>> 0
    let t = Math.imul(state ^ (state >>> 15), 1 | state)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }

  const rng: Rng = {
    next,
    int(min: number, max: number): number {
      const lo = Math.ceil(min)
      const hi = Math.floor(max)
      if (hi <= lo) return lo
      return lo + Math.floor(next() * (hi - lo + 1))
    },
    float(min: number, max: number): number {
      return min + next() * (max - min)
    },
    bool(p = 0.5): boolean {
      return next() < p
    },
    pick<T>(items: readonly T[]): T {
      return items[Math.floor(next() * items.length)] as T
    },
    array<T>(gen: (r: Rng) => T, minLen: number, maxLen: number): T[] {
      const len = rng.int(minLen, maxLen)
      const out: T[] = []
      for (let i = 0; i < len; i += 1) {
        out.push(gen(rng))
      }
      return out
    },
    string(
      minLen: number,
      maxLen: number,
      alphabet = DEFAULT_ALPHABET
    ): string {
      const len = rng.int(minLen, maxLen)
      let out = ''
      for (let i = 0; i < len; i += 1) {
        out += alphabet[Math.floor(next() * alphabet.length)]
      }
      return out
    },
  }

  return rng
}

export interface ForAllOptions<T> {
  /** Number of random iterations to execute (default 300). */
  runs?: number
  /** Deterministic PRNG seed (default 0x5eed1234). */
  seed?: number
  /** Explicit boundary cases always evaluated before random runs. */
  examples?: readonly T[]
  /** Optional shrinker returning simpler candidates to minimize a counterexample. */
  shrink?: (value: T) => Iterable<T>
  /** Maximum shrinking steps (default 64). */
  maxShrinkSteps?: number
}

function formatCounterexample(value: unknown): string {
  try {
    return JSON.stringify(value, (_key, item: unknown) => {
      if (typeof item === 'number') {
        if (Number.isNaN(item)) return 'NaN'
        if (item === Infinity) return 'Infinity'
        if (item === -Infinity) return '-Infinity'
        if (Object.is(item, -0)) return '-0'
      }
      if (item instanceof Date) {
        return `Date(${Number.isNaN(item.getTime()) ? 'Invalid' : item.toISOString()})`
      }
      return item
    })
  } catch {
    return String(value)
  }
}

function tryShrink<T>(
  initial: T,
  initialError: unknown,
  predicate: (value: T) => void,
  shrink: (value: T) => Iterable<T>,
  maxSteps: number
): { value: T; error: unknown; steps: number } {
  let current = initial
  let currentError = initialError
  let steps = 0

  while (steps < maxSteps) {
    let improved = false
    for (const candidate of shrink(current)) {
      try {
        predicate(candidate)
      } catch (candidateError) {
        current = candidate
        currentError = candidateError
        steps += 1
        improved = true
        break
      }
    }
    if (!improved) break
  }

  return { value: current, error: currentError, steps }
}

/**
 * Run a property assertion across optional explicit boundary `examples` plus
 * `runs` deterministically generated values. On failure, optionally shrinks
 * the counterexample and throws an error carrying the seed, iteration index,
 * and serialized failing input.
 */
export function forAll<T>(
  generator: (rng: Rng) => T,
  predicate: (value: T) => void,
  options: ForAllOptions<T> = {}
): void {
  const {
    runs = 300,
    seed = 0x5eed1234,
    examples = [],
    shrink,
    maxShrinkSteps = 64,
  } = options

  const checkCase = (value: T, label: string) => {
    try {
      predicate(value)
    } catch (error) {
      const reduced = shrink
        ? tryShrink(value, error, predicate, shrink, maxShrinkSteps)
        : { value, error, steps: 0 }
      const detail =
        reduced.error instanceof Error
          ? reduced.error.message
          : String(reduced.error)
      const shrinkInfo =
        reduced.steps > 0 ? ` (shrunk in ${reduced.steps} step(s))` : ''
      throw new Error(
        `Property failed at ${label} (seed=${seed})${shrinkInfo}\n` +
          `Counterexample: ${formatCounterexample(reduced.value)}\n` +
          `Reason: ${detail}`,
        { cause: reduced.error }
      )
    }
  }

  for (let i = 0; i < examples.length; i += 1) {
    checkCase(examples[i] as T, `example[${i}]`)
  }

  const rng = createRng(seed)
  for (let run = 0; run < runs; run += 1) {
    const sample = generator(rng)
    checkCase(sample, `run[${run}]`)
  }
}

/** Shrink a finite number monotonically toward zero. */
export function* shrinkNumber(n: number): Generator<number> {
  if (!Number.isFinite(n) || n === 0) return
  yield 0
  if (n < 0) yield -n
  let half = n / 2
  while (Math.abs(half) >= 1e-9 && half !== n) {
    yield Math.trunc(half)
    yield half
    if (Math.abs(half) < 1e-6) break
    half /= 2
  }
}

/** Shrink an array by dropping halves / individual elements while preserving order. */
export function* shrinkArray<T>(items: readonly T[]): Generator<T[]> {
  if (items.length === 0) return
  yield []
  if (items.length > 2) {
    const mid = Math.floor(items.length / 2)
    yield items.slice(0, mid)
    yield items.slice(mid)
  }
  for (let i = 0; i < items.length; i += 1) {
    yield [...items.slice(0, i), ...items.slice(i + 1)]
  }
}
