package scheduler

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service/balance"
	"github.com/deliciousbuding/metapi-go/store"
)

// BalanceScheduler periodically refreshes account balances.
type BalanceScheduler struct {
	db         *store.DB
	cfg        *config.Config
	cronRunner *cronRunner
	parent     context.Context
}

// NewBalanceScheduler creates a new balance refresh scheduler.
func NewBalanceScheduler(db *store.DB, cfg *config.Config) *BalanceScheduler {
	return &BalanceScheduler{db: db, cfg: cfg, parent: context.Background()}
}

// Name returns "balance-refresh".
func (s *BalanceScheduler) Name() string { return "balance-refresh" }

// Start begins periodic balance refresh. Loads the cron expression from DB
// settings or falls back to config default. Honors the global kill switch
// (env BALANCE_REFRESH_ENABLED / runtime setting balanceRefreshEnabled,
// issue #1027): when disabled, no cron job is scheduled at all.
func (s *BalanceScheduler) Start(ctx context.Context) error {
	s.parent = ctx
	rt := config.Runtime()
	enabled := resolveBooleanSetting(s.db, "balance_refresh_enabled", !rt.BalanceRefreshDisabled)
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshDisabled = !enabled })
	if !enabled {
		slog.Info("balance scheduler disabled (balanceRefreshEnabled=false)")
		return nil
	}

	activeCron := resolveCronSetting(s.db, "balance_refresh_cron", rt.BalanceRefreshCron)
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshCron = activeCron })

	var err error
	s.cronRunner, err = startContextCron(s.parent, activeCron, s.runJob)
	if err != nil {
		slog.Error("balance: failed to add cron job", "error", err, "cron", activeCron)
		return err
	}

	slog.Info("balance scheduler started", "cron", activeCron)
	return nil
}

// Stop halts the balance refresh scheduler.
func (s *BalanceScheduler) Stop() error {
	if s.cronRunner != nil {
		s.cronRunner.stop()
		s.cronRunner = nil
	}
	return nil
}

// UpdateCron updates the cron expression at runtime.
func (s *BalanceScheduler) UpdateCron(cronExpr string) error {
	if !ValidateCronExpr(cronExpr) {
		return fmt.Errorf("invalid cron expression: %s", cronExpr)
	}
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshCron = cronExpr })
	if s.cronRunner != nil {
		s.cronRunner.stop()
	}
	var err error
	s.cronRunner, err = startContextCron(s.parent, cronExpr, s.runJob)
	if err != nil {
		return err
	}
	slog.Info("balance scheduler updated", "cron", cronExpr)
	return nil
}

// SetEnabled hot-toggles the global balance-refresh switch (#1027).
// Disabling stops the running cron job entirely; enabling (re)resolves the
// cron from DB settings (same contract as Start) and schedules it. Callers
// serialize this against other scheduler updates via app.updateMu.
func (s *BalanceScheduler) SetEnabled(enabled bool) error {
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshDisabled = !enabled })
	if !enabled {
		if s.cronRunner != nil {
			s.cronRunner.stop()
			s.cronRunner = nil
		}
		slog.Info("balance scheduler disabled (balanceRefreshEnabled=false)")
		return nil
	}
	activeCron := resolveCronSetting(s.db, "balance_refresh_cron", config.Runtime().BalanceRefreshCron)
	config.UpdateRuntime(func(r *config.RuntimeSettings) { r.BalanceRefreshCron = activeCron })
	if s.cronRunner != nil {
		s.cronRunner.stop()
	}
	var err error
	s.cronRunner, err = startContextCron(s.parent, activeCron, s.runJob)
	if err != nil {
		return err
	}
	slog.Info("balance scheduler enabled", "cron", activeCron)
	return nil
}

func (s *BalanceScheduler) runJob(ctx context.Context) {
	slog.Info("balance: refreshing all balances")
	dbw := s.db
	if dbw == nil {
		slog.Error("balance: database not available")
		return
	}
	jobCtx, cancel := context.WithTimeout(ctx, balanceJobTimeout)
	defer cancel()
	runWithSchedulerLease(jobCtx, dbw, s.Name(), func(passCtx context.Context) {
		s.runJobLocked(passCtx, dbw)
	})
}

func (s *BalanceScheduler) runJobLocked(ctx context.Context, dbw *store.DB) {
	// Refresh all balances.
	results := balance.RefreshAllBalancesContext(ctx, s.cfg, dbw)
	slog.Info("balance: refresh complete", "accounts", len(results))
}
