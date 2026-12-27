package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

// fakeLocker scripts the lease connection's advisory-lock operations so the
// failure paths of the shared session can be exercised deterministically. It
// models the store's contract: a lost session releases every key it held.
type fakeLocker struct {
	mu    sync.Mutex
	held  map[int64]struct{}
	calls []string
	tries int

	check  func() error
	try    func(key int64, attempt int) (bool, error)
	holds  func(key int64) (bool, error)
	unlock func(key int64) (bool, error)
}

func newFakeLocker() *fakeLocker {
	return &fakeLocker{held: make(map[int64]struct{})}
}

func (f *fakeLocker) CheckLeaseConn(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "check")
	if f.check != nil {
		return f.check()
	}
	return nil
}

func (f *fakeLocker) TryAdvisoryLock(_ context.Context, key int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tries++
	attempt := f.tries
	f.calls = append(f.calls, fmt.Sprintf("try:%d", key))
	if _, ok := f.held[key]; ok {
		return false, nil
	}
	if f.try != nil {
		acquired, err := f.try(key, attempt)
		if errors.Is(err, store.ErrLeaseConnLost) {
			clear(f.held)
		}
		if err != nil || !acquired {
			return false, err
		}
	}
	f.held[key] = struct{}{}
	return true, nil
}

func (f *fakeLocker) HoldsAdvisoryLock(_ context.Context, key int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("holds:%d", key))
	if _, ok := f.held[key]; !ok {
		return false, nil
	}
	if f.holds != nil {
		held, err := f.holds(key)
		if errors.Is(err, store.ErrLeaseConnLost) {
			clear(f.held)
		}
		return held, err
	}
	return true, nil
}

func (f *fakeLocker) AdvisoryUnlock(_ context.Context, key int64) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, fmt.Sprintf("unlock:%d", key))
	if _, ok := f.held[key]; !ok {
		return false, nil
	}
	delete(f.held, key)
	if f.unlock != nil {
		return f.unlock(key)
	}
	return true, nil
}

// dropSession ends the session the way the store does on a failed statement:
// every key it held is released.
func (f *fakeLocker) dropSession() {
	f.mu.Lock()
	defer f.mu.Unlock()
	clear(f.held)
}

// resetCalls forgets the calls made while leases were acquired, so a test can
// assert on what the re-acquire round itself did.
func (f *fakeLocker) resetCalls() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = nil
	f.tries = 0
}

func (f *fakeLocker) callLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeLocker) tryCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tries
}

func (f *fakeLocker) holdsKey(key int64) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.held[key]
	return ok
}

func acquireFakeLeases(t *testing.T, locker advisoryLocker, names ...string) map[string]*schedulerLease {
	t.Helper()
	leases := make(map[string]*schedulerLease, len(names))
	for _, name := range names {
		lease, acquired, err := tryAcquireAdvisoryLease(context.Background(), locker, name)
		if err != nil || !acquired || lease == nil {
			t.Fatalf("acquire %s: acquired=%v err=%v", name, acquired, err)
		}
		t.Cleanup(func() { lease.Release(context.Background()) })
		leases[name] = lease
	}
	return leases
}

// watchFakeLease ties a pass context to a lease the way runUnderLease does,
// with the ownership monitor parked so only the re-acquire path acts.
func watchFakeLease(t *testing.T, lease *schedulerLease) context.Context {
	t.Helper()
	passCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lease.watch(passCtx, cancel)
	return passCtx
}

// setOwnershipCheckInterval shortens the ownership check interval for one
// test; zero restores the default.
func setOwnershipCheckInterval(t *testing.T, d time.Duration) {
	t.Helper()
	previous := leaseOwnershipCheckInterval.Swap(int64(d))
	t.Cleanup(func() { leaseOwnershipCheckInterval.Store(previous) })
}

// parkOwnershipMonitor keeps the ownership monitor out of the way so only the
// re-acquire path acts.
func parkOwnershipMonitor(t *testing.T) {
	t.Helper()
	setOwnershipCheckInterval(t, time.Hour)
}

