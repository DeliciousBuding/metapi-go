package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// DB wraps a *sqlx.DB connection pool and provides convenience methods.
// Query helpers override sqlx.DB methods to rebind ? placeholders to $N for
// PostgreSQL before queries reach pgx.
type DB struct {
	*sqlx.DB
	Dialect string

	// lease is the dedicated connection for session-level advisory locks.
	// It is nil unless the pool was opened for PostgreSQL; see lease_conn.go.
	lease *leaseConn
}

func (db *DB) pool() *sql.DB {
	if db == nil || db.DB == nil {
		return nil
	}
	return db.DB.DB
}

// PoolStats returns a snapshot of the connection pool when one is configured.
func (db *DB) PoolStats() (sql.DBStats, bool) {
	if pool := db.pool(); pool != nil {
		return pool.Stats(), true
	}
	return sql.DBStats{}, false
}

// Conn reserves a connection from the pool. The caller must close it after use.
func (db *DB) Conn(ctx context.Context) (*sql.Conn, error) {
	if pool := db.pool(); pool != nil {
		return pool.Conn(ctx)
	}
	return nil, errors.New("database connection pool is unavailable")
}

func (db *DB) queries() boundQueries[*sqlx.DB] { return boundQueries[*sqlx.DB]{db.DB} }

func (db *DB) Exec(query string, args ...any) (sql.Result, error) {
	return db.queries().Exec(query, args...)
}

func (db *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.queries().ExecContext(ctx, query, args...)
}

func (db *DB) Query(query string, args ...any) (*sql.Rows, error) {
	return db.queries().Query(query, args...)
}

func (db *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.queries().QueryContext(ctx, query, args...)
}

func (db *DB) QueryRow(query string, args ...any) *sql.Row {
	return db.queries().QueryRow(query, args...)
}

func (db *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return db.queries().QueryRowContext(ctx, query, args...)
}

func (db *DB) Queryx(query string, args ...any) (*sqlx.Rows, error) {
	return db.queries().Queryx(query, args...)
}

func (db *DB) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	return db.queries().QueryxContext(ctx, query, args...)
}

func (db *DB) QueryRowx(query string, args ...any) *sqlx.Row {
	return db.queries().QueryRowx(query, args...)
}

func (db *DB) QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row {
	return db.queries().QueryRowxContext(ctx, query, args...)
}

func (db *DB) Get(dest any, query string, args ...any) error {
	return db.queries().Get(dest, query, args...)
}

func (db *DB) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	return db.queries().GetContext(ctx, dest, query, args...)
}

func (db *DB) Select(dest any, query string, args ...any) error {
	return db.queries().Select(dest, query, args...)
}

func (db *DB) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	return db.queries().SelectContext(ctx, dest, query, args...)
}

func (db *DB) ExecContextIn(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return db.queries().ExecContextIn(ctx, query, args...)
}

func (db *DB) QueryContextIn(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return db.queries().QueryContextIn(ctx, query, args...)
}

func (db *DB) SelectIn(dest any, query string, args ...any) error {
	return db.queries().SelectIn(dest, query, args...)
}

func (db *DB) QueryxIn(query string, args ...any) (*sqlx.Rows, error) {
	return db.queries().QueryxIn(query, args...)
}

func (db *DB) GetIn(dest any, query string, args ...any) error {
	return db.queries().GetIn(dest, query, args...)
}
