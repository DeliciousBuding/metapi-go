package scheduler

import (
	"time"

	"github.com/deliciousbuding/metapi-go/config"
)

func shouldCatchUpCheckin(now time.Time, spec string, ranToday bool, enabledAccounts int) bool {
	if ranToday || enabledAccounts == 0 || spec == "" {
		return false
	}
	sch, err := config.ParseSchedule(spec)
	if err != nil {
		return false
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	// Next is exclusive. Include midnight, but leave an exact match to cron.
	next := sch.Next(startOfDay.Add(-time.Second))
	return !next.IsZero() && next.Before(now)
}