func reacquireForTest(locker advisoryLocker, budget, opTimeout time.Duration) {
	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	reacquireHeldLeasesWithin(locker, budget, opTimeout)
}

func leaseState(lease *schedulerLease) (bool, string) {
	schedulerLeases.Lock()
	defer schedulerLeases.Unlock()
	return lease.lost, lease.lostReason
}

func requireLost(t *testing.T, lease *schedulerLease, reasonSubstring string) {
	t.Helper()
	lost, reason := leaseState(lease)
	if !lost {
		t.Fatalf("lease %s was not marked lost", lease.name)
	}
	if !strings.Contains(reason, reasonSubstring) {
		t.Fatalf("lease %s lost reason = %q, want it to mention %q", lease.name, reason, reasonSubstring)
	}
}

func requireHeld(t *testing.T, lease *schedulerLease) {
	t.Helper()
	if lost, reason := leaseState(lease); lost {
		t.Fatalf("lease %s was marked lost: %s", lease.name, reason)
	}
}

func requireCancelled(t *testing.T, passCtx context.Context, name string) {
	t.Helper()
	select {
	case <-passCtx.Done():
	case <-time.After(5 * time.Second):
		t.Fatalf("pass of lease %s was not cancelled", name)
	}
}

// TestReacquireJudgesEveryLease covers a partial re-acquire: the replacement
// connection is confirmed first, every held lease is attempted, and each
// failure is recorded and cancels its own pass.
func TestReacquireJudgesEveryLease(t *testing.T) {
	parkOwnershipMonitor(t)
	locker := newFakeLocker()
	names := []string{"judge-a", "judge-b", "judge-c", "judge-d"}
	leases := acquireFakeLeases(t, locker, names...)
	passes := make(map[string]context.Context, len(names))
	for name, lease := range leases {
		passes[name] = watchFakeLease(t, lease)
	}
	locker.dropSession()
	locker.resetCalls()
	locker.try = func(key int64, _ int) (bool, error) {
		switch key {
		case schedulerLeaseKey("judge-b"):
			return false, nil // another instance took it
		case schedulerLeaseKey("judge-c"):
			return false, errors.New("statement rejected")
		default:
			return true, nil
		}
	}

	reacquireForTest(locker, 2*time.Second, time.Second)

	calls := locker.callLog()
	if len(calls) == 0 || calls[0] != "check" {
		t.Fatalf("call log = %v, want the replacement connection checked before any lock", calls)
	}
	if got := locker.tryCalls(); got != len(names) {
		t.Fatalf("locks attempted = %d, want %d (every held lease): %v", got, len(names), calls)
	}
	requireLost(t, leases["judge-b"], "another instance")
	requireLost(t, leases["judge-c"], "could not be re-taken")
	requireHeld(t, leases["judge-a"])
	requireHeld(t, leases["judge-d"])
	requireCancelled(t, passes["judge-b"], "judge-b")
	requireCancelled(t, passes["judge-c"], "judge-c")
	for _, name := range []string{"judge-a", "judge-d"} {
		if passes[name].Err() != nil {
			t.Fatalf("pass of lease %s was cancelled: %v", name, passes[name].Err())
		}
	}
	if !locker.holdsKey(schedulerLeaseKey("judge-a")) || !locker.holdsKey(schedulerLeaseKey("judge-d")) {
		t.Fatal("re-taken locks are not held on the replacement session")
	}
}

