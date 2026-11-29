package auth

import (
	"bytes"
	"context"
	"math/rand"
	"runtime/pprof"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestRateLimiterConstructionLeavesNoWorkers(t *testing.T) {
	// Goroutines inherit the creating goroutine's profile labels. Inspect only
	// those created here, independent of other tests and runtime workers.
	pprof.Do(context.Background(), pprof.Labels("limiter-construction", t.Name()), func(context.Context) {
		for range 64 {
			newIPRateLimiter(1, 1).allow("ip")
			newFixedWindowIPRateLimiter(1).allow("ip")
		}
	})
	var profile bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&profile, 1); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(profile.Bytes(), []byte(`"limiter-construction":`)) {
		t.Fatal("limiter construction left a background worker")
	}
}

func TestRateLimiterWindowAndLazyEviction(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bucket := newIPRateLimiter(1, 1)
		window := newFixedWindowIPRateLimiter(1)
		issued := window.allow("active")
		if !issued.Allowed || window.allow("active").Allowed || !bucket.allow("idle") || bucket.allow("idle") {
			t.Fatal("initial quotas incorrect")
		}
		time.Sleep(time.Minute)
		if got := window.allow("active"); got.Allowed || got.ResetAt != issued.ResetAt {
			t.Fatalf("reset at exact boundary: %+v", got)
		}
		time.Sleep(time.Nanosecond)
		if !window.allow("active").Allowed {
			t.Fatal("expired window still blocked")
		}
		window.allow("idle")
		time.Sleep(4*time.Minute - time.Nanosecond)
		bucket.allow("sweep")
		if bucket.limiters["idle"] == nil {
			t.Fatal("bucket evicted at exact idle TTL")
		}
		time.Sleep(time.Minute)
		bucket.allow("sweep")
		window.allow("sweep")
		if bucket.limiters["idle"] != nil || window.windows["idle"] == nil {
			t.Fatal("idle entries did not respect their different expiry times")
		}
		time.Sleep(2 * time.Minute)
		window.allow("sweep")
		if window.windows["idle"] != nil {
			t.Fatal("expired fixed window survived sweep")
		}
	})
}

func TestPropertyRateLimiterCapacityPreservesLiveBudgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bucket := newIPRateLimiter(1, 1)
		window := newFixedWindowIPRateLimiter(1)
		for i := range maxRateLimitEntries {
			key := strconv.Itoa(i)
			if !bucket.allow(key) || !window.allow(key).Allowed {
				t.Fatal("refused key below capacity")
			}
		}
		rng := rand.New(rand.NewSource(6))
		for range *propertySteps {
			for _, id := range []int{rng.Intn(maxRateLimitEntries), maxRateLimitEntries + rng.Intn(maxRateLimitEntries)} {
				key := strconv.Itoa(id)
				got := window.allow(key)
				if bucket.allow(key) || got.Allowed || got.Remaining != 0 || len(bucket.limiters) != maxRateLimitEntries || len(window.windows) != maxRateLimitEntries {
					t.Fatalf("capacity pressure changed size or budget for %d", id)
				}
			}
		}
		time.Sleep(rateLimitIdleTTL + 2*time.Minute)
		if !bucket.allow("overflow") || !window.allow("overflow").Allowed || len(bucket.limiters) != 1 || len(window.windows) != 1 {
			t.Fatal("expired capacity not reclaimed")
		}
	})
}
