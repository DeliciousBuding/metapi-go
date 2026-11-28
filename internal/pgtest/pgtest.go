// Package pgtest isolates PostgreSQL test packages in disposable schemas.
package pgtest

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

// Set once by Run before the first test opens a connection. A schema name
// supplied by the caller is never accepted as evidence of ownership.
var ownedSchema string

var errUnowned = errors.New("refusing to reset an unowned PostgreSQL schema")

// Run is the TestMain entry point for packages using Reset. Put search_path
// in the DSN so every connection, including subprocess clients, gets it.
func Run(m *testing.M) (code int) {
	dsn := strings.TrimSpace(os.Getenv("PG_TEST_DSN"))
	if dsn == "" {
		return m.Run()
	}
	schema := "metapi_pgtest_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	scoped := dsn + " search_path=" + schema
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pgtest: invalid PostgreSQL URL")
			return 1
		}
		q, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pgtest: invalid PostgreSQL URL parameters")
			return 1
		}
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		scoped = u.String()
	}
	admin, err := sqlx.Connect("pgx", dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgtest: connect:", err)
		return 1
	}
	defer admin.Close()
	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		fmt.Fprintln(os.Stderr, "pgtest: create schema:", err)
		return 1
	}
	defer func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			fmt.Fprintln(os.Stderr, "pgtest: drop schema:", err)
			code = 1
		}
	}()
	probe, err := sqlx.Open("pgx", scoped)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pgtest: open scoped pool:", err)
		return 1
	}
	var current string
	err = probe.Get(&current, "SELECT pg_catalog.current_schema()")
	probe.Close()
	if err != nil || current != schema {
		fmt.Fprintln(os.Stderr, "pgtest: cannot select the fixture schema:", err)
		return 1
	}
	if err := os.Setenv("PG_TEST_DSN", scoped); err != nil {
		fmt.Fprintln(os.Stderr, "pgtest:", err)
		return 1
	}
	ownedSchema = schema
	return m.Run()
}

// schemaMigrationsTable is the additive-migration bookkeeping table written by
// store.AutoMigrate. It is deliberately preserved: emptying it would make every
// test re-apply the whole additive migration ladder, and the ladder is not the
// subject of these tests.
const schemaMigrationsTable = "schema_migrations"

// Reset empties every user table in the current schema — except the migration
// bookkeeping table — and restarts identity sequences, so fixture primary keys
// are deterministic across runs. Call it right after opening the database and
// before AutoMigrate.
//
// All tables are truncated together so intra-schema foreign keys need no
// deletion order. Do not use CASCADE: a foreign key from another schema must
// fail the reset, not silently clear another fixture. ONLY likewise prevents
// PostgreSQL from implicitly including descendants in another schema. Table
// identifiers are quoted by PostgreSQL itself.
func Reset(t testing.TB, db *sqlx.DB) {
	t.Helper()
	if db == nil {
		t.Fatal("pgtest.Reset: nil database handle")
	}
	if err := reset(db); err != nil {
		t.Fatalf("pgtest.Reset: %v", err)
	}
}

func reset(db *sqlx.DB) error {
	if ownedSchema == "" {
		return errUnowned
	}
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.Get(&current, "SELECT pg_catalog.current_schema()"); err != nil {
		return err
	}
	if current != ownedSchema {
		return errUnowned
	}
	var tables []string
	const listTables = `SELECT format('ONLY %I.%I', schemaname, tablename)
		FROM pg_catalog.pg_tables
		WHERE schemaname = $2
		  AND tablename <> $1
		ORDER BY tablename`
	if err := tx.Select(&tables, listTables, schemaMigrationsTable, ownedSchema); err != nil {
		return fmt.Errorf("list tables: %w", err)
	}
	if len(tables) > 0 {
		if _, err := tx.Exec("TRUNCATE " + strings.Join(tables, ", ") + " RESTART IDENTITY"); err != nil {
			return fmt.Errorf("truncate %d tables: %w", len(tables), err)
		}
	}
	return tx.Commit()
}