// TestReacquireRetriesEveryLeaseAfterSessionDroppedMidRound covers a
// replacement session that ends again while locks are being re-taken: the
// locks re-taken in that round went with it, so the next round takes them
// again instead of leaving their passes running without a lock.
func TestReacquireRetriesEveryLeaseAfterSessionDroppedMidRound(t *testing.T) {
	parkOwnershipMonitor(t)
	locker := newFakeLocker()
	names := []string{"retry-a", "retry-b", "retry-c"}
	leases := acquireFakeLeases(t, locker, names...)
	passes := make(map[string]context.Context, len(names))
	for name, lease := range leases {
		passes[name] = watchFakeLease(t, lease)
	}
	locker.dropSession()
	locker.resetCalls()
	locker.try = func(_ int64, attempt int) (bool, error) {
		if attempt == 2 {
			return false, fmt.Errorf("session ended: %w", store.ErrLeaseConnLost)
		}
		return true, nil
	}

	reacquireForTest(locker, 5*time.Second, time.Second)

	checks := 0
	for _, call := range locker.callLog() {
		if call == "check" {
			checks++
		}
	}
	if checks != 2 {
		t.Fatalf("replacement connection checked %d times, want once per round (2): %v", checks, locker.callLog())
	}
	if got := locker.tryCalls(); got != 2+len(names) {
		t.Fatalf("locks attempted = %d, want the dropped round (2) plus every lease again (%d)", got, len(names))
	}
	for _, name := range names {
		requireHeld(t, leases[name])
		if passes[name].Err() != nil {
			t.Fatalf("pass of lease %s was cancelled: %v", name, passes[name].Err())
		}
		if !locker.holdsKey(schedulerLeaseKey(name)) {
			t.Fatalf("lease %s is not held after the retry", name)
		}
	}
}

// TestReacquireStopsAtItsBudget covers the bound on the whole round: an
// operation that could not finish inside the budget is not started (it would
// end a session that already holds re-taken locks), and the leases it would
// have re-taken are marked lost instead.
func TestReacquireStopsAtItsBudget(t *testing.T) {
	parkOwnershipMonitor(t)
	locker := newFakeLocker()
	names := []string{"budget-a", "budget-b", "budget-c", "budget-d"}
	leases := acquireFakeLeases(t, locker, names...)
	for _, lease := range leases {
		watchFakeLease(t, lease)
	}
	locker.dropSession()
	locker.resetCalls()
	locker.try = func(int64, int) (bool, error) {
		time.Sleep(100 * time.Millisecond)
		return true, nil
	}

	const budget = 400 * time.Millisecond
	const opTimeout = 150 * time.Millisecond
	start := time.Now()
	reacquireForTest(locker, budget, opTimeout)
	elapsed := time.Since(start)

	if elapsed > budget+opTimeout+500*time.Millisecond {
		t.Fatalf("re-acquire took %s, want it bounded by its %s budget", elapsed, budget)
	}
	lost := 0
	for _, lease := range leases {
		if isLost, _ := leaseState(lease); isLost {
			lost++
			requireLost(t, lease, "budget")
		}
	}
	if lost == 0 {
		t.Fatal("no lease was given up although the budget cannot cover four slow locks")
	}
	if lost == len(names) {
		t.Fatal("every lease was given up although the first locks fit the budget")
	}
	if got := locker.tryCalls(); got >= len(names) {
		t.Fatalf("locks attempted = %d: an operation was started that could not fit the budget", got)
	}
}

// TestReacquireMarksEveryLeaseLostWhenReplacementIsUnusable covers a
// replacement connection that cannot be confirmed: nothing is re-locked, and
// every lease it carried is marked lost with its pass cancelled.
func TestReacquireMarksEveryLeaseLostWhenReplacementIsUnusable(t *testing.T) {
	parkOwnershipMonitor(t)
	locker := newFakeLocker()
	names := []string{"unusable-a", "unusable-b", "unusable-c"}
	leases := acquireFakeLeases(t, locker, names...)
	passes := make(map[string]context.Context, len(names))
	for name, lease := range leases {
		passes[name] = watchFakeLease(t, lease)
	}
	locker.dropSession()
	locker.resetCalls()
	locker.check = func() error { return fmt.Errorf("no session: %w", store.ErrLeaseConnLost) }
	locker.try = func(int64, int) (bool, error) {
		t.Error("a lock was re-taken on an unusable replacement connection")
		return true, nil
	}

	reacquireForTest(locker, 2*time.Second, time.Second)

	if got := locker.tryCalls(); got != 0 {
		t.Fatalf("locks attempted = %d, want none", got)
	}
	for _, name := range names {
		requireLost(t, leases[name], "unavailable")
		requireCancelled(t, passes[name], name)
	}
}

