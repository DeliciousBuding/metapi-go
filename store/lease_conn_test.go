package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func openLeaseConnTestPostgres(t *testing.T, applicationName string, maxOpen int) *DB {
	t.Helper()
	dsn := os.Getenv("PG_TEST_DSN")
	if dsn == "" {
		t.Skip("PG_TEST_DSN not set; skipping PostgreSQL lease connection test")
	}
	db, err := OpenWithPostgresSSLModeAndPool(DialectPostgres, dsn, "", PostgresPoolConfig{
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    1,
		ApplicationName: applicationName,
	})
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestAdvisoryLockNeedsPostgresPool(t *testing.T) {
	db, err := Open(DialectSQLite, ":memory:", false)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer db.Close()
	if _, err := db.TryAdvisoryLock(context.Background(), 1); err == nil {
		t.Fatal("TryAdvisoryLock on SQLite: err = nil, want an error")
	}
	if _, err := (&DB{}).AdvisoryUnlock(context.Background(), 1); err == nil {
		t.Fatal("AdvisoryUnlock on a database without a pool: err = nil, want an error")
	}
}

// TestAdvisoryLockRunsOutsideApplicationPool pins the #1701 contract at the
// store layer: holding an advisory lock must not take an application
// connection, even when the pool has exactly one.
func TestAdvisoryLockRunsOutsideApplicationPool(t *testing.T) {
	const applicationName = "metapi-store-lease-pool"
	db := openLeaseConnTestPostgres(t, applicationName, 1)
	ctx := context.Background()

	locked, err := db.TryAdvisoryLock(ctx, 1701)
	if err != nil || !locked {
		t.Fatalf("TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	var one int
	if err := db.QueryRowContext(ctx, "SELECT 1").Scan(&one); err != nil {
		t.Fatalf("application query while a lock is held: %v", err)
	}
	if stats, _ := db.PoolStats(); stats.InUse != 0 {
		t.Fatalf("advisory lock occupies %d application connection(s)", stats.InUse)
	}

	released, err := db.AdvisoryUnlock(ctx, 1701)
	if err != nil || !released {
		t.Fatalf("AdvisoryUnlock: released=%v err=%v", released, err)
	}
	released, err = db.AdvisoryUnlock(ctx, 1701)
	if err != nil || released {
		t.Fatalf("second AdvisoryUnlock: released=%v err=%v, want false", released, err)
	}

	// Close must end the lease connection together with the application pool.
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	observer := openLeaseConnTestPostgres(t, applicationName+"-observer", 1)
	deadline := time.Now().Add(10 * time.Second)
	for {
		var backends int
		err := observer.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", applicationName).Scan(&backends)
		if err != nil {
			t.Fatalf("count lease backends: %v", err)
		}
		if backends == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d lease backend(s) still open after Close", backends)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestAdvisoryLockExcludesOtherHandles is the cross-instance half: a second
// database handle cannot take a key the first one holds.
func TestAdvisoryLockExcludesOtherHandles(t *testing.T) {
	const key = int64(4242)
	owner := openLeaseConnTestPostgres(t, "metapi-store-lease-owner", 2)
	other := openLeaseConnTestPostgres(t, "metapi-store-lease-other", 2)
	ctx := context.Background()

	locked, err := owner.TryAdvisoryLock(ctx, key)
	if err != nil || !locked {
		t.Fatalf("owner TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	locked, err = other.TryAdvisoryLock(ctx, key)
	if err != nil || locked {
		t.Fatalf("other TryAdvisoryLock while held: locked=%v err=%v, want false", locked, err)
	}
	released, err := owner.AdvisoryUnlock(ctx, key)
	if err != nil || !released {
		t.Fatalf("owner AdvisoryUnlock: released=%v err=%v", released, err)
	}
	locked, err = other.TryAdvisoryLock(ctx, key)
	if err != nil || !locked {
		t.Fatalf("other TryAdvisoryLock after release: locked=%v err=%v", locked, err)
	}
	released, err = other.AdvisoryUnlock(ctx, key)
	if err != nil || !released {
		t.Fatalf("other AdvisoryUnlock: released=%v err=%v", released, err)
	}
}

// leaseBackendPID returns the backend that carries this test's advisory
// locks, as another session sees it.
func leaseBackendPID(t *testing.T, observer *DB, applicationName string) int {
	t.Helper()
	var pid int
	err := observer.QueryRow(`SELECT l.pid FROM pg_locks l
		JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE l.locktype = 'advisory' AND l.granted AND a.application_name = $1
		LIMIT 1`, applicationName).Scan(&pid)
	if err != nil {
		t.Fatalf("find the lease backend: %v", err)
	}
	return pid
}

// TestAdvisoryLockReplacesFailedConnection ends the lease backend the way a
// restart, failover or idle timeout would. The statement that hits the dead
// connection fails; the next one runs on a replacement.
func TestAdvisoryLockReplacesFailedConnection(t *testing.T) {
	const applicationName = "metapi-store-lease-replace"
	db := openLeaseConnTestPostgres(t, applicationName, 2)
	observer := openLeaseConnTestPostgres(t, applicationName+"-observer", 1)
	ctx := context.Background()

	locked, err := db.TryAdvisoryLock(ctx, 1)
	if err != nil || !locked {
		t.Fatalf("TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	pid := leaseBackendPID(t, observer, applicationName)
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
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lease backend %d is still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}

	_, err = db.AdvisoryUnlock(ctx, 1)
	if !errors.Is(err, ErrLeaseConnLost) {
		t.Fatalf("AdvisoryUnlock on the ended connection: err = %v, want ErrLeaseConnLost", err)
	}
	for _, key := range []int64{1, 2} {
		locked, err := db.TryAdvisoryLock(ctx, key)
		if err != nil || !locked {
			t.Fatalf("TryAdvisoryLock(%d) on the replacement: locked=%v err=%v", key, locked, err)
		}
		released, err := db.AdvisoryUnlock(ctx, key)
		if err != nil || !released {
			t.Fatalf("AdvisoryUnlock(%d) on the replacement: released=%v err=%v", key, released, err)
		}
	}
}

// TestAdvisoryLockQueuedPastDeadlineKeepsSession pins that a caller whose
// context ran out while it queued for the lease connection does not end the
// session: its statement never reached the server, and the passes that hold
// their locks on that session keep them.
func TestAdvisoryLockQueuedPastDeadlineKeepsSession(t *testing.T) {
	const applicationName = "metapi-store-lease-queued"
	db := openLeaseConnTestPostgres(t, applicationName, 2)
	observer := openLeaseConnTestPostgres(t, applicationName+"-observer", 1)
	ctx := context.Background()

	locked, err := db.TryAdvisoryLock(ctx, 1)
	if err != nil || !locked {
		t.Fatalf("TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	pid := leaseBackendPID(t, observer, applicationName)

	// One caller holds the lease connection while the next one queues until
	// its budget is spent.
	db.lease.mu.Lock()
	queuedCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	type outcome struct {
		locked bool
		err    error
	}
	queued := make(chan outcome, 1)
	go func() {
		locked, err := db.TryAdvisoryLock(queuedCtx, 2)
		queued <- outcome{locked, err}
	}()
	<-queuedCtx.Done()
	db.lease.mu.Unlock()

	got := <-queued
	if got.locked || !errors.Is(got.err, context.DeadlineExceeded) {
		t.Fatalf("queued TryAdvisoryLock: locked=%v err=%v, want context deadline exceeded", got.locked, got.err)
	}
	if errors.Is(got.err, ErrLeaseConnLost) {
		t.Fatal("a caller that ran out of time while queueing ended the lease session")
	}

	// Same backend, same lock, and the connection still takes statements.
	if pidAfter := leaseBackendPID(t, observer, applicationName); pidAfter != pid {
		t.Fatalf("lease backend changed from %d to %d", pid, pidAfter)
	}
	if held, err := db.HoldsAdvisoryLock(ctx, 1); err != nil || !held {
		t.Fatalf("HoldsAdvisoryLock after the queued caller timed out: held=%v err=%v", held, err)
	}
	if locked, err := db.TryAdvisoryLock(ctx, 2); err != nil || !locked {
		t.Fatalf("TryAdvisoryLock on the same session: locked=%v err=%v", locked, err)
	}
	if released, err := db.AdvisoryUnlock(ctx, 2); err != nil || !released {
		t.Fatalf("AdvisoryUnlock on the same session: released=%v err=%v", released, err)
	}
}

// TestAdvisoryLockDoesNotStackSameKey pins the hard constraint the in-process
// exclusion relies on: a key this connection already holds is not taken
// again, and one unlock frees it for other sessions.
func TestAdvisoryLockDoesNotStackSameKey(t *testing.T) {
	const key = int64(77)
	db := openLeaseConnTestPostgres(t, "metapi-store-lease-stack", 2)
	other := openLeaseConnTestPostgres(t, "metapi-store-lease-stack-other", 2)
	ctx := context.Background()

	locked, err := db.TryAdvisoryLock(ctx, key)
	if err != nil || !locked {
		t.Fatalf("first TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	locked, err = db.TryAdvisoryLock(ctx, key)
	if err != nil || locked {
		t.Fatalf("second TryAdvisoryLock on a held key: locked=%v err=%v, want false", locked, err)
	}
	held, err := db.HoldsAdvisoryLock(ctx, key)
	if err != nil || !held {
		t.Fatalf("HoldsAdvisoryLock: held=%v err=%v", held, err)
	}
	if held, err := other.TryAdvisoryLock(ctx, key); err != nil || held {
		t.Fatalf("other session took a held key: held=%v err=%v", held, err)
	}

	released, err := db.AdvisoryUnlock(ctx, key)
	if err != nil || !released {
		t.Fatalf("AdvisoryUnlock: released=%v err=%v", released, err)
	}
	released, err = db.AdvisoryUnlock(ctx, key)
	if err != nil || released {
		t.Fatalf("AdvisoryUnlock of a key that is not held: released=%v err=%v, want false", released, err)
	}
	held, err = db.HoldsAdvisoryLock(ctx, key)
	if err != nil || held {
		t.Fatalf("HoldsAdvisoryLock after unlock: held=%v err=%v", held, err)
	}
	// One unlock was enough: the key is free for another session.
	locked, err = other.TryAdvisoryLock(ctx, key)
	if err != nil || !locked {
		t.Fatalf("other TryAdvisoryLock after one unlock: locked=%v err=%v", locked, err)
	}
	if released, err := other.AdvisoryUnlock(ctx, key); err != nil || !released {
		t.Fatalf("other AdvisoryUnlock: released=%v err=%v", released, err)
	}
}

// TestAdvisoryLockOwnershipCheckSeesALostLock pins the server-side ownership
// check: a key released on the server without the store knowing is reported
// as not held, also when another session holds it by then. The keys need
// both halves of the bigint, as hashed scheduler lease keys do.
func TestAdvisoryLockOwnershipCheckSeesALostLock(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  int64
	}{
		{"positive key", 0x1234_5678_9abc_def0},
		{"negative key", -0x1234_5678_9abc_def0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openLeaseConnTestPostgres(t, "metapi-store-lease-ownership", 2)
			other := openLeaseConnTestPostgres(t, "metapi-store-lease-ownership-other", 2)
			ctx := context.Background()
			key := tc.key

			locked, err := db.TryAdvisoryLock(ctx, key)
			if err != nil || !locked {
				t.Fatalf("TryAdvisoryLock: locked=%v err=%v", locked, err)
			}
			held, err := db.HoldsAdvisoryLock(ctx, key)
			if err != nil || !held {
				t.Fatalf("HoldsAdvisoryLock of a held key: held=%v err=%v", held, err)
			}
			if locked, err := other.TryAdvisoryLock(ctx, key); err != nil || locked {
				t.Fatalf("other session took a held key: locked=%v err=%v", locked, err)
			}

			// The lock is released on the server behind the store's back,
			// and another session takes it.
			db.lease.mu.Lock()
			_, err = db.lease.conn.ExecContext(ctx, "SELECT pg_advisory_unlock_all()")
			db.lease.mu.Unlock()
			if err != nil {
				t.Fatalf("release the lock on the server: %v", err)
			}
			if locked, err := other.TryAdvisoryLock(ctx, key); err != nil || !locked {
				t.Fatalf("other session takes the released key: locked=%v err=%v", locked, err)
			}

			held, err = db.HoldsAdvisoryLock(ctx, key)
			if err != nil || held {
				t.Fatalf("HoldsAdvisoryLock of a key another session holds: held=%v err=%v, want false", held, err)
			}
			if released, err := other.AdvisoryUnlock(ctx, key); err != nil || !released {
				t.Fatalf("other AdvisoryUnlock: released=%v err=%v", released, err)
			}
		})
	}
}

// TestAdvisoryLockAfterCloseIsTerminal pins that Close ends the lease
// connection for good: the advisory methods report an error instead of
// opening a new connection.
func TestAdvisoryLockAfterCloseIsTerminal(t *testing.T) {
	const applicationName = "metapi-store-lease-closed"
	db := openLeaseConnTestPostgres(t, applicationName, 2)
	observer := openLeaseConnTestPostgres(t, applicationName+"-observer", 1)
	ctx := context.Background()

	locked, err := db.TryAdvisoryLock(ctx, 5)
	if err != nil || !locked {
		t.Fatalf("TryAdvisoryLock: locked=%v err=%v", locked, err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	if _, err := db.TryAdvisoryLock(ctx, 6); err == nil {
		t.Fatal("TryAdvisoryLock after Close: err = nil, want an error")
	}
	if _, err := db.AdvisoryUnlock(ctx, 5); err == nil {
		t.Fatal("AdvisoryUnlock after Close: err = nil, want an error")
	}
	if _, err := db.HoldsAdvisoryLock(ctx, 5); err == nil {
		t.Fatal("HoldsAdvisoryLock after Close: err = nil, want an error")
	}
	if err := db.CheckLeaseConn(ctx); err == nil {
		t.Fatal("CheckLeaseConn after Close: err = nil, want an error")
	}
	var backends int
	if err := observer.QueryRow("SELECT count(*) FROM pg_stat_activity WHERE application_name = $1", applicationName).Scan(&backends); err != nil {
		t.Fatalf("count lease backends: %v", err)
	}
	if backends != 0 {
		t.Fatalf("%d lease backend(s) open after Close", backends)
	}
}

// TestLeaseSessionSurvived classifies statement failures: only a server
// error that rejected the one statement leaves the session usable. A FATAL
// or PANIC, or an error in a connection, resource, operator-intervention,
// system, configuration or internal class, means the session cannot be
// counted on any more. The verdict uses the non-localized severity; a server
// with German messages sends "FEHLER" where an English one sends "ERROR".
func TestLeaseSessionSurvived(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"server rejected the statement", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "42501"}, true},
		{"localized severity", &pgconn.PgError{Severity: "FEHLER", SeverityUnlocalized: "ERROR", Code: "42501"}, true},
		{"wrapped server rejection", fmt.Errorf("x: %w", &pgconn.PgError{Severity: "FEHLER", SeverityUnlocalized: "ERROR", Code: "42501"}), true},
		{"unique violation", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "23505"}, true},
		{"deadlock", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "40P01"}, true},
		{"unlocalized severity missing", &pgconn.PgError{Severity: "ERROR", Code: "42501"}, false},
		{"backend terminated", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P01"}, false},
		{"backend terminated, wrapped", fmt.Errorf("x: %w", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P01"}), false},
		{"backend terminated, localized severity", &pgconn.PgError{Severity: "FATALE", SeverityUnlocalized: "FATAL", Code: "57P01"}, false},
		{"backend terminated reported as ERROR", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "57P01"}, false},
		{"crash shutdown", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P02"}, false},
		{"cannot connect now", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P03"}, false},
		{"database dropped", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P04"}, false},
		{"idle session timeout", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P05"}, false},
		{"query cancelled", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "57014"}, false},
		{"connection failure", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "08006"}, false},
		{"connection exception reported as ERROR", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "08006"}, false},
		{"too many connections", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "53300"}, false},
		{"io error", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "58030"}, false},
		{"config file error", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "F000"}, false},
		{"internal error", &pgconn.PgError{Severity: "ERROR", SeverityUnlocalized: "ERROR", Code: "XX000"}, false},
		{"internal error, panic", &pgconn.PgError{Severity: "PANIC", SeverityUnlocalized: "PANIC", Code: "XX000"}, false},
		{"fatal severity on an ordinary code", &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "42501"}, false},
		{"transport failure", io.ErrUnexpectedEOF, false},
		{"deadline", context.DeadlineExceeded, false},
		{"cancellation", context.Canceled, false},
		{"plain error", errors.New("boom"), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := leaseSessionSurvived(tc.err); got != tc.want {
				t.Fatalf("leaseSessionSurvived(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
	if !leaseSessionSurvived(errors.Join(errors.New("outer"), &pgconn.PgError{Severity: "FEHLER", SeverityUnlocalized: "ERROR", Code: "42501"})) {
		t.Fatal("leaseSessionSurvived(joined server rejection) = false, want true")
	}
	if leaseSessionSurvived(errors.Join(errors.New("outer"), &pgconn.PgError{Severity: "FATAL", SeverityUnlocalized: "FATAL", Code: "57P01"})) {
		t.Fatal("leaseSessionSurvived(joined session-ending error) = true, want false")
	}
}
