package store

import (
	"context"
	"database/sql"
	"errors"
)

// AccountPricingSnapshot carries normalized pricing and a private identity
// digest, never the credentials used to obtain the quote.
type AccountPricingSnapshot struct {
	AccountID   int64  `db:"account_id" json:"accountId"`
	Payload     string `db:"payload" json:"-"`
	FetchedAt   string `db:"fetched_at" json:"fetchedAt"`
	AttemptedAt string `db:"attempted_at" json:"attemptedAt"`
	LastError   string `db:"last_error" json:"lastError"`
}

func buildAccountPricingDDL(dialect string) string {
	return `CREATE TABLE IF NOT EXISTS account_pricing (
		account_id BIGINT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
		payload TEXT NOT NULL DEFAULT '',
		fetched_at TEXT NOT NULL DEFAULT '',
		attempted_at TEXT NOT NULL DEFAULT '',
		last_error TEXT NOT NULL DEFAULT ''
	)`
}

// AccountPricingSource is private to the refresh and comparison paths. Use the
// same projection for the outbound request, publication check and catalog read.
type AccountPricingSource struct {
	Account Account `db:"account" json:"-"`
	Site    Site    `db:"site" json:"-"`
}

const pricingSourceColumns = `a.id AS "account.id", a.site_id AS "account.site_id",
	a.username AS "account.username", a.access_token AS "account.access_token", a.api_token AS "account.api_token",
	a.oauth_provider AS "account.oauth_provider", a.oauth_account_key AS "account.oauth_account_key",
	a.oauth_project_id AS "account.oauth_project_id", a.extra_config AS "account.extra_config",
	COALESCE(a.status,'') AS "account.status", s.id AS "site.id", s.name AS "site.name",
	s.platform AS "site.platform", s.url AS "site.url", s.api_key AS "site.api_key",
	s.proxy_url AS "site.proxy_url", COALESCE(s.use_system_proxy,FALSE) AS "site.use_system_proxy",
	s.resin_enabled AS "site.resin_enabled", s.use_utls AS "site.use_utls",
	s.browser_ua AS "site.browser_ua", s.cf_clearance AS "site.cf_clearance",
	s.custom_headers AS "site.custom_headers",
	COALESCE(s.custom_headers_override_request_headers,FALSE) AS "site.custom_headers_override_request_headers",
	s.status AS "site.status"`

func LoadAccountPricingSource(ctx context.Context, q RowGetter, accountID int64) (AccountPricingSource, error) {
	query := "SELECT " + pricingSourceColumns + " FROM accounts a JOIN sites s ON s.id=a.site_id WHERE a.id=?"
	// Lock both rows until the snapshot is published. SQLite serializes
	// writers and cannot promote a stale read snapshot to a write transaction.
	if tx, ok := q.(*Tx); ok && tx.DriverName() == "pgx" {
		query += " FOR UPDATE OF a FOR SHARE OF s"
	}
	var source AccountPricingSource
	err := q.GetContext(ctx, &source, query, accountID)
	return source, err
}

type AccountPricingRow struct {
	AccountPricingSource
	AccountPricingSnapshot
}

// ListAccountPricing joins identity and snapshot in a single read. filters
// contains the caller's parameterized routing-policy clauses for a and s.
func ListAccountPricing(ctx context.Context, db *DB, filters string, args ...any) ([]AccountPricingRow, error) {
	var rows []AccountPricingRow
	err := db.SelectContext(ctx, &rows, "SELECT "+pricingSourceColumns+`,
		a.id AS account_id, COALESCE(p.payload,'') AS payload, COALESCE(p.fetched_at,'') AS fetched_at,
		COALESCE(p.attempted_at,'') AS attempted_at, COALESCE(p.last_error,'') AS last_error
		FROM accounts a JOIN sites s ON s.id=a.site_id LEFT JOIN account_pricing p ON p.account_id=a.id
		WHERE COALESCE(a.status,'') <> 'disabled' AND s.status <> 'disabled'`+filters+" ORDER BY s.name,a.id", args...)
	return rows, err
}

// LoadAccountPricingTx runs after locking the source, so a failed attempt
// observes the last successful publication even if it waited for that lock.
func LoadAccountPricingTx(ctx context.Context, tx *Tx, accountID int64) (AccountPricingSnapshot, error) {
	var row AccountPricingSnapshot
	err := tx.GetContext(ctx, &row, "SELECT * FROM account_pricing WHERE account_id=?", accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return AccountPricingSnapshot{}, nil
	}
	return row, err
}

func SaveAccountPricingTx(ctx context.Context, tx *Tx, row AccountPricingSnapshot) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO account_pricing (account_id,payload,fetched_at,attempted_at,last_error) VALUES (?,?,?,?,?)
	ON CONFLICT(account_id) DO UPDATE SET payload=excluded.payload,fetched_at=excluded.fetched_at,attempted_at=excluded.attempted_at,last_error=excluded.last_error`, row.AccountID, row.Payload, row.FetchedAt, row.AttemptedAt, row.LastError)
	return err
}
