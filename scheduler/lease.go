package scheduler

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deliciousbuding/metapi-go/app/observability"
	"github.com/deliciousbuding/metapi-go/store"
)

// heldSchedulerLease is one lease this process holds. db is nil for a
// process-local lease (SQLite, tiny PostgreSQL pools); otherwise it is the
// database whose dedicated lease connection carries the advisory lock.
type heldSchedulerLease struct {
	key int64
	db  *store.DB
}

// schedulerLeases is the process-wide lease ledger. A name is held at most
// once per process whichever path took it. The ledger is also what keeps the
// PostgreSQL path from re-entering its own lock: every advisory lock of this
// process lives on one shared connection (the database's lease connection),
// and PostgreSQL grants the same key again within one session.
var schedulerLeases = struct {
	sync.Mutex
	held map[string]heldSchedulerLease
}{held: make(map[string]heldSchedulerLease)}

// leasePressure tracks connection-budget pressure so scheduler ticks do not
// spam Error logs every 30s under SQLSTATE 53300 / pool exhaustion.
var leasePressure = struct {
	mu         sync.Mutex
	until      time.Time
	failures   int
	lastLog    time.Time
	suppressed int
	forceLocal atomic.Bool
}{}

const (
	leaseBackoffBase     = 5 * time.Second
	leaseBackoffMax      = 5 * time.Minute
	leaseLogMinInterval  = 60 * time.Second
	leaseTinyPoolMaxOpen = 2
	// leaseConnOpTimeout bounds every statement on the shared lease
	// connection. One is a single short round trip, so a slower one means the
	// connection is stuck; without a bound a black-holed connection would pin
	// the ledger mutex, and with it every scheduler pass, indefinitely.
	leaseConnOpTimeout = 10 * time.Second
)

type schedulerLease struct {
	name   string
	key    int64
	db     *store.DB
	local  bool
	closed bool
}

func schedulerLeaseKey(name string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("metapi-go:scheduler:"))
	_, _ = h.Write([]byte(name))
	return int64(h.Sum64())
}

func tryAcquireSchedulerLease(ctx context.Context, db *store.DB, name string) (*schedulerLease, bool, error) {
	if db == nil {
		return nil, false, fmt.Errorf("database not available")
	}
	if db.Dialect != store.DialectPostgres {
		return tryAcquireLocalSchedulerLease(name)
	}

	// Tiny pools (MaxOpen ≤ 2) cannot spare a dedicated advisory-lock connection
	// without starving request handlers. Degrade to process-local exclusion:
	// multi-instance safety is lost for this process, but single-node shared-tiny
	// deployments stay quiet and healthy.
	if shouldUseLocalLease(db) {
		return tryAcquireLocalSchedulerLease(name)
	}

	if blocked, remaining := leasePressureActive(); blocked {
		return nil, false, fmt.Errorf("scheduler lease under connection pressure (retry in %s)", remaining.Round(time.Second))
	}

	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	if _, exists := schedulerLeases.held[name]; exists {
		return nil, false, nil
	}

	// The advisory lock is taken on the database's dedicated lease connection,
	// never on an application connection: a pass holds its lease for minutes,
	// and the application pool must stay free for requests and readiness
	// probes however many passes are in flight (issue #1701).
	key := schedulerLeaseKey(name)
	opCtx, cancel := context.WithTimeout(ctx, leaseConnOpTimeout)
	defer cancel()
	acquired, err := db.TryAdvisoryLock(opCtx, key)
	if err != nil {
		noteLeaseAcquireFailure(err)
		reacquireHeldLeases()
		return nil, false, fmt.Errorf("acquire postgres advisory lock: %w", err)
	}
	if !acquired {
		return nil, false, nil
	}
	schedulerLeases.held[name] = heldSchedulerLease{key: key, db: db}
	noteLeaseAcquireSuccess()
	return &schedulerLease{name: name, key: key, db: db}, true, nil
}

func shouldUseLocalLease(db *store.DB) bool {
	if leasePressure.forceLocal.Load() {
		return true
	}
	stats, ok := db.PoolStats()
	return ok && stats.MaxOpenConnections > 0 && stats.MaxOpenConnections <= leaseTinyPoolMaxOpen
}

func tryAcquireLocalSchedulerLease(name string) (*schedulerLease, bool, error) {
	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	if _, exists := schedulerLeases.held[name]; exists {
		return nil, false, nil
	}
	schedulerLeases.held[name] = heldSchedulerLease{}
	return &schedulerLease{name: name, local: true}, true, nil
}

// reacquireHeldLeases re-takes the advisory locks of every PostgreSQL lease
// this process still holds. The store ends the lease connection whenever a
// statement on it fails, and ending the session releases every lock it
// carried; a pass that keeps running without its lock has lost cross-instance
// exclusion. Each lock is re-taken on the replacement connection, and a lock
// another instance won in the meantime is reported. The ledger mutex is held.
func reacquireHeldLeases() {
	for name, lease := range schedulerLeases.held {
		if lease.db == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), leaseConnOpTimeout)
		acquired, err := lease.db.TryAdvisoryLock(ctx, lease.key)
		cancel()
		if err != nil {
			// The replacement connection is unusable too; the locks still
			// listed in the ledger are lost with it.
			slog.Error("scheduler: lease connection is unavailable; held leases keep only process-local exclusion",
				"name", name, "error", err)
			return
		}
		if !acquired {
			slog.Error("scheduler: advisory lock was taken by another instance after a lease connection failure; pass continues without cross-instance exclusion",
				"name", name)
		}
	}
}

