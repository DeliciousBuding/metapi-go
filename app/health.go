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
	mu       sync.Mutex
	key      any
	at       time.Time
	err      error
	valid    bool
	inflight map[any]*readinessProbe
}

// readinessProbe is one probe other callers wait for instead of starting
// their own.
type readinessProbe struct {
	done chan struct{}
	err  error
}

var readinessDatabaseProbe readinessProbeCache

// probe returns the cached result when it is younger than the TTL. Otherwise
// it joins the probe already running for the same key or starts one. The
// probe itself runs without the cache lock held: callers that a cached
// result can answer must never queue behind a database round trip. Checking
// the cache and joining or registering the probe happen under one lock, so a
// caller that arrives as a probe finishes shares it instead of repeating it.
func (c *readinessProbeCache) probe(key any, ttl time.Duration, fn func() error) error {
	c.mu.Lock()
	if c.valid && c.key == key && time.Since(c.at) < ttl {
		err := c.err
		c.mu.Unlock()
		return err
	}
	if running, ok := c.inflight[key]; ok {
		c.mu.Unlock()
		<-running.done
		return running.err
	}
	running := &readinessProbe{done: make(chan struct{})}
	if c.inflight == nil {
		c.inflight = make(map[any]*readinessProbe)
	}
	c.inflight[key] = running
	c.mu.Unlock()

	defer func() {
		// A probe that panics must not leave its waiters blocked forever,
		// and must not be remembered as a healthy result.
		if r := recover(); r != nil {
			c.finish(key, running, fmt.Errorf("readiness probe panicked: %v", r))
			panic(r)
		}
	}()
	err := fn()
	c.finish(key, running, err)
	return err
}

func (c *readinessProbeCache) finish(key any, running *readinessProbe, err error) {
	running.err = err
	c.mu.Lock()
	c.err, c.key, c.at, c.valid = err, key, time.Now(), true
	// Release the waiters before the entry leaves the map, both under the
	// lock: a caller that arrives in between must still join this probe
	// instead of starting a second one for the same key.
	close(running.done)
	delete(c.inflight, key)
	c.mu.Unlock()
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