// TestMonitorCancelsPassWhenLockIsNoLongerHeld covers the ownership check a
// running pass makes on the lease connection: a lock the session no longer
// holds cancels the pass.
func TestMonitorCancelsPassWhenLockIsNoLongerHeld(t *testing.T) {
	setOwnershipCheckInterval(t, 10*time.Millisecond)

	locker := newFakeLocker()
	lease, acquired, err := tryAcquireAdvisoryLease(context.Background(), locker, "monitor-lost")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() { lease.Release(context.Background()) })
	locker.holds = func(int64) (bool, error) { return false, nil }

	passCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lease.watch(passCtx, cancel)

	requireCancelled(t, passCtx, "monitor-lost")
	requireLost(t, lease, "no longer held")
}

// TestWatchCancelsPassWhenLeaseWasAlreadyLost covers a lease marked lost
// between being taken and its pass starting to watch it: the pass is
// cancelled right away instead of running on without a lock.
func TestWatchCancelsPassWhenLeaseWasAlreadyLost(t *testing.T) {
	parkOwnershipMonitor(t)
	locker := newFakeLocker()
	lease, acquired, err := tryAcquireAdvisoryLease(context.Background(), locker, "lost-before-watch")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() { lease.Release(context.Background()) })

	// The session ends after the lease is registered but before its pass
	// watches it, and another instance takes the lock in the meantime.
	locker.dropSession()
	locker.try = func(int64, int) (bool, error) { return false, nil }
	reacquireForTest(locker, 2*time.Second, time.Second)
	requireLost(t, lease, "another instance")

	passCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lease.watch(passCtx, cancel)

	requireCancelled(t, passCtx, "lost-before-watch")
}

// TestMonitorReacquiresAfterSessionLoss covers the same check when the
// session itself is gone: the lock is re-taken on the replacement connection
// and the pass keeps running.
func TestMonitorReacquiresAfterSessionLoss(t *testing.T) {
	setOwnershipCheckInterval(t, 10*time.Millisecond)

	locker := newFakeLocker()
	lease, acquired, err := tryAcquireAdvisoryLease(context.Background(), locker, "monitor-session")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() { lease.Release(context.Background()) })
	locker.holds = func(int64) (bool, error) {
		return false, fmt.Errorf("session ended: %w", store.ErrLeaseConnLost)
	}

	passCtx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	lease.watch(passCtx, cancel)

	deadline := time.Now().Add(5 * time.Second)
	for {
		checks := 0
		for _, call := range locker.callLog() {
			if call == "check" {
				checks++
			}
		}
		if checks > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the monitor did not re-acquire after the session was lost")
		}
		time.Sleep(10 * time.Millisecond)
	}
	requireHeld(t, lease)
	if passCtx.Err() != nil {
		t.Fatalf("pass was cancelled although its lock was re-taken: %v", passCtx.Err())
	}
	if !locker.holdsKey(lease.key) {
		t.Fatal("lock is not held on the replacement session")
	}
}

// TestAcquireWithDoneContextDoesNotTouchLeaseConnection pins that a job
// context which is already done is reported without reaching the shared lease
// connection: a cancelled statement there would end the session every other
// pass holds its lock on.
func TestAcquireWithDoneContextDoesNotTouchLeaseConnection(t *testing.T) {
	locker := newFakeLocker()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	lease, acquired, err := tryAcquireAdvisoryLease(ctx, locker, "done-ctx")
	if acquired || lease != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire with a cancelled context: lease=%v acquired=%v err=%v", lease, acquired, err)
	}
	if calls := locker.callLog(); len(calls) != 0 {
		t.Fatalf("lease connection was used: %v", calls)
	}

	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()
	if _, acquired, err := tryAcquireAdvisoryLease(expired, locker, "expired-ctx"); acquired || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquire with an expired context: acquired=%v err=%v", acquired, err)
	}
	if calls := locker.callLog(); len(calls) != 0 {
		t.Fatalf("lease connection was used: %v", calls)
	}
}

