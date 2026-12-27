package platform

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// CheckinStats is a read-only snapshot of the upstream wallet. Missing totals
// and absent histories must never be reported as zero or missed days.
type CheckinStats struct {
	CheckedToday  bool            `json:"checkedToday"`
	TotalCheckins *int64          `json:"totalCheckins"`
	TotalQuota    *int64          `json:"totalQuota"`
	Records       []CheckinRecord `json:"records"`
}

type CheckinRecord struct {
	Date  string `json:"date"`
	Quota int64  `json:"quota"`
}

func CheckinProtocol(name, token string) string {
	switch NormalizePlatformAlias(name) {
	case "anyrouter":
		return "new-api"
	case "new-api":
		if isNewAPIPAT(token) {
			return "new-api"
		}
		return "legacy"
	case "one-api", "one-hub", "veloera":
		return "legacy"
	default:
		return "none"
	}
}

// ReadCheckinStatus never submits a claim or performs a password login.
func (n *NewApiAdapter) ReadCheckinStatus(ctx context.Context, baseURL, token string, userID *int, proxy *ProxyConfig) (*CheckinStats, error) {
	baseURL = normalizePlatformBaseURL(baseURL)
	_, headers, _, err := n.dashboardProfile(ctx, baseURL, token, userID, proxy)
	if err != nil {
		return nil, err
	}
	return readDailyStatus(ctx, baseURL+"/api/user/checkin", headers, proxy)
}

var ErrCheckinReadDenied = errors.New("check-in read forbidden; check wallet:read")

const CheckinWriteDenied = "check-in denied by site; check wallet:write"

func readDailyStatus(ctx context.Context, endpoint string, headers map[string]string, proxy *ProxyConfig) (*CheckinStats, error) {
	answer, err := fetchNewAPIV1SessionJSON(ctx, endpoint, http.MethodGet, nil, headers, proxy)
	if err != nil {
		if answer.Status == http.StatusForbidden {
			return nil, ErrCheckinReadDenied
		}
		if answer.Status == http.StatusUnauthorized {
			return nil, errors.New("dashboard authentication required (HTTP 401)")
		}
		if IsUnsupportedCheckinMessage(extractResponseMessage(answer.Parsed)) {
			return nil, errors.New(DefaultCheckinUnsupportedMessage)
		}
		if ClassifyUpstreamError(answer.Status, "") == ClassTransient {
			return nil, fmt.Errorf("check-in status temporarily unavailable (%w)", err)
		}
		if answer.Status == 0 {
			return nil, errors.New("check-in status network error")
		}
		return nil, fmt.Errorf("could not read check-in status (%w)", err)
	}
	return parseDailyStatus(successfulData(answer.Parsed))
}

func parseDailyStatus(data map[string]any) (*CheckinStats, error) {
	if _, present := data["enabled"]; present {
		enabled, ok := getBool(data, "enabled")
		if !ok {
			return nil, errors.New("invalid check-in status: expected boolean enabled")
		}
		if !enabled {
			return nil, errors.New("check-in feature is not enabled")
		}
	}
	stats, _ := getMap(data, "stats")
	checked, ok := getBool(stats, "checked_in_today")
	if !ok {
		return nil, errors.New("invalid check-in status: missing boolean checked_in_today")
	}
	result := &CheckinStats{CheckedToday: checked}
	for field, dest := range map[string]**int64{"total_checkins": &result.TotalCheckins, "total_quota": &result.TotalQuota} {
		if _, exists := stats[field]; !exists {
			continue
		}
		val, ok := quotaInteger(stats, field)
		if !ok {
			return nil, fmt.Errorf("invalid check-in %s", field)
		}
		*dest = &val
	}
	if raw, present := stats["records"]; present && raw != nil {
		list, ok := raw.([]any)
		if !ok || len(list) > 31 {
			return nil, errors.New("invalid monthly check-in records")
		}
		result.Records = make([]CheckinRecord, 0, len(list))
		dates := make(map[string]bool)
		for _, v := range list {
			row, _ := v.(map[string]any)
			date, _ := getString(row, "checkin_date")
			quota, valid := quotaInteger(row, "quota_awarded")
			if _, err := time.Parse(time.DateOnly, date); err != nil || !valid || dates[date] || len(result.Records) > 0 && !strings.HasPrefix(date, result.Records[0].Date[:7]) {
				return nil, errors.New("invalid daily check-in record")
			}
			dates[date] = true
			result.Records = append(result.Records, CheckinRecord{Date: date, Quota: quota})
		}
	}
	return result, nil
}

func quotaInteger(data map[string]any, key string) (int64, bool) {
	v, ok := getFloat(data, key)
	return int64(v), ok && v >= 0 && v < 1<<53 && float64(int64(v)) == v
}
