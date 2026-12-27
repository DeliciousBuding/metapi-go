package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
)

// The tests in this file need PostgreSQL: they exercise the advisory-lock
// path, which only exists for that dialect. They reproduce issue #1701, where
// every pass took its lease connection from the application pool and the
// first query of each pass then waited forever for a connection that only
// its own Release could free.

func openLeaseTestPostgres(t *testing.T, applicationName string, maxOpen int) *store.DB {
	t.Helper()
	dsn := os.Getenv("PG_TEST_DSN")
	if dsn == "" {
		t.Skip("PG_TEST_DSN not set; skipping PostgreSQL scheduler lease test")
	}
	db, err := store.OpenWithPostgresSSLModeAndPool(store.DialectPostgres, dsn, "", store.PostgresPoolConfig{
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    1,
		ApplicationName: applicationName,
	})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	ResetLeasePressureForTest()
	t.Cleanup(ResetLeasePressureForTest)
	return db
}

// advisoryLockFree reports whether key is free, as seen by another session.
// When it is, the probe session gives it back before returning.
func advisoryLockFree(t *testing.T, observer *store.DB, key int64) bool {
	t.Helper()
	var free bool
	if err := observer.QueryRow("SELECT pg_try_advisory_lock($1)", key).Scan(&free); err != nil {
		t.Fatalf("probe advisory lock: %v", err)
	}
	if free {
		if _, err := observer.Exec("SELECT pg_advisory_unlock($1)", key); err != nil {
			t.Fatalf("release probe lock: %v", err)
		}
	}
	return free
}

// leaseBackendPID returns the backend that carries this test's advisory
// locks, or 0 when there is none. Only a connection opened with this test's
// application name is considered.
func leaseBackendPID(t *testing.T, observer *store.DB, applicationName string) int {
	t.Helper()
	var pid int
	err := observer.QueryRow(`SELECT l.pid FROM pg_locks l
		JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE l.locktype = 'advisory' AND l.granted AND a.application_name = $1
		LIMIT 1`, applicationName).Scan(&pid)
	if errors.Is(err, sql.ErrNoRows) {
		return 0
	}
	if err != nil {
		t.Fatalf("find the lease backend: %v", err)
	}
	return pid
}

// advisoryLockHolders counts the sessions that hold the advisory lock key.
func advisoryLockHolders(t *testing.T, observer *store.DB, key int64) int {
	t.Helper()
	var holders int
	err := observer.QueryRow(`SELECT count(*) FROM pg_locks
		WHERE locktype = 'advisory' AND granted AND objsubid = 1
		  AND classid = (($1::bigint >> 32) & 4294967295)::oid
		  AND objid = ($1::bigint & 4294967295)::oid`, key).Scan(&holders)
	if err != nil {
		t.Fatalf("count holders of advisory lock: %v", err)
	}
	return holders
}