// jobCancellingLocker holds a lock statement in flight until the job context
// is cancelled, then reports whether the statement's own context went with it.
type jobCancellingLocker struct {
	*fakeLocker
	jobCtx  context.Context
	entered chan struct{}
}

func (l *jobCancellingLocker) TryAdvisoryLock(ctx context.Context, key int64) (bool, error) {
	close(l.entered)
	<-l.jobCtx.Done()
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("lock statement was cancelled with the job: %w", err)
	}
	return l.fakeLocker.TryAdvisoryLock(ctx, key)
}

// TestAcquireDoesNotCancelLockStatementWithTheJob pins that the lock
// statement on the shared lease connection runs on its own budget: a job
// cancelled while the statement is in flight must not fail it, because a
// failed statement there ends the session every other pass holds its lock on.
func TestAcquireDoesNotCancelLockStatementWithTheJob(t *testing.T) {
	jobCtx, cancelJob := context.WithCancel(context.Background())
	defer cancelJob()
	locker := &jobCancellingLocker{fakeLocker: newFakeLocker(), jobCtx: jobCtx, entered: make(chan struct{})}

	type outcome struct {
		lease    *schedulerLease
		acquired bool
		err      error
	}
	done := make(chan outcome, 1)
	go func() {
		lease, acquired, err := tryAcquireAdvisoryLease(jobCtx, locker, "op-ctx")
		done <- outcome{lease, acquired, err}
	}()

	select {
	case <-locker.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("acquire never reached the lease connection")
	}
	cancelJob()

	select {
	case got := <-done:
		if got.err != nil || !got.acquired || got.lease == nil {
			t.Fatalf("acquire with the job cancelled mid-statement: lease=%v acquired=%v err=%v", got.lease, got.acquired, got.err)
		}
		got.lease.Release(context.Background())
	case <-time.After(10 * time.Second):
		t.Fatal("acquire did not return after the job was cancelled")
	}
}

// ctxCheckingLocker refuses a statement whose context is already done, the
// way the lease connection's driver does.
type ctxCheckingLocker struct {
	*fakeLocker
}

func (l ctxCheckingLocker) AdvisoryUnlock(ctx context.Context, key int64) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, fmt.Errorf("unlock ran on a done context: %w", err)
	}
	return l.fakeLocker.AdvisoryUnlock(ctx, key)
}

// TestReleaseUnlocksAfterJobDeadline pins that giving a lease back does not
// depend on the job's context: a pass that ran out of time must still unlock,
// and must not fail the statement on the shared lease connection, which would
// end the session every other pass holds its lock on.
func TestReleaseUnlocksAfterJobDeadline(t *testing.T) {
	locker := ctxCheckingLocker{fakeLocker: newFakeLocker()}
	jobCtx, cancelJob := context.WithCancel(context.Background())
	lease, acquired, err := tryAcquireAdvisoryLease(jobCtx, locker, "release-after-deadline")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	cancelJob() // the job ran out of time before it could release

	lease.Release(jobCtx)

	if locker.holdsKey(lease.key) {
		t.Fatal("the lock was not released after the job context was cancelled")
	}
}

// levelRecorder captures records with their level.
type levelRecorder struct {
	mu      sync.Mutex
	records []slog.Record
}

func (r *levelRecorder) Enabled(context.Context, slog.Level) bool { return true }
func (r *levelRecorder) WithAttrs([]slog.Attr) slog.Handler       { return r }
func (r *levelRecorder) WithGroup(string) slog.Handler            { return r }
func (r *levelRecorder) Handle(_ context.Context, rec slog.Record) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, rec.Clone())
	return nil
}

func (r *levelRecorder) has(level slog.Level, substring string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rec := range r.records {
		if rec.Level == level && strings.Contains(rec.Message, substring) {
			return true
		}
	}
	return false
}

