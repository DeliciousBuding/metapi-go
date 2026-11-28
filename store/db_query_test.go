package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestUnavailablePool(t *testing.T) {
	for name, db := range map[string]*DB{
		"nil receiver": nil,
		"nil sqlx DB":  {},
		"nil sql DB":   {DB: &sqlx.DB{}},
	} {
		t.Run(name, func(t *testing.T) {
			if stats, ok := db.PoolStats(); ok || stats != (sql.DBStats{}) {
				t.Errorf("PoolStats() = (%+v, %t), want zero stats and false", stats, ok)
			}
			if conn, err := db.Conn(t.Context()); conn != nil || err == nil {
				t.Errorf("Conn() = (%v, %v), want nil connection and an error", conn, err)
			}
		})
	}
}

func TestDBContextQueries(t *testing.T) {
	for _, dialect := range []string{DialectSQLite, DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := ":memory:"
			if dialect == DialectPostgres {
				skipIfNoPG(t)
				dsn = pgDSN()
			}
			db, err := Open(dialect, dsn, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1) // Keep the temporary table on one connection.
			if _, err := db.Exec(`CREATE TEMP TABLE items (id INTEGER PRIMARY KEY, value INTEGER)`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO items VALUES (1, 0), (2, 0), (3, 0)`); err != nil {
				t.Fatal(err)
			}

			ctx := t.Context()
			ids := []int{1, 3}
			result, err := db.ExecContextIn(ctx, `UPDATE items SET value = ? WHERE id IN (?)`, 5, ids)
			if err != nil {
				t.Fatal(err)
			}
			if count, err := result.RowsAffected(); err != nil || count != 2 {
				t.Fatalf("RowsAffected = %d, %v; want 2", count, err)
			}
			rows, err := db.QueryContextIn(ctx, `SELECT SUM(id) FROM items WHERE id IN (?) AND value = ?`, ids, 5)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			if !rows.Next() {
				t.Fatalf("missing sum row: %v", rows.Err())
			}
			var sum int
			if err := rows.Scan(&sum); err != nil || sum != 4 {
				t.Fatalf("sum = %d, %v; want 4", sum, err)
			}
			if rows.Next() || rows.Err() != nil {
				t.Fatalf("expected end of rows: %v", rows.Err())
			}

			rows, err = db.QueryContext(ctx, `SELECT id FROM items WHERE id = ? AND value = ?`, 2, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			var id int
			if !rows.Next() {
				t.Fatalf("missing unchanged row: %v", rows.Err())
			}
			if err := rows.Scan(&id); err != nil || id != 2 {
				t.Fatalf("id = %d, %v; want 2", id, err)
			}
		})
	}
}

func TestDBContextInErrors(t *testing.T) {
	db, err := Open(DialectSQLite, ":memory:", false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE items (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if rows, err := db.QueryContextIn(ctx, `SELECT id FROM items WHERE id IN (?)`, []int{}); err == nil {
		rows.Close()
		t.Fatal("expected empty slice expansion error from QueryContextIn")
	}
	if _, err := db.ExecContextIn(ctx, `DELETE FROM items WHERE id IN (?)`, []int{}); err == nil {
		t.Fatal("expected empty slice expansion error from ExecContextIn")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := db.QueryContextIn(cancelled, `SELECT id FROM items WHERE id IN (?)`, []int{1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("QueryContextIn error = %v; want context.Canceled", err)
	}
	if _, err := db.ExecContextIn(cancelled, `DELETE FROM items WHERE id IN (?)`, []int{1}); !errors.Is(err, context.Canceled) {
		t.Fatalf("ExecContextIn error = %v; want context.Canceled", err)
	}
}
