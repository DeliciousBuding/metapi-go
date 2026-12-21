package scheduler

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"log/slog"
	"math"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deliciousbuding/metapi-go/app/observability"
	"github.com/deliciousbuding/metapi-go/store"
)

// advisoryLocker is the store side of a PostgreSQL lease: the dedicated
// connection's advisory-lock operations. *store.DB is the production
// implementation.
type advisoryLocker interface {
	TryAdvisoryLock(ctx context.Context, key int64) (bool, error)
	AdvisoryUnlock(ctx context.Context, key int64) (bool, error)
	HoldsAdvisoryLock(ctx context.Context, key int64) (bool, error)
	CheckLeaseConn(ctx context.Context) error
}

// schedulerLease is one lease this process holds. locker is nil for a
// process-local lease (SQLite, tiny PostgreSQL pools); otherwise it is the
// database whose dedicated lease connection carries the advisory lock.
type schedulerLease struct {
	name   string
	key    int64
	locker advisoryLocker
	local  bool
	// done is closed by Release and stops the ownership monitor.
	done chan struct{}

	// Guarded by the schedulerLeases mutex.
	closed     bool
	lost       bool
	lostReason string
	onLost     context.CancelFunc
}

// schedulerLeases is the process-wide lease ledger. A name is held at most
// once per process whichever path took it. The ledger is also what keeps the
// PostgreSQL path from re-entering its own lock: every advisory lock of this
// process lives on one shared connection (the database's lease connection),
// and PostgreSQL grants the same key again within one session.
var schedulerLeases = struct {
	sync.Mutex
	held map[string]*schedulerLease
}{held: make(map[string]*schedulerLease)}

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
	// leaseReacquireBudget bounds one whole re-acquire round (connection
	// check plus every lock). The ledger mutex is held throughout, so this is
	// the longest any lease operation can delay another.
	leaseReacquireBudget = 20 * time.Second
)

// defaultLeaseOwnershipCheckInterval is how often a running pass verifies on
// the lease connection that its session still holds the lock.
const defaultLeaseOwnershipCheckInterval = 60 * time.Second

// leaseOwnershipCheckInterval overrides that interval, in nanoseconds; zero
// means the default. It is atomic because tests shorten it while ownership
// monitors are starting.
var leaseOwnershipCheckInterval atomic.Int64

func ownershipCheckInterval() time.Duration {
	if ns := leaseOwnershipCheckInterval.Load(); ns > 0 {
		return time.Duration(ns)
	}
	return defaultLeaseOwnershipCheckInterval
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
	return tryAcquireAdvisoryLease(ctx, db, name)
}

// tryAcquireAdvisoryLease takes the advisory lock on the database's dedicated
// lease connection, never on an application connection: a pass holds its
// lease for minutes, and the application pool must stay free for requests and
// readiness probes however many passes are in flight (issue #1701).
func tryAcquireAdvisoryLease(ctx context.Context, locker advisoryLocker, name string) (*schedulerLease, bool, error) {
	// A job context that is already done must not reach the shared lease
	// connection: pgx reports the cancelled statement as a failure, and the
	// store would end the session every other pass holds its lock on.
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}

	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	if _, exists := schedulerLeases.held[name]; exists {
		return nil, false, nil
	}

	key := schedulerLeaseKey(name)
	// The statement gets its own budget and is not cancelled with the job:
	// failing it would end the shared session.
	opCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), leaseConnOpTimeout)
	defer cancel()
	acquired, err := locker.TryAdvisoryLock(opCtx, key)
	if err != nil {
		noteLeaseAcquireFailure(err)
		if errors.Is(err, store.ErrLeaseConnLost) {
			reacquireHeldLeases()
		}
		return nil, false, fmt.Errorf("acquire postgres advisory lock: %w", err)
	}
	if !acquired {
		return nil, false, nil
	}
	lease := &schedulerLease{name: name, key: key, locker: locker, done: make(chan struct{})}
	schedulerLeases.held[name] = lease
	noteLeaseAcquireSuccess()
	return lease, true, nil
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
	lease := &schedulerLease{name: name, local: true}
	schedulerLeases.held[name] = lease
	return lease, true, nil
}

func schedulerLeaseHeldInProcess(name string) bool {
	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	_, ok := schedulerLeases.held[name]
	return ok
}

