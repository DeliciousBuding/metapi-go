package auth

import (
	"flag"
	"math"
	"math/rand"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

var propertySteps = flag.Int("property.steps", 160, "number of seeded transitions in each auth state machine")

func TestPropertyRateLimit(t *testing.T) {
	if *propertySteps < 1 {
		t.Fatal("property.steps must be positive")
	}
	rng := rand.New(rand.NewSource(5))
	ops := make([]byte, *propertySteps)
	for i := range ops {
		ops[i] = byte(rng.Intn(256))
	}
	checkRateSequence(t, ops)
	synctest.Test(t, func(t *testing.T) {
		for _, n := range []int{-1, 0} {
			if !newFixedWindowIPRateLimiter(n).allow("x").Allowed || newIPRateLimiter(1, n).allow("x") {
				t.Fatal("disabled window / zero-capacity bucket mismatch")
			}
		}
		// The saturated state can be reached on either int width without wrapping
		// the counter. Initializing it directly avoids MaxInt requests in CI.
		maxWindow := newFixedWindowIPRateLimiter(math.MaxInt)
		maxWindow.windows["x"] = &fixedWindowEntry{count: math.MaxInt - 1, resetAt: time.Now().Add(time.Minute)}
		if last := maxWindow.allow("x"); !last.Allowed || last.Remaining != 0 || maxWindow.allow("x").Allowed {
			t.Fatal("saturated counter did not stay exhausted")
		}
	})
}

func FuzzRateLimit(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 96, 96, 96, 96, 160, 224})
	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 1024 {
			t.Skip()
		}
		checkRateSequence(t, ops)
	})
}

func checkRateSequence(t *testing.T, ops []byte) {
	synctest.Test(t, func(t *testing.T) {
		const limit = 3
		window := newFixedWindowIPRateLimiter(limit)
		bucket := newIPRateLimiter(1, limit)
		type budget struct {
			reset, last         time.Time
			remaining, quarters int
		}
		var clients [8]budget
		delays := []time.Duration{0, 0, 0, time.Second / 4, time.Second, time.Minute, time.Minute + time.Second/4, rateLimitIdleTTL + time.Minute}
		for step, op := range ops {
			time.Sleep(delays[op>>5])
			now := time.Now()
			i := int(op) % len(clients)
			b := &clients[i]
			key := strconv.Itoa(i)
			if now.After(b.reset) {
				b.reset = now.Add(time.Minute)
				b.remaining = limit
			}
			allowed := b.remaining > 0
			if allowed {
				b.remaining--
			}
			got := window.allow(key)
			if got.Allowed != allowed || got.Remaining != b.remaining || got.Limit != limit || !got.ResetAt.Equal(b.reset) {
				t.Fatalf("step %d: window=%+v want allowed=%t remaining=%d reset=%v", step, got, allowed, b.remaining, b.reset)
			}
			elapsed := min(now.Sub(b.last)/(time.Second/4), 4*limit)
			b.quarters = min(4*limit, b.quarters+int(elapsed))
			b.last = now
			available := b.quarters >= 4
			if available {
				b.quarters -= 4
			}
			if bucket.allow(key) != available {
				t.Fatalf("step %d: token bucket differs", step)
			}
		}

	})
}
