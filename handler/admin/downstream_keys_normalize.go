package admin

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/service"
)

func normalizeRange(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "24h", "7d", "all":
		return v
	default:
		return "24h"
	}
}

func normalizeStatus(v string) string {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "enabled", "disabled":
		return v
	default:
		return "all"
	}
}

func normalizeGroupNameInput(input *string) *string {
	if input == nil {
		return nil
	}
	v := strings.TrimSpace(*input)
	if v == "" {
		return nil
	}
	if len(v) > 64 {
		v = v[:64]
	}
	return &v
}

func normalizeTagsInput(input []string) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(input))
	for _, raw := range input {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if len(v) > 32 {
			v = v[:32]
		}
		lower := strings.ToLower(v)
		if seen[lower] {
			continue
		}
		seen[lower] = true
		result = append(result, v)
		if len(result) >= 20 {
			break
		}
	}
	return result
}

// normalizeDownstreamProxyURL trims proxyUrl for create/update.
// Empty / whitespace / null -> nil (inherit site/account/system proxy).
// Non-empty values share the same scheme/host validation as sites and
// accounts, so a key cannot store an egress target the transport cannot dial.
func normalizeDownstreamProxyURL(input *string) (*string, string) {
	if input == nil {
		return nil, ""
	}
	v := strings.TrimSpace(*input)
	if v == "" {
		return nil, ""
	}
	if err := service.ValidateProxyURL(v); err != nil {
		return nil, invalidProxyURLMessage
	}
	return &v, ""
}

// normalizeIPListPtr trims an IP allowlist/blocklist TEXT input. Returns nil
// for nil/empty/whitespace (NULL = unrestricted). Malformed persisted lists deny access.
func normalizeIPListPtr(input *string) *string {
	if input == nil {
		return nil
	}
	v := strings.TrimSpace(*input)
	if v == "" {
		return nil
	}
	return &v
}

func normalizeExpiresAt(input *string) *string {
	if input == nil {
		return nil
	}
	v := strings.TrimSpace(*input)
	if v == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		// Try other common formats.
		t, err = time.Parse("2006-01-02T15:04:05Z", v)
		if err != nil {
			t, err = time.Parse("2006-01-02T15:04:05.000Z", v)
			if err != nil {
				// If we can't parse it, keep the original string.
				// TS throws an error; we are lenient and just store the trimmed value.
				return &v
			}
		}
	}
	iso := t.UTC().Format(time.RFC3339)
	return &iso
}

// Numeric strings are part of the admin API. Null, blank strings and finite
// nonpositive values clear a limit; a malformed value must never clear one.
// Count limits use PostgreSQL INTEGER, also on SQLite for portable backups.
type quotaLimit[T int64 | float64] struct{ value *T }

func (q *quotaLimit[T]) UnmarshalJSON(raw []byte) error {
	var input any
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	return q.set(input)
}

func (q *quotaLimit[T]) set(input any) error {
	q.value = nil
	var number float64
	switch v := input.(type) {
	case nil:
		return nil
	case float64:
		number = v
	case string:
		text := strings.TrimSpace(v)
		if text == "" {
			return nil
		}
		parsed, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return errors.New("invalid quota number")
		}
		number = parsed
	default:
		return errors.New("invalid quota number")
	}
	if number <= 0 {
		return nil
	}
	var value T
	if _, isCount := any(value).(int64); isCount && (number > math.MaxInt32 || number != math.Trunc(number)) {
		return errors.New("quota count must be a positive int32")
	}
	value = T(number)
	q.value = &value
	return nil
}

type downstreamQuotaFields struct {
	MaxCost     quotaLimit[float64] `json:"maxCost"`
	MaxRequests quotaLimit[int64]   `json:"maxRequests"`
	MaxRPM      quotaLimit[int64]   `json:"maxRpm"`
	MaxTPM      quotaLimit[int64]   `json:"maxTpm"`
}
