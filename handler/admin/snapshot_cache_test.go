package admin

import (
	"bytes"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestSnapshotCacheExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := ttlSnapshotCache[int]{ttl: time.Minute}
		cache.set("page", 1)
		time.Sleep(time.Minute - time.Nanosecond)
		if v, hit := cache.get("page"); !hit || v != 1 {
			t.Fatalf("before expiry: got (%d, %t)", v, hit)
		}
		time.Sleep(time.Nanosecond)
		if _, hit := cache.get("page"); hit {
			t.Fatal("expired entry was served")
		}
	})
}

func TestSnapshotCacheSingleflight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cache := ttlSnapshotCache[int]{ttl: time.Minute}
		release := make(chan struct{})
		var calls atomic.Int32
		compute := func() (int, error) {
			calls.Add(1)
			<-release
			return 42, nil
		}
		for range 4 {
			go func() {
				if v, hit, err := cache.getOrCompute("page", compute); v != 42 || hit || err != nil {
					t.Errorf("shared miss: got (%d, %t, %v)", v, hit, err)
				}
			}()
		}
		synctest.Wait() // All callers are waiting for the same cold computation.
		close(release)
		synctest.Wait()
		if v, hit, err := cache.getOrCompute("page", compute); v != 42 || !hit || err != nil {
			t.Fatalf("warm read: got (%d, %t, %v)", v, hit, err)
		}
		if n := calls.Load(); n != 1 {
			t.Fatalf("compute ran %d times, want 1", n)
		}
	})
}

func TestSnapshotCacheRetriesAfterError(t *testing.T) {
	cache := ttlSnapshotCache[int]{ttl: time.Minute}
	failure := errors.New("query failed")
	if _, hit, err := cache.getOrCompute("page", func() (int, error) { return 1, failure }); hit || err != failure {
		t.Fatalf("failed compute: hit=%t err=%v", hit, err)
	}
	if v, hit, err := cache.getOrCompute("page", func() (int, error) { return 2, nil }); v != 2 || hit || err != nil {
		t.Fatalf("retry: got (%d, %t, %v)", v, hit, err)
	}
}

func TestSnapshotCacheCloneOnWrite(t *testing.T) {
	cache := ttlSnapshotCache[[]byte]{ttl: time.Minute, clone: bytes.Clone}
	payload := []byte("abc")
	cache.set("view", payload)
	payload[0] = 'x'
	if v, hit := cache.get("view"); !hit || string(v) != "abc" {
		t.Fatalf("after reusing input: got (%q, %t)", v, hit)
	}
}

func TestSnapshotCacheFIFO(t *testing.T) {
	cache := ttlSnapshotCache[int]{ttl: time.Minute, maxEntries: 2}
	cache.set("a", 1)
	cache.set("b", 2)
	cache.set("a", 3) // Overwrite moves a to the back of the queue.
	if _, hit := cache.get("b"); !hit {
		t.Fatal("overwriting a evicted b")
	}
	cache.set("c", 4) // Reading b did not move it.
	if _, hit := cache.get("b"); hit {
		t.Fatal("oldest entry b survived insertion")
	}
	for key, want := range map[string]int{"a": 3, "c": 4} {
		if v, hit := cache.get(key); !hit || v != want {
			t.Errorf("get(%q) = (%d, %t), want (%d, true)", key, v, hit, want)
		}
	}
}

func TestSnapshotClearDuringLoad(t *testing.T) {
	cache := ttlSnapshotCache[int]{ttl: time.Minute}
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _, _ = cache.getOrCompute("key", func() (int, error) { close(entered); <-release; return 1, nil })
	}()
	<-entered
	cache.clear()
	value, hit, err := cache.getOrCompute("key", func() (int, error) { return 2, nil })
	close(release)
	<-done
	if value != 2 || hit || err != nil {
		t.Fatal(value, hit, err)
	}
	if stored, ok := cache.get("key"); !ok || stored != 2 {
		t.Fatal(stored, ok)
	}
}