// TestReleaseOfUnheldLockIsAnError pins that a release which finds the lock
// unheld is reported at Error level, not as a warning.
func TestReleaseOfUnheldLockIsAnError(t *testing.T) {
	locker := newFakeLocker()
	lease, acquired, err := tryAcquireAdvisoryLease(context.Background(), locker, "unheld-release")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	locker.unlock = func(int64) (bool, error) { return false, nil }

	recorder := &levelRecorder{}
	previous := slog.Default()
	slog.SetDefault(slog.New(recorder))
	t.Cleanup(func() { slog.SetDefault(previous) })

	lease.Release(context.Background())
	if !recorder.has(slog.LevelError, "was not held at release") {
		t.Fatal("release of an unheld advisory lock was not reported at Error level")
	}
}

// TestRunUnderLeaseReportsInProcessHolder pins the skip reason: a lease this
// process already holds is not "another instance".
func TestRunUnderLeaseReportsInProcessHolder(t *testing.T) {
	locker := newFakeLocker()
	leases := acquireFakeLeases(t, locker, "in-process")
	_ = leases

	h := installCaptureLog(t)
	ran := false
	runUnderLease(context.Background(), nil, false, nil, "in-process", func(context.Context) { ran = true })
	if ran {
		t.Fatal("pass ran although this process already holds the lease")
	}
	if !h.contains("already held in this process") {
		t.Fatalf("in-process skip was not reported as such; captured messages: %v", h.all())
	}
	if h.contains("another instance") {
		t.Fatalf("in-process skip was reported as another instance; captured messages: %v", h.all())
	}
}

func TestLeaseRecoveryOnlyRetakesLostSession(t *testing.T) {
	a, b := newFakeLocker(), newFakeLocker()
	recovered := acquireFakeLeases(t, a, "replacement")["replacement"]
	unaffected := acquireFakeLeases(t, b, "unaffected")["unaffected"]
	a.dropSession()
	checks := 0
	a.check = func() error {
		checks++
		if checks == 1 {
			return errors.New("SQLSTATE 53300")
		}
		return nil
	}
	b.resetCalls()
	reacquireForTest(a, time.Second, 100*time.Millisecond)
	if checks != 2 || !a.holdsKey(recovered.key) || len(b.callLog()) != 0 {
		t.Fatalf("checks=%d unrelated operations=%v", checks, b.callLog())
	}
	requireHeld(t, recovered)
	requireHeld(t, unaffected)
}

func TestLeaseMonitorRetriesOnlyUncertainReads(t *testing.T) {
	for _, tc := range []struct {
		name             string
		recover, missing bool
		wantCalls        int
	}{
		{"transient", true, false, 2}, {"persistent", false, false, 2}, {"stolen", false, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parkOwnershipMonitor(t)
			locker := newFakeLocker()
			lease := acquireFakeLeases(t, locker, tc.name)[tc.name]
			pass := watchFakeLease(t, lease)
			calls := 0
			locker.holds = func(int64) (bool, error) {
				calls++
				if tc.missing {
					return false, nil
				}
				if tc.recover && calls == 2 {
					return true, nil
				}
				return false, errors.New("statement timeout")
			}
			if got := lease.verifyOwnership(pass); got != tc.recover || calls != tc.wantCalls || (pass.Err() == nil) != tc.recover {
				t.Fatalf("held=%v calls=%d canceled=%v", got, calls, pass.Err())
			}
		})
	}
}

func TestLeaseLostBeforeWatchDoesNotStartJob(t *testing.T) {
	locker := newFakeLocker()
	lease := acquireFakeLeases(t, locker, "lost-before-start")["lost-before-start"]
	locker.dropSession()
	locker.try = func(int64, int) (bool, error) { return false, nil }
	reacquireForTest(locker, time.Second, 100*time.Millisecond)
	runUnderLease(t.Context(), lease, true, nil, lease.name, func(context.Context) { t.Error("started a job without ownership") })
}
