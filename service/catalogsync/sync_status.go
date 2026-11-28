package catalogsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/service/pricingcatalog"
)

// SettingsAutoSyncKey is the settings-table key for the automatic
// catalog sync toggle ("true"/"false"; missing = enabled).
const SettingsAutoSyncKey = "catalog_auto_sync_enabled"

// RecordStatus persists one source's sync outcome (success time / error /
// entry count). Successful outcomes clear the error column.
func (s *Store) RecordStatus(ctx context.Context, report pricingcatalog.SourceReport) error {
	if report.ID <= 0 {
		return nil // anonymous test sources are not persisted
	}
	now := time.Now().UTC()
	var lastSuccess, lastAttempt any
	if report.LastSuccess != nil {
		lastSuccess = report.LastSuccess.UTC().Format(time.RFC3339)
	}
	attemptedAt := report.AttemptedAt
	if attemptedAt.IsZero() {
		attemptedAt = now
	}
	lastAttempt = attemptedAt.UTC().Format(time.RFC3339)
	_, err := s.db.ExecContext(ctx, s.db.Rebind(
		`UPDATE catalog_sources SET last_success_at = ?, last_error = ?, last_count = ?, last_attempt_at = ? WHERE id = ?`),
		lastSuccess, report.LastError, report.ModelCount, lastAttempt, report.ID)
	if err != nil {
		return fmt.Errorf("catalogsync: record source status: %w", err)
	}
	return nil
}

// AutoSyncEnabled reads the settings toggle (missing key = enabled).
func (s *Store) AutoSyncEnabled(ctx context.Context) (bool, error) {
	var raw string
	err := s.db.GetContext(ctx, &raw, s.db.Rebind(`SELECT value FROM settings WHERE key = ?`), SettingsAutoSyncKey)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return true, nil
		}
		return false, fmt.Errorf("catalogsync: read auto-sync setting: %w", err)
	}
	return !strings.EqualFold(strings.TrimSpace(raw), "false"), nil
}

// SetAutoSyncEnabled writes the settings toggle (upsert).
func (s *Store) SetAutoSyncEnabled(ctx context.Context, enabled bool) error {
	value := "true"
	if !enabled {
		value = "false"
	}
	_, err := s.db.ExecContext(ctx, s.db.Rebind(
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`),
		SettingsAutoSyncKey, value)
	if err != nil {
		return fmt.Errorf("catalogsync: write auto-sync setting: %w", err)
	}
	return nil
}