func (l *schedulerLease) Release(ctx context.Context) {
	if l == nil || l.closed {
		return
	}
	l.closed = true

	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	delete(schedulerLeases.held, l.name)
	if l.local {
		return
	}
	// Release must never depend on the job's deadline. When the caller's
	// context is already done (e.g. per-job WithTimeout fired), unlock with a
	// fresh bounded context so a deadline-exceeded job never leaks a
	// cross-instance lock and a stuck connection cannot hang the release.
	if ctx == nil {
		ctx = context.Background()
	}
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leaseConnOpTimeout)
	defer cancel()
	released, err := l.db.AdvisoryUnlock(releaseCtx, l.key)
	if err != nil {
		slog.Warn("scheduler: failed to release postgres advisory lock", "name", l.name, "error", err)
		reacquireHeldLeases()
		return
	}
	if !released {
		slog.Warn("scheduler: postgres advisory lock was not held at release", "name", l.name)
	}
}

func runWithSchedulerLease(ctx context.Context, db *store.DB, name string, fn func()) {
	lease, acquired, err := tryAcquireSchedulerLease(ctx, db, name)
	if err != nil {
		logLeaseAcquireError(name, err)
		return
	}
	if !acquired {
		slog.Info("scheduler: lease held by another instance, skipping run", "name", name)
		return
	}
	defer lease.Release(ctx)
	fn()
	// Surface jobs that ran past their per-job deadline so operators can see
	// which pass over N accounts exceeded its budget. The lease is still
	// released above (Release unlocks with a fresh bounded context when ctx is done).
	if err := ctx.Err(); err == context.DeadlineExceeded {
		slog.Warn("scheduler: job cancelled by lease deadline", "name", name, "error", err)
	}
}

func leasePressureActive() (bool, time.Duration) {
	leasePressure.mu.Lock()
	defer leasePressure.mu.Unlock()
	if leasePressure.until.IsZero() {
		return false, 0
	}
	remaining := time.Until(leasePressure.until)
	if remaining <= 0 {
		leasePressure.until = time.Time{}
		return false, 0
	}
	return true, remaining
}

func noteLeaseAcquireSuccess() {
	leasePressure.mu.Lock()
	leasePressure.failures = 0
	leasePressure.until = time.Time{}
	leasePressure.mu.Unlock()
}

func noteLeaseAcquireFailure(err error) {
	if !isConnectionBudgetError(err) {
		return
	}
	observability.RecordDBConnError()
	leasePressure.mu.Lock()
	defer leasePressure.mu.Unlock()
	leasePressure.failures++
	// Exponential backoff with jitter: 5s * 2^(n-1), capped.
	exp := float64(leasePressure.failures - 1)
	if exp > 6 {
		exp = 6
	}
	base := float64(leaseBackoffBase) * math.Pow(2, exp)
	if base > float64(leaseBackoffMax) {
		base = float64(leaseBackoffMax)
	}
	// ±20% jitter
	jitter := 0.8 + rand.Float64()*0.4
	delay := time.Duration(base * jitter)
	if delay < leaseBackoffBase {
		delay = leaseBackoffBase
	}
	if delay > leaseBackoffMax {
		delay = leaseBackoffMax
	}
	leasePressure.until = time.Now().Add(delay)
	// After repeated budget failures, force local leases for the rest of the
	// process lifetime so we stop opening extra advisory-lock connections.
	if leasePressure.failures >= 3 {
		leasePressure.forceLocal.Store(true)
	}
}

func logLeaseAcquireError(name string, err error) {
	if err == nil {
		return
	}
	budget := isConnectionBudgetError(err)
	leasePressure.mu.Lock()
	defer leasePressure.mu.Unlock()
	now := time.Now()
	if !leasePressure.lastLog.IsZero() && now.Sub(leasePressure.lastLog) < leaseLogMinInterval {
		leasePressure.suppressed++
		return
	}
	attrs := []any{"name", name, "error", err}
	if leasePressure.suppressed > 0 {
		attrs = append(attrs, "suppressed_since_last_log", leasePressure.suppressed)
		leasePressure.suppressed = 0
	}
	if !leasePressure.until.IsZero() {
		attrs = append(attrs, "backoff_until", leasePressure.until.UTC().Format(time.RFC3339))
	}
	if leasePressure.forceLocal.Load() {
		attrs = append(attrs, "force_local_lease", true)
	}
	if budget {
		slog.Warn("scheduler: lease acquire deferred under connection budget pressure", attrs...)
	} else {
		slog.Error("scheduler: failed to acquire lease", attrs...)
	}
	leasePressure.lastLog = now
}

func isConnectionBudgetError(err error) bool {
	if err == nil {
		return false
	}
	// Walk wrapped errors for text / SQLSTATE fragments from pgx and our own
	// pressure marker.
	var msgs []string
	for e := err; e != nil; e = errors.Unwrap(e) {
		msgs = append(msgs, e.Error())
	}
	text := strings.ToLower(strings.Join(msgs, " | "))
	if strings.Contains(text, "53300") {
		return true
	}
	if strings.Contains(text, "too many connections") {
		return true
	}
	if strings.Contains(text, "connection pressure") {
		return true
	}
	if strings.Contains(text, "remaining connection slots are reserved") {
		return true
	}
	if strings.Contains(text, "sorry, too many clients already") {
		return true
	}
	return false
}

// ResetLeasePressureForTest clears backoff state (tests only).
func ResetLeasePressureForTest() {
	leasePressure.mu.Lock()
	leasePressure.until = time.Time{}
	leasePressure.failures = 0
	leasePressure.lastLog = time.Time{}
	leasePressure.suppressed = 0
	leasePressure.mu.Unlock()
	leasePressure.forceLocal.Store(false)
}
