package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// One bounded snapshot per local account. A due time of zero means no
// automatic retry. The payload is owned by service/checkin.
func buildCheckinStateDDL(string) string {
	return `CREATE TABLE IF NOT EXISTS account_checkin_state (
 account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 payload TEXT NOT NULL,
 next_retry_at BIGINT NOT NULL DEFAULT 0,
 revision BIGINT NOT NULL DEFAULT 1
 )`
}

type CheckinState struct {
	AccountID   int64  `db:"account_id"`
	Payload     string `db:"payload"`
	NextRetryAt int64  `db:"next_retry_at"`
	Revision    int64  `db:"revision"`
}

func LoadCheckinState(ctx context.Context, db *DB, id int64) (CheckinState, error) {
	var row CheckinState
	err := db.GetContext(ctx, &row, "SELECT account_id,payload,next_retry_at,revision FROM account_checkin_state WHERE account_id=?", id)
	if errors.Is(err, sql.ErrNoRows) {
		return CheckinState{AccountID: id}, nil
	}
	return row, err
}

var ErrCheckinChanged = errors.New("check-in state changed during operation")

// A claim and its completion each consume a revision. An expired worker
// cannot overwrite a later attempt, including one on another instance.
func SaveCheckinState(ctx context.Context, db contextExecer, row *CheckinState) error {
	var result sql.Result
	var err error
	if row.Revision == 0 {
		result, err = db.ExecContext(ctx, `INSERT INTO account_checkin_state(account_id,payload,next_retry_at)
 VALUES(?,?,?) ON CONFLICT(account_id) DO NOTHING`, row.AccountID, row.Payload, row.NextRetryAt)
	} else {
		result, err = db.ExecContext(ctx, `UPDATE account_checkin_state SET payload=?,next_retry_at=?,revision=revision+1
 WHERE account_id=? AND revision=?`, row.Payload, row.NextRetryAt, row.AccountID, row.Revision)
	}
	if err != nil {
		return fmt.Errorf("save check-in state: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrCheckinChanged
	}
	row.Revision++
	return nil
}

func DueCheckinIDs(ctx context.Context, db *DB, now int64) ([]int64, error) {
	var ids []int64
	err := db.SelectContext(ctx, &ids, `SELECT r.account_id FROM account_checkin_state r
 JOIN accounts a ON a.id=r.account_id JOIN sites s ON s.id=a.site_id
 WHERE r.next_retry_at>0 AND r.next_retry_at<=? AND a.checkin_enabled=TRUE AND a.status='active' AND s.status<>'disabled'
 ORDER BY r.next_retry_at,r.account_id`, now)
	return ids, err
}
