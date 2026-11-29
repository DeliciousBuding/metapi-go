package scheduler

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/store"
)

// TestRetentionScheduler_StopCancelsInFlightJobContext verifies the core of
// the shutdown-cancel fix: a per-job timeout derived from the scheduler's
// lifecycle ctx (exactly what runCleanup does) is cancelled when Stop is
// called. Before the fix, jobs derived from context.Background() which is
// never cancelled, so in-flight cleanups survived shutdown.
func TestRetentionScheduler_StopCancelsInFlightJobContext(t *testing.T) {
	cfg := testConfig()
	s := NewRetentionScheduler(nil, cfg, RetentionSchedulerOptions{
		Name:               "test-retention-cancel",
		Table:              "proxy_logs",
		DefaultIntervalMin: 30,
		RetentionDaysFn:    func(*config.Config) int { return 30 },
		IntervalMinFn:      func(*config.Config) int { return 30 },
		// Disabled so Start arms the lifecycle ctx but does not start the
		// tick runner — keeps the test free of DB/lease machinery.
		DisabledFn: func(*config.Config) (bool, string) { return true, "test" },
	})

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	if err := s.Start(rootCtx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if s.ctx == nil {
		t.Fatal("lifecycle ctx not captured after Start")
	}

	// Mirror runCleanup's derivation: context.WithTimeout(s.ctx, jobTimeout).
	jobCtx, jobCancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer jobCancel()
	if jobCtx.Err() != nil {
		t.Fatal("job ctx should be alive before Stop")
	}

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if s.ctx.Err() == nil {
		t.Fatal("lifecycle ctx must be cancelled by Stop")
	}
	if jobCtx.Err() == nil {
		t.Fatal("in-flight job ctx (derived from lifecycle ctx) must be cancelled by Stop")
	}
}

func TestOAuthRefreshScheduler_StopCancelsInFlightJobContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := openSettingsTestDB(t)
		_, id := seedProbeAccount(t, db, "refresh", "fixture")
		_, err := db.Exec(`UPDATE accounts SET oauth_provider='codex', extra_config=? WHERE id=?`, `{"oauth":{"refreshToken":"synthetic-refresh","tokenExpiresAt":1}}`, id)
		if err != nil {
			t.Fatal(err)
		}
		// Hold record ownership so the due account cannot reach the issuer. A
		// canceled scheduler must leave this wait before the normal lease timeout.
		lease, err := store.AcquireCredentialRefreshLease(context.Background(), db, "account", id)
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		s := NewOAuthRefreshScheduler(db, testConfig())
		s.runner.jitter = func(time.Duration) time.Duration { return 0 }
		if err := s.Start(context.Background()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond) // advance the immediate tick inside the bubble
		synctest.Wait()
		if !s.passInFlight {
			t.Fatal("refresh pass did not block on held ownership")
		}
		start := time.Now()
		if err := s.Stop(); err != nil {
			t.Fatal(err)
		}
		if s.passInFlight || time.Since(start) != 0 {
			t.Fatal("shutdown failed to cancel and drain the waiting refresh")
		}
	})
}

// TestCheckinScheduler_StopCancelsInFlightJobContext mirrors the assertion
// for the checkin scheduler, whose runCronJob / runIntervalPass /
// runStaleAccountCatchUp all derive from s.ctx. Uses cron mode with no DB so
// Start arms the lifecycle ctx + cron runner without firing a real pass.
func TestCheckinScheduler_StopCancelsInFlightJobContext(t *testing.T) {
	cfg := testConfig() // cron mode, valid CheckinCron
	s := NewCheckinScheduler(nil, cfg)

	rootCtx, rootCancel := context.WithCancel(context.Background())
	defer rootCancel()

	if err := s.Start(rootCtx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if s.ctx == nil {
		t.Fatal("lifecycle ctx not captured after Start")
	}

	jobCtx, jobCancel := context.WithTimeout(s.ctx, checkinJobTimeout)
	defer jobCancel()
	if jobCtx.Err() != nil {
		t.Fatal("job ctx should be alive before Stop")
	}

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if s.ctx.Err() == nil {
		t.Fatal("lifecycle ctx must be cancelled by Stop")
	}
	if jobCtx.Err() == nil {
		t.Fatal("in-flight checkin job ctx must be cancelled by Stop")
	}
}

// TestSchedulerJobContextFallsBackBeforeStart verifies the safe default: a
// scheduler that has not been Started still has s.ctx == context.Background()
// (from the constructor), so deriving a job ctx does not panic and is simply
// not cancellable by Stop — matching the pre-fix behavior for any code path
// that runs before Start completes.
func TestSchedulerJobContextFallsBackBeforeStart(t *testing.T) {
	cfg := testConfig()
	s := NewRetentionScheduler(nil, cfg, RetentionSchedulerOptions{
		Name:               "test-retention-fallback",
		Table:              "proxy_logs",
		DefaultIntervalMin: 30,
		RetentionDaysFn:    func(*config.Config) int { return 30 },
		IntervalMinFn:      func(*config.Config) int { return 30 },
		DisabledFn:         func(*config.Config) (bool, string) { return true, "test" },
	})
	if s.ctx == nil {
		t.Fatal("constructor must default s.ctx to context.Background()")
	}
	if s.ctx != context.Background() {
		t.Fatal("constructor default ctx must be context.Background()")
	}
	// Deriving a job timeout from the default ctx must not panic.
	jobCtx, cancel := context.WithTimeout(s.ctx, time.Second)
	defer cancel()
	if jobCtx.Err() != nil {
		t.Fatal("job ctx derived from default ctx should be alive")
	}
}

// Occupy SQLite's single connection after Start. Each actual scheduled job
// must abandon its pending database operation while that connection is held.
func TestStopInterruptsBlockedStatsJobs(t *testing.T) {
	for _, name := range []string{"balance", "log-cleanup", "legacy"} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db := openBalanceTestDB(t)
				cfg := testConfig()
				cfg.ProxyLogRetentionDays = 1
				config.SetRuntime(&config.RuntimeSettings{BalanceRefreshCron: "0 0 0 * * *", LogCleanupUsageLogsEnabled: true, LogCleanupRetentionDays: 1})
				t.Cleanup(func() { config.SetRuntime(nil) })
				var job func()
				var stop func() error
				switch name {
				case "balance":
					s := NewBalanceScheduler(db, cfg)
					if err := s.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
					job = s.cronRunner.cron.Entries()[0].Job.Run
					stop = s.Stop
				case "log-cleanup":
					cfg.LogCleanupConfigured = true
					s := NewLogCleanupScheduler(db, cfg)
					if err := s.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
					job = s.cronRunner.cron.Entries()[0].Job.Run
					stop = s.Stop
				case "legacy":
					cfg.LogCleanupConfigured = false
					s := NewProxyLogRetentionScheduler(db, cfg)
					s.runner.jitter = func(time.Duration) time.Duration { return time.Hour }
					if err := s.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
					job = s.runCleanup
					stop = s.Stop
				}
				defer stop()
				conn, err := db.Conn(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				before := db.Stats().WaitCount
				done := make(chan struct{})
				go func() { defer close(done); job() }()
				synctest.Wait()
				if db.Stats().WaitCount <= before {
					t.Fatal("job did not reach the database")
				}
				if err := stop(); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				select {
				case <-done:
				default:
					t.Fatal("job still waiting for the connection after Stop")
				}
			})
		})
	}
}
