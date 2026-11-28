package store

import (
	"context"
	"database/sql"

	"github.com/jmoiron/sqlx"
)

// Tx is a transaction with the same placeholder and slice semantics as DB.
// Finish it with Commit or Rollback. Its queries always use the transaction.
type Tx struct{ boundQueries[*sqlx.Tx] }

func (db *DB) Beginx() (*Tx, error) { return db.BeginTxx(context.Background(), nil) }

func (db *DB) BeginTxx(ctx context.Context, opts *sql.TxOptions) (*Tx, error) {
	raw, err := db.DB.BeginTxx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &Tx{boundQueries[*sqlx.Tx]{raw}}, nil
}

func (tx *Tx) Commit() error      { return tx.handle.Commit() }
func (tx *Tx) Rollback() error    { return tx.handle.Rollback() }
func (tx *Tx) DriverName() string { return tx.handle.DriverName() }