// terminateLeaseBackend ends the backend that carries this test's advisory
// locks and waits until the server has dropped it.
func terminateLeaseBackend(t *testing.T, observer *store.DB, applicationName string) {
	t.Helper()
	pid := leaseBackendPID(t, observer, applicationName)
	if pid == 0 {
		t.Fatal("no lease backend holds an advisory lock")
	}
	var terminated bool
	if err := observer.QueryRow("SELECT pg_terminate_backend($1)", pid).Scan(&terminated); err != nil || !terminated {
		t.Fatalf("terminate lease backend %d: terminated=%v err=%v", pid, terminated, err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var alive bool
		if err := observer.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE pid = $1)", pid).Scan(&alive); err != nil {
			t.Fatalf("wait for lease backend %d: %v", pid, err)
		}
		if !alive {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("lease backend %d is still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestSchedulerLeasePostgresLeavesApplicationPoolFree runs as many passes as
// the pool has connections, all holding their lease at the same time. Every
// pass must still get its first query answered and a ping must succeed while
// the leases are held: that is what /ready and request handlers depend on.
func TestSchedulerLeasePostgresLeavesApplicationPoolFree(t *testing.T) {
	const passes = 4
	db := openLeaseTestPostgres(t, "metapi-lease-pool-free", passes)

	// Stands in for the per-pass job deadline of production (15 minutes).
	jobCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	held := make(chan *schedulerLease, passes)
	results := make(chan error, passes)
	proceed := make(chan struct{})
	var proceedOnce sync.Once
	unblock := func() { proceedOnce.Do(func() { close(proceed) }) }
	defer unblock()

	var wg sync.WaitGroup
	for i := 0; i < passes; i++ {
		name := fmt.Sprintf("pool-free-%s-%d", t.Name(), i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			lease, acquired, err := tryAcquireSchedulerLease(jobCtx, db, name)
			if err != nil || !acquired {
				held <- nil
				results <- fmt.Errorf("acquire %s: acquired=%v err=%v", name, acquired, err)
				return
			}
			held <- lease
			<-proceed
			var one int
			err = db.QueryRowContext(jobCtx, "SELECT 1").Scan(&one)
			lease.Release(jobCtx)
			results <- err
		}()
	}

	leases := make([]*schedulerLease, 0, passes)
	for i := 0; i < passes; i++ {
		select {
		case lease := <-held:
			if lease == nil {
				t.Fatalf("pass %d could not take its lease", i)
			}
			leases = append(leases, lease)
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of %d passes took their lease in time", i, passes)
		}
	}
	t.Cleanup(func() {
		for _, lease := range leases {
			lease.Release(context.Background())
		}
	})

	stats, _ := db.PoolStats()
	if stats.InUse != 0 {
		t.Fatalf("%d leases occupy %d of %d application connections", passes, stats.InUse, passes)
	}
	pingCtx, pingCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer pingCancel()
	if err := db.PingContext(pingCtx); err != nil {
		t.Fatalf("ping with %d leases held: %v", passes, err)
	}

	unblock()
	for i := 0; i < passes; i++ {
		select {
		case err := <-results:
			if err != nil {
				t.Fatalf("pass %d: %v", i, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("pass %d did not finish its query", i)
		}
	}
	wg.Wait()
}

// TestSchedulerLeasePostgresQueryTimeoutReleasesLease pins the other half of
// #1701: when a pass cannot get an application connection, its query fails at
// the pass deadline instead of waiting forever, and the lease goes back even
// though the deadline has already fired. Passes that are still running keep
// their leases.
func TestSchedulerLeasePostgresQueryTimeoutReleasesLease(t *testing.T) {
	const blockers = 3
	const ownerApp = "metapi-lease-query-timeout"
	db := openLeaseTestPostgres(t, ownerApp, blockers)
	observer := openLeaseTestPostgres(t, ownerApp+"-observer", 1)

	// Every application connection is stuck in a query for the length of the
	// test: the passes wait for a lock another session holds until the test
	// lets go. A pass that still gets a connection is not what this pins.
	const blockerLockKey = int64(-1701)
	locker := openLeaseTestPostgres(t, ownerApp+"-locker", 1)
	lockerConn, err := locker.Conn(context.Background())
	if err != nil {
		t.Fatalf("locker connection: %v", err)
	}
	if _, err := lockerConn.ExecContext(context.Background(), "SELECT pg_advisory_lock($1)", blockerLockKey); err != nil {
		t.Fatalf("take blocker lock: %v", err)
	}
	releaseBlockers := sync.OnceFunc(func() {
		_, _ = lockerConn.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", blockerLockKey)
	})
	defer func() {
		releaseBlockers()
		_ = lockerConn.Close()
	}()

	blockCtx, stopBlockers := context.WithTimeout(context.Background(), time.Minute)
	defer stopBlockers()
	finished := make(chan error, blockers)
	blockerNames := make([]string, 0, blockers)
	for i := 0; i < blockers; i++ {
		name := fmt.Sprintf("blocked-%s-%d", t.Name(), i)
		blockerNames = append(blockerNames, name)
		lease, acquired, err := tryAcquireSchedulerLease(context.Background(), db, name)
		if err != nil || !acquired || lease == nil {
			t.Fatalf("blocker %d: acquired=%v err=%v", i, acquired, err)
		}
		t.Cleanup(func() { lease.Release(context.Background()) })
		// The pass is parked in its first query, as a hung pass is.
		go func() {
			rows, err := db.QueryContext(blockCtx, "SELECT pg_advisory_lock($1)", blockerLockKey)
			if err == nil {
				err = rows.Close()
			}
			if err == nil {
				// Hand the lock on so the other parked passes can finish too.
				_, err = db.ExecContext(context.Background(), "SELECT pg_advisory_unlock($1)", blockerLockKey)
			}
			finished <- err
		}()
	}
	busyDeadline := time.Now().Add(10 * time.Second)
	for {
		stats, _ := db.PoolStats()
		if stats.InUse == blockers {
			break
		}
		if time.Now().After(busyDeadline) {
			t.Fatalf("application connections busy = %d, want %d", stats.InUse, blockers)
		}
		time.Sleep(10 * time.Millisecond)
	}

	pidBefore := leaseBackendPID(t, observer, ownerApp)
	if pidBefore == 0 {
		t.Fatal("no lease backend holds the blockers' locks")
	}

	name := "late-" + t.Name()
	lease, acquired, err := tryAcquireSchedulerLease(context.Background(), db, name)
	if err != nil || !acquired || lease == nil {
		t.Fatalf("late pass could not take its lease while %d queries run: acquired=%v err=%v", blockers, acquired, err)
	}
	if second, acquired, err := tryAcquireSchedulerLease(context.Background(), db, name); acquired || err != nil || second != nil {
		t.Fatalf("lease handed out twice: acquired=%v err=%v", acquired, err)
	}

	queryCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	var one int
	if err := db.QueryRowContext(queryCtx, "SELECT 1").Scan(&one); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late pass query error = %v, want context deadline exceeded", err)
	}
	// Releasing with the job's expired context must unlock on the same
	// session: failing the statement would end it and drop the blockers'
	// locks with it.
	lease.Release(queryCtx)
	if pidAfter := leaseBackendPID(t, observer, ownerApp); pidAfter != pidBefore {
		t.Fatalf("release with an expired job context ended the lease session: backend %d became %d", pidBefore, pidAfter)
	}

	again, acquired, err := tryAcquireSchedulerLease(context.Background(), db, name)
	if err != nil || !acquired || again == nil {
		t.Fatalf("late pass kept its lease after its query failed: acquired=%v err=%v", acquired, err)
	}
	again.Release(context.Background())

	for _, blocker := range blockerNames {
		if second, acquired, err := tryAcquireSchedulerLease(context.Background(), db, blocker); acquired || err != nil || second != nil {
			t.Fatalf("blocker %s lost its lease: acquired=%v err=%v", blocker, acquired, err)
		}
	}

	releaseBlockers()
	for i := 0; i < blockers; i++ {
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("blocker query %d: %v", i, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("blocker query %d did not finish after the lock was released", i)
		}
	}
}

// TestSchedulerLeasePostgresReacquiresLocksAfterConnectionLoss covers the
// shared lease connection: when the server ends it, every lock it carried is
// gone, so the passes that are still running must get theirs back on the
// replacement connection instead of silently losing cross-instance
// exclusion.
func TestSchedulerLeasePostgresReacquiresLocksAfterConnectionLoss(t *testing.T) {
	const ownerApp = "metapi-lease-conn-loss-owner"
	db := openLeaseTestPostgres(t, ownerApp, 3)
	observer := openLeaseTestPostgres(t, "metapi-lease-conn-loss-observer", 1)

	names := []string{"loss-a-" + t.Name(), "loss-b-" + t.Name()}
	leases := make([]*schedulerLease, 0, len(names))
	for _, name := range names {
		lease, acquired, err := tryAcquireSchedulerLease(context.Background(), db, name)
		if err != nil || !acquired || lease == nil {
			t.Fatalf("acquire %s: acquired=%v err=%v", name, acquired, err)
		}
		leases = append(leases, lease)
	}
	t.Cleanup(func() {
		for _, lease := range leases {
			lease.Release(context.Background())
		}
	})
	for _, name := range names {
		if advisoryLockFree(t, observer, schedulerLeaseKey(name)) {
			t.Fatalf("lease %s is not held on the server", name)
		}
	}

	terminateLeaseBackend(t, observer, ownerApp)

	// The first statement on the ended connection fails and is reported.
	late := "loss-c-" + t.Name()
	if _, acquired, err := tryAcquireSchedulerLease(context.Background(), db, late); err == nil || acquired {
		t.Fatalf("first lease statement after the connection ended: acquired=%v err=%v, want an error", acquired, err)
	}
	// The leases that are still held were re-taken on the replacement, and
	// the store counts what the server holds.
	for i, name := range names {
		if advisoryLockFree(t, observer, schedulerLeaseKey(name)) {
			t.Fatalf("lease %s lost its advisory lock with the connection", name)
		}
		requireHeld(t, leases[i])
		if held, err := db.HoldsAdvisoryLock(context.Background(), leases[i].key); err != nil || !held {
			t.Fatalf("lease %s after re-acquire: held=%v err=%v, want held", name, held, err)
		}
	}
	lease, acquired, err := tryAcquireSchedulerLease(context.Background(), db, late)
	if err != nil || !acquired || lease == nil {
		t.Fatalf("lease on the replacement connection: acquired=%v err=%v", acquired, err)
	}
	lease.Release(context.Background())
}

// TestLeasedPassQueriesFailAtJobDeadlineWhenPoolIsExhausted pins the query
// half of #1701 for the passes that run under a scheduler lease: with no
// connection left in the pool, a pass ends at its job deadline instead of
// waiting forever for a connection that only its own Release could free.
func TestLeasedPassQueriesFailAtJobDeadlineWhenPoolIsExhausted(t *testing.T) {
	cases := map[string]func(ctx context.Context, db *store.DB){
		"backup-webdav": func(ctx context.Context, db *store.DB) {
			NewBackupWebdavScheduler(db, testConfig()).runExportLocked(ctx, &BackupWebdavConfig{ExportType: "all"}, db)
		},
		"channel-recovery": func(ctx context.Context, db *store.DB) {
			NewChannelRecoveryScheduler(db, testConfig()).runSweepLocked(ctx, db)
		},
		"checkin": func(ctx context.Context, db *store.DB) {
			NewCheckinScheduler(db, testConfig()).runIntervalPassLocked(ctx, db)
		},
		"model-probe": func(ctx context.Context, db *store.DB) {
			NewModelProbeScheduler(db, testConfig()).runProbeLocked(ctx, db)
		},
		"site-announcement": func(ctx context.Context, db *store.DB) {
			s := NewSiteAnnouncementScheduler(db, testConfig())
			s.SetSyncFunc(nil)
			s.runSyncLocked(ctx, db)
		},
		"sub2api-refresh": func(ctx context.Context, db *store.DB) {
			NewSub2APIRefreshScheduler(db, testConfig()).runPassLocked(ctx, db)
		},
	}
	for name, run := range cases {
		t.Run(name, func(t *testing.T) {
			db := sqlitetest.Open(t)
			conn, err := db.Conn(context.Background())
			if err != nil {
				t.Fatalf("take the only connection: %v", err)
			}
			t.Cleanup(func() { conn.Close() })

			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			done := make(chan struct{})
			go func() {
				defer close(done)
				run(ctx, db)
			}()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("pass is still waiting for a connection 5s after its job deadline")
			}
		})
	}
}

// TestSchedulerLeasePostgresDoneContextLeavesSessionIntact pins that a job
// context which is already done is reported without touching the shared lease
// connection: a cancelled statement there would end the session and drop
// every lock the other passes hold.
func TestSchedulerLeasePostgresDoneContextLeavesSessionIntact(t *testing.T) {
	const ownerApp = "metapi-lease-done-ctx"
	db := openLeaseTestPostgres(t, ownerApp, 3)
	observer := openLeaseTestPostgres(t, ownerApp+"-observer", 1)

	held, acquired, err := tryAcquireSchedulerLease(context.Background(), db, "done-ctx-a")
	if err != nil || !acquired {
		t.Fatalf("acquire: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() { held.Release(context.Background()) })
	pidBefore := leaseBackendPID(t, observer, ownerApp)

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, acquired, err := tryAcquireSchedulerLease(cancelled, db, "done-ctx-b"); acquired || !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire with a cancelled context: acquired=%v err=%v", acquired, err)
	}

	if pidAfter := leaseBackendPID(t, observer, ownerApp); pidAfter != pidBefore {
		t.Fatalf("lease session changed from backend %d to %d", pidBefore, pidAfter)
	}
	if advisoryLockFree(t, observer, held.key) {
		t.Fatal("the other pass lost its lock")
	}
	if stillHeld, err := db.HoldsAdvisoryLock(context.Background(), held.key); err != nil || !stillHeld {
		t.Fatalf("HoldsAdvisoryLock: held=%v err=%v", stillHeld, err)
	}
}

// TestSchedulerLeasePostgresStolenLockCancelsPass covers a lock another
// instance takes after the lease session ended: it is not re-taken, its pass
// is cancelled, and its release leaves the other instance's lock alone.
func TestSchedulerLeasePostgresStolenLockCancelsPass(t *testing.T) {
	parkOwnershipMonitor(t)
	const ownerApp = "metapi-lease-stolen"
	db := openLeaseTestPostgres(t, ownerApp, 3)
	observer := openLeaseTestPostgres(t, ownerApp+"-observer", 1)

	kept, acquired, err := tryAcquireSchedulerLease(context.Background(), db, "stolen-kept")
	if err != nil || !acquired {
		t.Fatalf("acquire kept: acquired=%v err=%v", acquired, err)
	}
	t.Cleanup(func() { kept.Release(context.Background()) })
	stolen, acquired, err := tryAcquireSchedulerLease(context.Background(), db, "stolen-taken")
	if err != nil || !acquired {
		t.Fatalf("acquire stolen: acquired=%v err=%v", acquired, err)
	}
	stolenCtx, cancelStolen := context.WithCancel(context.Background())
	t.Cleanup(cancelStolen)
	stolen.watch(stolenCtx, cancelStolen)

	terminateLeaseBackend(t, observer, ownerApp)
	// The other instance takes the lock before this process can re-take it.
	if _, err := observer.Exec("SELECT pg_advisory_lock($1)", stolen.key); err != nil {
		t.Fatalf("other instance takes the lock: %v", err)
	}
	t.Cleanup(func() { _, _ = observer.Exec("SELECT pg_advisory_unlock($1)", stolen.key) })

	// The first statement on the ended session fails and triggers the round.
	if _, acquired, err := tryAcquireSchedulerLease(context.Background(), db, "stolen-trigger"); acquired || err == nil {
		t.Fatalf("first lease statement after the session ended: acquired=%v err=%v, want an error", acquired, err)
	}

	if advisoryLockFree(t, observer, kept.key) {
		t.Fatal("the other lease was not re-taken")
	}
	requireHeld(t, kept)
	requireLost(t, stolen, "another instance")
	requireCancelled(t, stolenCtx, "stolen-taken")
	if got := advisoryLockHolders(t, observer, stolen.key); got != 1 {
		t.Fatalf("holders of the stolen lock = %d, want only the other instance", got)
	}

	stolen.Release(context.Background())
	if got := advisoryLockHolders(t, observer, stolen.key); got != 1 {
		t.Fatalf("holders of the stolen lock after release = %d, want only the other instance", got)
	}
}

// TestSchedulerLeasePostgresPassCancelledWhenLockLostMidRun runs a pass under
// the lease, takes its lock away while it runs, and requires the pass to be
// cancelled by the ownership monitor.
func TestSchedulerLeasePostgresPassCancelledWhenLockLostMidRun(t *testing.T) {
	setOwnershipCheckInterval(t, 50*time.Millisecond)

	const ownerApp = "metapi-lease-midrun"
	db := openLeaseTestPostgres(t, ownerApp, 3)
	observer := openLeaseTestPostgres(t, ownerApp+"-observer", 1)
	name := "midrun-" + t.Name()
	key := schedulerLeaseKey(name)

	started := make(chan struct{})
	cancelled := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		runWithSchedulerLease(context.Background(), db, name, func(passCtx context.Context) {
			close(started)
			<-passCtx.Done()
			close(cancelled)
		})
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("pass did not start")
	}

	// End the lease session and take the key as another instance would. The
	// pass may win the race once by re-taking its lock; then it is ended
	// again, until the key is gone for good.
	deadline := time.Now().Add(30 * time.Second)
	for {
		select {
		case <-cancelled:
		case <-time.After(10 * time.Millisecond):
			if time.Now().After(deadline) {
				t.Fatal("pass was not cancelled after its lock was taken away")
			}
			if pid := leaseBackendPID(t, observer, ownerApp); pid != 0 {
				if _, err := observer.Exec("SELECT pg_terminate_backend($1)", pid); err != nil {
					t.Fatalf("terminate lease backend %d: %v", pid, err)
				}
			}
			var got bool
			if err := observer.QueryRow("SELECT pg_try_advisory_lock($1)", key).Scan(&got); err != nil {
				t.Fatalf("other instance tries the lock: %v", err)
			}
			continue
		}
		break
	}
	<-done
	if _, err := observer.Exec("SELECT pg_advisory_unlock($1)", key); err != nil {
		t.Logf("release the key taken by the test: %v", err)
	}
}
