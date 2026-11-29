package admin

import (
	"math"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

type ttlSnapshotCache[V any] struct {
	ttl        time.Duration
	maxEntries int          // Zero leaves the key space unbounded.
	clone      func(V) V    // Optional copy on write. Readers treat snapshots as immutable.
	valid      func(V) bool // Optional payload check for a cache hit.

	mu      sync.RWMutex
	entries map[string]snapshotEntry[V]
	seq     uint64
	flight  *singleflight.Group
}

type snapshotEntry[V any] struct {
	value     V
	expiresAt time.Time
	seq       uint64
}

func nonNilSnapshot(data []byte) bool { return data != nil }

func (c *ttlSnapshotCache[V]) get(key string) (V, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	e, ok := c.entries[key]
	if ok && time.Now().Before(e.expiresAt) && (c.valid == nil || c.valid(e.value)) {
		return e.value, true
	}
	var zero V
	return zero, false
}

func (c *ttlSnapshotCache[V]) set(key string, value V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.setLocked(key, value)
}

func (c *ttlSnapshotCache[V]) setLocked(key string, value V) {
	if c.entries == nil {
		c.entries = make(map[string]snapshotEntry[V])
	}
	if _, exists := c.entries[key]; !exists && c.maxEntries > 0 && len(c.entries) >= c.maxEntries {
		var oldest string
		seq := uint64(math.MaxUint64)
		for k, e := range c.entries {
			if e.seq <= seq {
				oldest, seq = k, e.seq
			}
		}
		delete(c.entries, oldest)
	}
	if c.clone != nil {
		value = c.clone(value)
	}
	c.seq++ // Overwriting a key makes it the newest entry. Reads preserve order.
	c.entries[key] = snapshotEntry[V]{value: value, expiresAt: time.Now().Add(c.ttl), seq: c.seq}
}

func (c *ttlSnapshotCache[V]) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
	c.flight = nil
}

// Only a fast-path read is a hit for the response header. Callers that enter
// singleflight report a miss even when another caller supplies the value.
func (c *ttlSnapshotCache[V]) getOrCompute(key string, compute func() (V, error)) (V, bool, error) {
	if value, hit := c.get(key); hit {
		return value, true, nil
	}
	// A refresh starts a new group. A load that began before clear must
	// neither satisfy a post-clear miss nor overwrite its result.
	c.mu.Lock()
	if c.flight == nil {
		c.flight = new(singleflight.Group)
	}
	group := c.flight
	c.mu.Unlock()
	result, err, _ := group.Do(key, func() (any, error) {
		value, hit := c.get(key)
		if !hit {
			var err error
			value, err = compute()
			if err != nil {
				return nil, err
			}
			c.mu.Lock()
			if c.flight == group {
				c.setLocked(key, value)
			}
			c.mu.Unlock()
		}
		return &value, nil // Preserve the type even when V is an interface holding nil.
	})
	if err != nil {
		var zero V
		return zero, false, err
	}
	return *result.(*V), false, nil
}
