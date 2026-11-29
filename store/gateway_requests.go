package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// GatewayRequest records one gateway-observed HTTP request or WebSocket turn.
// ExternalRequestID is untrusted client correlation, never its identity.
type GatewayRequest struct {
	OwnerUserID          *int64  `db:"owner_user_id" json:"ownerUserId"`
	UserGroupID          *int64  `db:"user_group_id" json:"userGroupId"`
	ID                   string  `db:"id" json:"id"`
	ExternalRequestID    *string `db:"external_request_id" json:"externalRequestId"`
	DownstreamPath       *string `db:"downstream_path" json:"downstreamPath"`
	Transport            string  `db:"transport" json:"transport"`
	ModelRequested       *string `db:"model_requested" json:"modelRequested"`
	DownstreamAPIKeyID   *int64  `db:"downstream_api_key_id" json:"downstreamApiKeyId"`
	TerminalStatus       string  `db:"terminal_status" json:"terminalStatus"`
	AttemptCount         int     `db:"attempt_count" json:"attemptCount"`
	ReasonCode           *string `db:"reason_code" json:"reasonCode"`
	HTTPStatus           *int    `db:"http_status" json:"httpStatus"`
	OutputStarted        bool    `db:"output_started" json:"outputStarted"`
	FirstByteLatencyMs   *int64  `db:"first_byte_latency_ms" json:"firstByteLatencyMs"`
	FirstOutputLatencyMs *int64  `db:"first_output_latency_ms" json:"firstOutputLatencyMs"`
	LatencyMs            int64   `db:"latency_ms" json:"latencyMs"`
	StartedAt            string  `db:"started_at" json:"startedAt"`
	EndedAt              string  `db:"ended_at" json:"endedAt"`
}

func buildGatewayRequestsDDL(d string) string {
	boolType := "INTEGER"
	if isPG(d) {
		boolType = "BOOLEAN"
	}
	return `CREATE TABLE IF NOT EXISTS gateway_requests (
		id TEXT PRIMARY KEY NOT NULL,
		owner_user_id BIGINT,
		user_group_id BIGINT,
		external_request_id TEXT,
		downstream_path TEXT,
		transport TEXT NOT NULL CHECK (transport IN ('http','websocket')),
		model_requested TEXT,
		downstream_api_key_id INTEGER,
		terminal_status TEXT NOT NULL CHECK (terminal_status IN ('completed','upstream_failed','output_interrupted','client_cancelled','rejected_no_route','rejected_policy','gateway_failed')),
		attempt_count INTEGER NOT NULL CHECK (attempt_count >= 0),
		reason_code TEXT,
		http_status INTEGER,
		output_started ` + boolType + ` NOT NULL,
		first_byte_latency_ms BIGINT,
		first_output_latency_ms BIGINT,
		latency_ms BIGINT NOT NULL,
		started_at TEXT NOT NULL,
		ended_at TEXT NOT NULL
	)`
}

// InsertGatewayRequest persists a terminal observation once. Repeated completion
// calls must not overwrite the first outcome, including after cancellation.
func InsertGatewayRequest(ctx context.Context, db *DB, entry GatewayRequest) error {
	return InsertGatewayRequests(ctx, db, []GatewayRequest{entry})
}

