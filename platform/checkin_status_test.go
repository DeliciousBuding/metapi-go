package platform

import (
	"encoding/json"
	"testing"
)

func TestCheckinHistoryPreservesUnknownAndRejectsMalformed(t *testing.T) {
	for _, fields := range []string{
		`"total_checkins":-1`, `"total_quota":1.1`, `"records":{}`, `"records":[{"checkin_date":"2026-02-30","quota_awarded":1}]`,
		`"records":[{"checkin_date":"2026-12-01","quota_awarded":1},{"checkin_date":"2026-12-01","quota_awarded":2}]`,
	} {
		var data map[string]any
		if err := json.Unmarshal([]byte(`{"stats":{"checked_in_today":false,`+fields+`}}`), &data); err != nil {
			t.Fatal(err)
		}
		if _, err := parseDailyStatus(data); err == nil {
			t.Fatalf("accepted malformed history %s", fields)
		}
	}
	stats, err := parseDailyStatus(map[string]any{"stats": map[string]any{"checked_in_today": false, "total_quota": float64(0)}})
	if err != nil || stats.TotalCheckins != nil || stats.Records != nil || stats.TotalQuota == nil || *stats.TotalQuota != 0 {
		t.Fatalf("missing vs zero: %+v %v", stats, err)
	}
}