// reacquireHeldLeases re-takes the advisory locks of every PostgreSQL lease
// this process still holds, after the store ended a lease session and
// releasing it dropped every lock it carried. Every lease is judged: it is
// re-taken on the replacement connection, or it is marked lost and its pass
// is cancelled, because a pass that keeps running without its lock has lost
// cross-instance exclusion. The ledger mutex is held, so the round is bounded
// by leaseReacquireBudget.
func reacquireHeldLeases() {
	reacquireHeldLeasesWithin(leaseReacquireBudget, leaseConnOpTimeout)
}

// reacquireHeldLeasesWithin is reacquireHeldLeases with an explicit budget.
// The ledger mutex must be held.
func reacquireHeldLeasesWithin(budget, opTimeout time.Duration) {
	budgetCtx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	deadline, _ := budgetCtx.Deadline()

	// Group by lease connection: every database handle has its own session.
	type group struct {
		locker advisoryLocker
		leases []*schedulerLease
	}
	var groups []group
	for _, lease := range schedulerLeases.held {
		if lease.locker == nil || lease.lost {
			continue
		}
		placed := false
		for i := range groups {
			if groups[i].locker == lease.locker {
				groups[i].leases = append(groups[i].leases, lease)
				placed = true
				break
			}
		}
		if !placed {
			groups = append(groups, group{locker: lease.locker, leases: []*schedulerLease{lease}})
		}
	}
	for i := range groups {
		// A fixed order keeps the outcome of a short budget reproducible.
		leases := groups[i].leases
		slices.SortFunc(leases, func(a, b *schedulerLease) int { return strings.Compare(a.name, b.name) })
		reacquireOnLocked(groups[i].locker, leases, budgetCtx, deadline, opTimeout)
	}
}

// reacquireOnLocked re-takes the locks of one lease connection, one round per
// replacement session. If the session ends again mid-round, the locks
// re-taken in that round went with it and the next round takes them again,
// until the budget is spent. The ledger mutex is held.
func reacquireOnLocked(locker advisoryLocker, leases []*schedulerLease, budgetCtx context.Context, deadline time.Time, opTimeout time.Duration) {
	for {
		// Confirm the replacement connection before re-locking anything: on a
		// dead replacement the first lock would fail and take every lock
		// re-taken in this round with it.
		checkCtx, cancel := context.WithTimeout(budgetCtx, opTimeout)
		err := locker.CheckLeaseConn(checkCtx)
		cancel()
		if err != nil {
			for _, lease := range leases {
				markLeaseLostLocked(lease, "lease connection is unavailable", err)
			}
			return
		}

		dropped := false
		for _, lease := range leases {
			if lease.lost {
				continue
			}
			if time.Until(deadline) < opTimeout {
				// An operation started now could not finish inside the
				// budget, and failing it would end a session that already
				// holds re-taken locks.
				markLeaseLostLocked(lease, "re-acquiring leases ran out of its time budget", nil)
				continue
			}
			opCtx, cancel := context.WithTimeout(budgetCtx, opTimeout)
			acquired, err := locker.TryAdvisoryLock(opCtx, lease.key)
			cancel()
			switch {
			case errors.Is(err, store.ErrLeaseConnLost):
				dropped = true
			case err != nil:
				markLeaseLostLocked(lease, "advisory lock could not be re-taken", err)
			case !acquired:
				markLeaseLostLocked(lease, "advisory lock was taken by another instance", nil)
			}
			if dropped {
				break
			}
		}
		if !dropped {
			return
		}
		if time.Until(deadline) < opTimeout {
			for _, lease := range leases {
				markLeaseLostLocked(lease, "lease connection was lost again and the re-acquire budget is spent", store.ErrLeaseConnLost)
			}
			return
		}
	}
}

// markLeaseLostLocked records a confirmed loss in the ledger and cancels the
// pass that held the lease. The ledger mutex is held.
func markLeaseLostLocked(lease *schedulerLease, reason string, err error) {
	if lease.lost {
		return
	}
	lease.lost = true
	lease.lostReason = reason
	slog.Error("scheduler: lease lost; cancelling the pass", "name", lease.name, "reason", reason, "error", err)
	if lease.onLost != nil {
		lease.onLost()
	}
}

