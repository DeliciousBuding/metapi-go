package backup

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

// TablesFormatVersion identifies the native portable tables envelope.
const TablesFormatVersion = "1.0"

func BuildPayload(db *store.DB, exportType string) (map[string]any, error) {
	return BuildPayloadContext(context.Background(), db, exportType)
}

// BuildPayloadContext releases the snapshot if the scheduled export loses its lease.
func BuildPayloadContext(ctx context.Context, db *store.DB, exportType string) (map[string]any, error) {
	exportType, tables, err := TablesForExportType(exportType)
	if err != nil {
		return nil, err
	}
	// Credential rotation and its durable journal must be exported from the
	// same snapshot. PostgreSQL's default READ COMMITTED is not sufficient
	// across table queries; SQLite's read transaction pins its first snapshot.
	options := &sql.TxOptions{ReadOnly: true}
	if db.DriverName() == "pgx" {
		options.Isolation = sql.LevelRepeatableRead
	}
	tx, err := db.BeginTxx(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("export failed: unable to begin snapshot: %w", err)
	}
	defer tx.Rollback()

	result := map[string]any{}
	warnings := map[string]int{}
	estimatedPayloadBytes := int64(512)
	for _, table := range tables {
		if err := addEstimatedPayloadBytes(&estimatedPayloadBytes, int64(len(table)+16)); err != nil {
			return nil, err
		}
		rows, tableWarnings, err := queryTableAsJSON(ctx, tx, table, &estimatedPayloadBytes)
		if err != nil {
			return nil, fmt.Errorf("export failed: unable to read table %s: %w", table, err)
		}
		for column, count := range tableWarnings {
			warnings[table+"."+column] += count
		}
		result[table] = rows
	}

	metadata := map[string]any{
		"excluded_rows":   "User-owned downstream Keys, quota usage, files/video tasks and user-attributed request/attempt records are local-only; use a consistent full database snapshot to preserve users and their ownership.",
		"exported_at":     time.Now().UTC().Format(time.RFC3339Nano),
		"version":         TablesFormatVersion,
		"excluded_tables": excludedTablesFor(exportType, tables),
	}
	if len(warnings) > 0 {
		// Oversized cells (historically events.message written before the
		// length cap) are truncated instead of failing the whole backup: one
		// poisoned row must not break every scheduled export.
		metadata["warnings"] = warnings
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("export failed: unable to finish snapshot: %w", err)
	}
	return map[string]any{
		"metadata": metadata,
		"type":     exportType,
		"tables":   result,
	}, nil
}

func queryTableAsJSON(ctx context.Context, db rowQueryer, table string, estimatedPayloadBytes *int64) ([]map[string]any, map[string]int, error) {
	if !IsKnownTable(table) {
		return nil, nil, fmt.Errorf("unknown table: %s", table)
	}

	query := fmt.Sprintf("SELECT * FROM %s", quoteIdentifier(table))
	switch table {
	case "downstream_api_keys":
		query += " WHERE key_owner_type = 'system' AND owner_user_id IS NULL"
	case "gateway_requests", "proxy_logs":
		query += " WHERE owner_user_id IS NULL AND user_group_id IS NULL"
	case "downstream_quota_usage":
		query += " WHERE NOT EXISTS (SELECT 1 FROM downstream_api_keys k WHERE k.id = key_id AND (k.key_owner_type = 'user' OR k.owner_user_id IS NOT NULL))"
	}
	rows, err := db.QueryxContext(ctx, query)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var result []map[string]any
	warnings := map[string]int{}
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if MaxExportRowsPerTable > 0 && len(result) >= MaxExportRowsPerTable {
			return nil, nil, ExportLimitError{
				message: fmt.Sprintf("table %s exceeds max export rows of %d", table, MaxExportRowsPerTable),
			}
		}
		row := make(map[string]any)
		if err := rows.MapScan(row); err != nil {
			return nil, nil, err
		}
		if IsLocalUserResource(table, row) {
			continue
		}
		for k, v := range row {
			if b, ok := v.([]byte); ok {
				v = string(b)
			}
			if truncated, ok := truncateExportCell(v); ok {
				row[k] = truncated
				warnings[k]++
				continue
			}
			row[k] = v
		}
		if estimatedPayloadBytes != nil {
			if err := addEstimatedPayloadBytes(estimatedPayloadBytes, estimateJSONRowBytes(row)+1); err != nil {
				return nil, nil, err
			}
		}
		result = append(result, row)
	}
	if result == nil {
		result = []map[string]any{}
	}
	return result, warnings, rows.Err()
}

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}
