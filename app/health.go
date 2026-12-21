package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/deliciousbuding/metapi-go/store"
)

var readinessDraining atomic.Bool

// readinessPingTTL bounds how often the unauthenticated /ready endpoint may
// reach the database. SQLite runs with MaxOpenConns=1, so an uncached ping can
// be used to contend for the only connection; PostgreSQL can be drained the
// same way (audit L15). Failure results are cached too: readiness stays 503
// until the TTL expires and a fresh probe succeeds.
const readinessPingTTL = time.Second

// readinessPingTimeout bounds one database ping. A full pool or an
// unreachable database must fail readiness within this budget instead of
// holding the handler, and everyone queued behind it, until the client gives
// up (issue #1701).
const readinessPingTimeout = 2 * time.Second

// readinessProbeCache memoises a dependency probe and merges concurrent
// callers behind one execution. The database pointer is part of the key so a
// database switch (tests, runtime reload) never reuses another handle's result.
type readinessProbeCache struct {
	mu     sync.Mutex
	key    any
	at     time.Time
	err    error
	valid  bool
	flight singleflight.Group
}

var readinessDatabaseProbe readinessProbeCache

// probe returns the cached result when it is younger than the TTL. Otherwise
// it joins the probe already running for the same key or starts one. The
// probe itself runs without the cache lock held: callers that a cached
// result can answer must never queue behind a database round trip.
func (c *readinessProbeCache) probe(key any, ttl time.Duration, fn func() error) error {
	c.mu.Lock()
	if c.valid && c.key == key && time.Since(c.at) < ttl {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.mu.Unlock()

	// singleflight keys are strings; the cache key is a database pointer
	// (or nil in tests), whose address identifies the handle.
	_, err, _ := c.flight.Do(fmt.Sprintf("%p", key), func() (any, error) {
		err := fn()
		c.mu.Lock()
		c.err, c.key, c.at, c.valid = err, key, time.Now(), true
		c.mu.Unlock()
		return nil, err
	})
	return err
}

type HealthStatus struct {
	Status   string `json:"status"`
	Database string `json:"database,omitempty"`
}

// Health handles GET /health as a liveness endpoint.
// It intentionally returns 200 without touching dependencies: orchestrators
// should use /ready when they need dependency-aware routing decisions.
func Health(w http.ResponseWriter, r *http.Request) {
	writeHealthJSON(w, http.StatusOK, HealthStatus{Status: "ok"})
}

// Ready handles GET /ready as a readiness endpoint. It returns 503 when the
// database is not initialized or cannot be pinged.
func Ready(db *store.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")

		if db == nil {
			slog.Warn("readiness: database not initialized")
			writeHealthJSON(w, http.StatusServiceUnavailable, HealthStatus{Status: "degraded", Database: "error"})
			return
		}

		if err := readinessDatabaseProbe.probe(db, readinessPingTTL, func() error {
			// The probe does not inherit the request context: it has its own
			// timeout, and its result is shared by every caller that joined.
			pingCtx, cancel := context.WithTimeout(context.Background(), readinessPingTimeout)
			defer cancel()
			return db.PingContext(pingCtx)
		}); err != nil {
			slog.Warn("readiness: database ping failed", "error", err)
			writeHealthJSON(w, http.StatusServiceUnavailable, HealthStatus{Status: "degraded", Database: "error"})
			return
		}

		if readinessDraining.Load() {
			writeHealthJSON(w, http.StatusServiceUnavailable, HealthStatus{Status: "draining", Database: "ok"})
			return
		}

		writeHealthJSON(w, http.StatusOK, HealthStatus{Status: "ok", Database: "ok"})
	}
}

func markReadinessDraining(draining bool) {
	readinessDraining.Store(draining)
}

func writeHealthJSON(w http.ResponseWriter, statusCode int, status HealthStatus) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	if err := json.NewEncoder(w).Encode(status); err != nil {
		slog.Warn("health: failed to write response", "error", err)
	}
}
