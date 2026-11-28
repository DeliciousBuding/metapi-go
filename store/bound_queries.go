package store

import (
	"context"
	"database/sql"

	"github.com/jmoiron/sqlx"
)

type queryHandle interface {
	sqlx.QueryerContext
	Rebind(string) string
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	GetContext(context.Context, any, string, ...any) error
	SelectContext(context.Context, any, string, ...any) error
}

// boundQueries runs portable SQL on a pool or transaction. The In methods
// expand slices before the driver binds the resulting placeholders.
type boundQueries[H queryHandle] struct{ handle H }

func (q boundQueries[H]) Exec(query string, args ...any) (sql.Result, error) {
	return q.ExecContext(context.Background(), query, args...)
}

func (q boundQueries[H]) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return q.handle.ExecContext(ctx, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) Query(query string, args ...any) (*sql.Rows, error) {
	return q.QueryContext(context.Background(), query, args...)
}

func (q boundQueries[H]) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return q.handle.QueryContext(ctx, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) QueryRow(query string, args ...any) *sql.Row {
	return q.QueryRowContext(context.Background(), query, args...)
}

func (q boundQueries[H]) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return q.handle.QueryRowContext(ctx, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) Queryx(query string, args ...any) (*sqlx.Rows, error) {
	return q.QueryxContext(context.Background(), query, args...)
}

func (q boundQueries[H]) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	return q.handle.QueryxContext(ctx, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) QueryRowx(query string, args ...any) *sqlx.Row {
	return q.QueryRowxContext(context.Background(), query, args...)
}

func (q boundQueries[H]) QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row {
	return q.handle.QueryRowxContext(ctx, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) Get(dest any, query string, args ...any) error {
	return q.GetContext(context.Background(), dest, query, args...)
}

func (q boundQueries[H]) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	return q.handle.GetContext(ctx, dest, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) Select(dest any, query string, args ...any) error {
	return q.SelectContext(context.Background(), dest, query, args...)
}

func (q boundQueries[H]) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	return q.handle.SelectContext(ctx, dest, q.handle.Rebind(query), args...)
}

func (q boundQueries[H]) ExecContextIn(ctx context.Context, query string, args ...any) (sql.Result, error) {
	query, args, err := sqlx.In(query, args...)
	if err != nil {
		return nil, err
	}
	return q.ExecContext(ctx, query, args...)
}

func (q boundQueries[H]) QueryContextIn(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	query, args, err := sqlx.In(query, args...)
	if err != nil {
		return nil, err
	}
	return q.QueryContext(ctx, query, args...)
}

func (q boundQueries[H]) SelectIn(dest any, query string, args ...any) error {
	query, args, err := sqlx.In(query, args...)
	if err != nil {
		return err
	}
	return q.Select(dest, query, args...)
}

func (q boundQueries[H]) QueryxIn(query string, args ...any) (*sqlx.Rows, error) {
	query, args, err := sqlx.In(query, args...)
	if err != nil {
		return nil, err
	}
	return q.Queryx(query, args...)
}

func (q boundQueries[H]) GetIn(dest any, query string, args ...any) error {
	query, args, err := sqlx.In(query, args...)
	if err != nil {
		return err
	}
	return q.Get(dest, query, args...)
}