// watch ties a pass to its lock: the pass context is cancelled as soon as
// the lock is confirmed lost, and a monitor re-checks ownership on the lease
// connection every ownershipCheckInterval. A lease that was already
// marked lost (the session ended between taking it and starting the pass)
// cancels the pass right away and has nothing left to watch.
func (l *schedulerLease) watch(passCtx context.Context, cancelPass context.CancelFunc) {
	if l.local {
		return
	}
	schedulerLeases.Lock()
	if l.closed || l.lost {
		schedulerLeases.Unlock()
		cancelPass()
		return
	}
	l.onLost = cancelPass
	schedulerLeases.Unlock()
	go l.monitor(passCtx)
}

func (l *schedulerLease) monitor(passCtx context.Context) {
	ticker := time.NewTicker(ownershipCheckInterval())
	defer ticker.Stop()
	for {
		select {
		case <-l.done:
			return
		case <-passCtx.Done():
			return
		case <-ticker.C:
		}

		// The check runs outside the ledger mutex; only its verdict is
		// recorded under it.
		opCtx, cancel := context.WithTimeout(context.WithoutCancel(passCtx), leaseConnOpTimeout)
		held, err := l.locker.HoldsAdvisoryLock(opCtx, l.key)
		cancel()
		if err == nil && held {
			continue
		}

		schedulerLeases.Lock()
		if l.closed {
			schedulerLeases.Unlock()
			return
		}
		if errors.Is(err, store.ErrLeaseConnLost) {
			// The session ended, so every pass holding a lock on it lost
			// it. This lease is judged together with the others.
			reacquireHeldLeases()
			lost := l.lost
			schedulerLeases.Unlock()
			if lost {
				return
			}
			continue
		}
		reason := "advisory lock is no longer held"
		if err != nil {
			reason = "advisory lock ownership could not be verified"
		}
		markLeaseLostLocked(l, reason, err)
		schedulerLeases.Unlock()
		return
	}
}

func (l *schedulerLease) Release(ctx context.Context) {
	if l == nil {
		return
	}
	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	if l.closed {
		return
	}
	l.closed = true
	delete(schedulerLeases.held, l.name)
	if l.done != nil {
		close(l.done)
	}
	if l.local {
		return
	}
	if l.lost {
		slog.Error("scheduler: releasing a lease whose advisory lock was lost", "name", l.name, "reason", l.lostReason)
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
	released, err := l.locker.AdvisoryUnlock(releaseCtx, l.key)
	if err != nil {
		slog.Error("scheduler: failed to release postgres advisory lock", "name", l.name, "error", err)
		if errors.Is(err, store.ErrLeaseConnLost) {
			reacquireHeldLeases()
		}
		return
	}
	if !released {
		slog.Error("scheduler: postgres advisory lock was not held at release", "name", l.name)
	}
}

// runWithSchedulerLease runs fn under the cluster-wide lease name. fn
// receives a context that is cancelled when the lease is confirmed lost, so
// a pass that no longer excludes other instances stops instead of writing
// on.
func runWithSchedulerLease(ctx context.Context, db *store.DB, name string, fn func(ctx context.Context)) {
	lease, acquired, err := tryAcquireSchedulerLease(ctx, db, name)
	runUnderLease(ctx, lease, acquired, err, name, fn)
}

// runUnderLease runs fn under the outcome of a lease acquisition.
func runUnderLease(ctx context.Context, lease *schedulerLease, acquired bool, err error, name string, fn func(ctx context.Context)) {
	if err != nil {
		logLeaseAcquireError(name, err)
		return
	}
	if !acquired {
		if schedulerLeaseHeldInProcess(name) {
			slog.Info("scheduler: lease is already held in this process, skipping run", "name", name)
		} else {
			slog.Info("scheduler: lease held by another instance, skipping run", "name", name)
		}
		return
	}
	passCtx, cancelPass := context.WithCancel(ctx)
	defer cancelPass()
	lease.watch(passCtx, cancelPass)
	defer lease.Release(ctx)
	fn(passCtx)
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
	// pressure marker, including errors that wrap more than one cause.
	var msgs []string
	var walk func(error)
	walk = func(e error) {
		if e == nil {
			return
		}
		msgs = append(msgs, e.Error())
		switch wrapped := e.(type) {
		case interface{ Unwrap() error }:
			walk(wrapped.Unwrap())
		case interface{ Unwrap() []error }:
			for _, cause := range wrapped.Unwrap() {
				walk(cause)
			}
		}
	}
	walk(err)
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
