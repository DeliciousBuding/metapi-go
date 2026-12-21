package store

import (
	"context"
	"os"
	"testing"
	"time"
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
	var pid int
	err = observer.QueryRow(`SELECT l.pid FROM pg_locks l
		JOIN pg_stat_activity a ON a.pid = l.pid
		WHERE l.locktype = 'advisory' AND l.granted AND a.application_name = $1
		LIMIT 1`, applicationName).Scan(&pid)
	if err != nil {
		t.Fatalf("find the lease backend: %v", err)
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
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("lease backend %d is still running", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if _, err := db.AdvisoryUnlock(ctx, 1); err == nil {
		t.Fatal("AdvisoryUnlock on the ended connection: err = nil, want an error")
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
