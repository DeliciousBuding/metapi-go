package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/store"
)

// openBalanceTestDB opens a fresh in-memory SQLite DB with AutoMigrate.
func openBalanceTestDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(store.DialectSQLite, ":memory:", false)
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.AutoMigrate(db); err != nil {
		t.Fatalf("auto-migrate: %v", err)
	}
	return db
}

// TestBalanceScheduler_runJobLocked_EmptyDB verifies that runJobLocked
// completes without error on a fresh DB with no active accounts.
// RefreshAllBalances queries for active accounts; an empty result set means
// no HTTP calls are made, so the method returns a nil/empty slice and logs
// the completion line.
func TestBalanceScheduler_runJobLocked_EmptyDB(t *testing.T) {
	ResetLeasePressureForTest()
	db := openBalanceTestDB(t)
	cfg := testConfig()
	s := NewBalanceScheduler(db, cfg)

	// Direct call to runJobLocked — no lease acquisition, no cron wrapper.
	// On an empty DB, RefreshAllBalances returns nil/empty and the method
	// completes without panic.
	s.runJobLocked(t.Context(), db)
}

// TestBalanceScheduler_runJob_WithDB exercises the full runJob flow:
// context creation, lease acquisition, and runJobLocked.
// On an empty DB, no HTTP calls are made and the lease is released cleanly.
func TestBalanceScheduler_runJob_WithDB(t *testing.T) {
	ResetLeasePressureForTest()
	db := openBalanceTestDB(t)

	cfg := testConfig()
	s := NewBalanceScheduler(db, cfg)

	// runJob acquires a local lease
	// (SQLite uses process-local exclusion), then calls runJobLocked.
	s.runJob(t.Context())
}

// TestBalanceScheduler_runJob_NilDB verifies that runJob handles a nil DB
// gracefully (logs "database not available" and returns without panic).
func TestBalanceScheduler_runJob_NilDB(t *testing.T) {
	ResetLeasePressureForTest()

	cfg := testConfig()
	s := NewBalanceScheduler(nil, cfg)

	// Should not panic with a nil database.
	s.runJob(t.Context())
}

// TestBalanceScheduler_StartStop_Lifecycle verifies the cron-job wrapper:
// Start registers a cron job and begins the runner; Stop halts it.
// The cron expression is short enough that no tick fires during the test.
func TestBalanceScheduler_StartStop_Lifecycle(t *testing.T) {
	cfg := testConfig()
	// Midnight daily — won't fire during the test.
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshCron = "0 0 0 * * *" })
	s := NewBalanceScheduler(nil, cfg)

	if err := s.Start(context.Background()); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	time.Sleep(50 * time.Millisecond)

	if err := s.Stop(); err != nil {
		t.Errorf("Stop failed: %v", err)
	}
	// Idempotent Stop.
	if err := s.Stop(); err != nil {
		t.Errorf("second Stop failed: %v", err)
	}
}

// TestBalanceScheduler_UpdateCron_InvalidAndValid exercises the UpdateCron
// path. An invalid expression must return an error; a valid expression must
// update the runtime BalanceRefreshCron snapshot and restart the cron runner without error.
func TestBalanceScheduler_UpdateCron_InvalidAndValid(t *testing.T) {
	config.SetRuntime(&config.RuntimeSettings{BalanceRefreshCron: "0 0 0 * * *"})
	t.Cleanup(func() { config.SetRuntime(nil) })
	s := NewBalanceScheduler(nil, &config.Config{})

	if err := s.UpdateCron("not-a-cron"); err == nil {
		t.Error("expected error for invalid cron expression")
	}

	valid := "30 0 */2 * * *"
	if err := s.UpdateCron(valid); err != nil {
		t.Errorf("UpdateCron with valid expression failed: %v", err)
	}
	if config.Runtime().BalanceRefreshCron != valid {
		t.Errorf("config.Runtime().BalanceRefreshCron = %q, want %q", config.Runtime().BalanceRefreshCron, valid)
	}

	// Clean up the started cron runner.
	if err := s.Stop(); err != nil {
		t.Errorf("Stop after UpdateCron failed: %v", err)
	}
}