// InsertGatewayRequests shares validation and wire layout with the single-row
// path. The bounded log writer uses one INSERT per batch in either dialect.
func InsertGatewayRequests(ctx context.Context, db *DB, entries []GatewayRequest) error {
	if len(entries) == 0 {
		return nil
	}
	args := make([]any, 0, len(entries)*16)
	values := make([]string, 0, len(entries))
	for _, entry := range entries {
		row, err := gatewayRequestArgs(entry)
		if err != nil {
			return err
		}
		values = append(values, "(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
		args = append(args, row...)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO gateway_requests
		(id,external_request_id,downstream_path,transport,model_requested,downstream_api_key_id,
		terminal_status,attempt_count,reason_code,http_status,output_started,first_byte_latency_ms,first_output_latency_ms,
		latency_ms,started_at,ended_at,owner_user_id,user_group_id) VALUES `+strings.Join(values, ",")+` ON CONFLICT (id) DO NOTHING`, args...)
	return err
}

func gatewayRequestArgs(entry GatewayRequest) ([]any, error) {
	if strings.TrimSpace(entry.ID) == "" {
		return nil, fmt.Errorf("store: gateway request ID is required")
	}
	if entry.AttemptCount < 0 {
		return nil, fmt.Errorf("store: gateway request attempt count must not be negative")
	}
	started, err := time.Parse(time.RFC3339Nano, entry.StartedAt)
	if err != nil {
		return nil, fmt.Errorf("store: invalid gateway request start: %w", err)
	}
	ended, err := time.Parse(time.RFC3339Nano, entry.EndedAt)
	if err != nil {
		return nil, fmt.Errorf("store: invalid gateway request end: %w", err)
	}
	entry.StartedAt = started.UTC().Format(GatewayRequestTimeLayout)
	entry.EndedAt = ended.UTC().Format(GatewayRequestTimeLayout)
	return []any{entry.ID, entry.ExternalRequestID, entry.DownstreamPath, entry.Transport, entry.ModelRequested,
		entry.DownstreamAPIKeyID, entry.TerminalStatus, entry.AttemptCount, entry.ReasonCode, entry.HTTPStatus, entry.OutputStarted,
		entry.FirstByteLatencyMs, entry.FirstOutputLatencyMs, entry.LatencyMs, entry.StartedAt, entry.EndedAt, entry.OwnerUserID, entry.UserGroupID}, nil
}

// GatewayRequestTimeLayout keeps TEXT timestamps chronologically sortable at
// fractional-second boundaries and across client time-zone offsets.
const GatewayRequestTimeLayout = "2006-01-02T15:04:05.000000000Z"

// PruneProxyRequestLogs shares the usage-log retention window. The return count
// includes only committed deletes, including when a later batch fails.
func PruneProxyRequestLogs(db *DB, cutoff string) (int64, error) {
	return PruneProxyRequestLogsContext(context.Background(), db, cutoff)
}

const pruneIDPage = 400
const pruneLinkedAttemptLimit = 4000

// PruneProxyRequestLogsContext keeps each write transaction at most 4,400 rows,
// even if a single expired request owns many thousands of attempts.
func PruneProxyRequestLogsContext(ctx context.Context, db *DB, cutoff string) (int64, error) {
	parsed, err := time.Parse(time.RFC3339Nano, cutoff)
	if err != nil {
		return 0, err
	}
	requestCutoff := parsed.UTC().Format(GatewayRequestTimeLayout)
	var highID int64
	if err := db.GetContext(ctx, &highID, `SELECT COALESCE(MAX(id),0) FROM proxy_logs`); err != nil {
		return 0, err
	}
	// Bound the pass even when writers keep backfilling expired requests. The
	// next scheduled pass handles later arrivals behind either cursor.
	var remaining int64
	if err := db.GetContext(ctx, &remaining, `SELECT COUNT(*) FROM gateway_requests WHERE ended_at < ?`, requestCutoff); err != nil {
		return 0, err
	}
	var deleted int64
	var endedAt, lastID string
	for first := true; remaining > 0; first = false {
		query := `SELECT id,ended_at FROM gateway_requests WHERE ended_at < ?`
		args := []any{requestCutoff}
		if !first {
			query += ` AND (ended_at,id) > (?,?)`
			args = append(args, endedAt, lastID)
		}
		var page []struct {
			ID      string
			EndedAt string `db:"ended_at"`
		}
		err := db.SelectContext(ctx, &page, query+` ORDER BY ended_at,id LIMIT ?`, append(args, min(remaining, pruneIDPage))...)
		if err != nil {
			return deleted, err
		}
		if len(page) == 0 {
			break
		}
		ids := make([]string, len(page))
		for i, row := range page {
			ids[i] = row.ID
		}
		for {
			n, full, err := pruneRequestBatch(ctx, db, ids, requestCutoff, highID)
			deleted += n
			if err != nil {
				return deleted, err
			}
			if !full {
				break
			}
		}
		last := page[len(page)-1]
		endedAt, lastID = last.EndedAt, last.ID
		remaining -= int64(len(page))
	}
	n, err := pruneOrphanAttempts(ctx, db, cutoff, highID)
	return deleted + n, err
}

// A missing terminal observation (including a NULL link) follows the raw
// attempt cutoff. Seek past prior pages even when retained requests own many
// older attempts. Keep the original caller-supplied text cutoff here.
func pruneOrphanAttempts(ctx context.Context, db *DB, cutoff string, highID int64) (int64, error) {
	var deleted int64
	var at string
	var id int64
	for first := true; ; first = false {
		query := `SELECT id,created_at FROM proxy_logs WHERE created_at < ? AND id <= ? AND ` + orphanAttempt
		args := []any{cutoff, highID}
		if !first {
			query += ` AND (created_at,id) > (?,?)`
			args = append(args, at, id)
		}
		var page []struct {
			ID        int64
			CreatedAt string `db:"created_at"`
		}
		if err := db.SelectContext(ctx, &page, query+` ORDER BY created_at,id LIMIT ?`, append(args, pruneIDPage)...); err != nil {
			return deleted, err
		}
		if len(page) == 0 {
			return deleted, nil
		}
		ids := make([]int64, len(page))
		for i, row := range page {
			ids[i] = row.ID
		}
		result, err := db.ExecContextIn(ctx, `DELETE FROM proxy_logs WHERE id IN (?) AND created_at < ? AND `+orphanAttempt, ids, cutoff)
		if err != nil {
			return deleted, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
		last := page[len(page)-1]
		at, id = last.CreatedAt, last.ID
	}
}

const orphanAttempt = `NOT EXISTS (SELECT 1 FROM gateway_requests gr WHERE gr.id = proxy_logs.gateway_request_id)`

func pruneRequestBatch(ctx context.Context, db *DB, ids []string, cutoff string, highID int64) (int64, bool, error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	// Recheck eligibility at deletion time. Requests are immutable on insert,
	// but another pruner may already have finished some of this page.
	result, err := tx.ExecContextIn(ctx, `DELETE FROM proxy_logs WHERE id IN (
  SELECT id FROM proxy_logs WHERE gateway_request_id IN (
   SELECT id FROM gateway_requests WHERE id IN (?) AND ended_at < ?
  ) AND id <= ? LIMIT ?
 )`, ids, cutoff, highID, pruneLinkedAttemptLimit)
	if err != nil {
		return 0, false, err
	}
	attempts, err := result.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	result, err = tx.ExecContextIn(ctx, `DELETE FROM gateway_requests WHERE id IN (?) AND ended_at < ?
 AND NOT EXISTS (SELECT 1 FROM proxy_logs WHERE gateway_request_id = gateway_requests.id)`, ids, cutoff)
	if err != nil {
		return 0, false, err
	}
	requests, err := result.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return attempts + requests, attempts == pruneLinkedAttemptLimit, nil
}
