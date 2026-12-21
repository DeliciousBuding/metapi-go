package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service/daily"
	notifypkg "github.com/deliciousbuding/metapi-go/service/notify"
	"github.com/deliciousbuding/metapi-go/store"
)

const dailySummaryDefaultCron = "58 23 * * *"

// DailySummaryScheduler sends a daily summary notification at 23:58 daily.
type DailySummaryScheduler struct {
	db         *store.DB
	cronRunner *cronRunner
}

// NewDailySummaryScheduler creates a new daily summary scheduler.
func NewDailySummaryScheduler(db *store.DB) *DailySummaryScheduler {
	return &DailySummaryScheduler{db: db}
}

func (s *DailySummaryScheduler) Name() string { return "daily-summary" }

func (s *DailySummaryScheduler) Start(ctx context.Context) error {
	activeCron := resolveCronSetting(s.db, "daily_summary_cron", dailySummaryDefaultCron)
	s.cronRunner = newCronRunner()
	_, err := s.cronRunner.addJob(activeCron, s.runJob)
	if err != nil {
		slog.Error("daily-summary: failed to add cron job", "error", err)
		return err
	}
	s.cronRunner.start()
	slog.Info("daily-summary scheduler started", "cron", activeCron)
	return nil
}

func (s *DailySummaryScheduler) Stop() error {
	if s.cronRunner != nil {
		s.cronRunner.stop()
		s.cronRunner = nil
	}
	return nil
}

func (s *DailySummaryScheduler) runJob() {
	slog.Info("daily-summary: collecting metrics")
	dbw := s.db
	if dbw == nil {
		slog.Error("daily-summary: database not available")
		return
	}
	jobCtx, cancel := context.WithTimeout(context.Background(), dailySummaryJobTimeout)
	defer cancel()
	runWithSchedulerLease(jobCtx, dbw, s.Name(), func(passCtx context.Context) {
		s.runJobLocked(passCtx, dbw)
	})
}

func (s *DailySummaryScheduler) runJobLocked(ctx context.Context, dbw *store.DB) {
	now := time.Now()
	metrics, err := daily.CollectDailySummaryMetrics(dbw, now)
	if err != nil {
		slog.Error("daily-summary: failed to collect metrics", "error", err)
		return
	}

	title, message := daily.BuildDailySummaryNotification(metrics)
	if ctx.Err() != nil {
		return
	}

	_, err = notifypkg.SendNotification(config.RuntimeSafe(), title, message, string(notifypkg.LevelInfo),
		&notifypkg.SendNotificationOptions{
			BypassThrottle: true,
			RequireChannel: true,
			ThrowOnFailure: true,
		},
	)
	if err != nil {
		slog.Error("daily-summary: notification failed", "error", err)
		return
	}
	slog.Info("daily-summary: sent", "title", title)
}
