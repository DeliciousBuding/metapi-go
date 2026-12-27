package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service/checkin"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestCheckinDueRetryHonorsKillSwitchAndEligibility(t *testing.T) {
	db := setupIntervalTestDB(t)
	config.SetRuntime(&config.RuntimeSettings{CheckinDisabled: true, CheckinCron: "0 8 * * *"})
	t.Cleanup(func() { config.SetRuntime(nil) })
	site := insertIntervalTestSite(t, db, "retry-select", "active")
	disabled := insertIntervalTestSite(t, db, "disabled", "disabled")
	var due int64
	for _, tc := range []struct {
		name    string
		site    int64
		enabled bool
		status  string
		delay   int64
	}{
		{"eligible", site, true, "active", -1}, {"future", site, true, "active", 600}, {"opt-out", site, false, "active", -1}, {"expired", site, true, "expired", -1}, {"site-disabled", disabled, true, "active", -1},
	} {
		id := insertIntervalTestAccount(t, db, tc.site, tc.name, tc.status, "", tc.enabled)
		if tc.name == "eligible" {
			due = id
		}
		state := store.CheckinState{AccountID: id, Payload: "{}", NextRetryAt: time.Now().Unix() + tc.delay}
		if err := store.SaveCheckinState(t.Context(), db, &state); err != nil {
			t.Fatal(err)
		}
	}
	s := NewCheckinScheduler(db, &config.Config{})
	calls := 0
	s.checkinAll = func(ctx context.Context, _ *config.Config, _ *store.DB, ids []int64, mode string) []checkin.CheckinAllResult {
		calls++
		if len(ids) != 1 || ids[0] != due || mode != "retry" || ctx.Err() != nil {
			t.Fatalf("selection %v %s", ids, mode)
		}
		return []checkin.CheckinAllResult{}
	}
	s.runDueRetries(t.Context())
	if calls != 0 {
		t.Fatal("ran while disabled")
	}
	config.UpdateRuntime(func(rt *config.RuntimeSettings) { rt.CheckinDisabled = false })
	s.runDueRetries(t.Context())
	if calls != 1 {
		t.Fatalf("got %d passes", calls)
	}
}
