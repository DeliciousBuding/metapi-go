package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Extend the pre-identity TS fixture without checking in another database.
func tsTokenSource(t *testing.T) (string, *DB) {
	t.Helper()
	path := copyTSFixture(t)
	db, err := Open(DialectSQLite, path, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, stmt := range []string{
		"ALTER TABLE sites ADD COLUMN checkin_preset TEXT DEFAULT 'auto'",
		"ALTER TABLE accounts ADD COLUMN identity_revision INTEGER DEFAULT 1",
		"ALTER TABLE account_tokens ADD COLUMN model_allowlist TEXT",
		"ALTER TABLE account_tokens ADD COLUMN identity_status TEXT DEFAULT 'active'",
		"ALTER TABLE account_tokens ADD COLUMN account_identity_revision INTEGER DEFAULT 1",
		"ALTER TABLE account_tokens ADD COLUMN revision INTEGER DEFAULT 1",
		"UPDATE accounts SET identity_revision = 7, api_token = 'synthetic-token' WHERE id = 1",
		`INSERT INTO account_tokens (account_id, name, token, account_identity_revision, revision, is_default)
		 VALUES (1, 'example', 'synthetic-token', 7, 11, TRUE)`,
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	return path, db
}

func TestTSRejectUnsupportedTokenPolicy(t *testing.T) {
	for _, tc := range []struct{ name, update, field string }{
		{"modelList", `model_allowlist = '["only-this-model"]'`, "model_allowlist"},
		{"denyAll", "model_allowlist = '[]'", "model_allowlist"},
		{"blank", "model_allowlist = ''", "model_allowlist"},
		{"invalid", "model_allowlist = 'broken'", "model_allowlist"},
		{"quarantined", "identity_status = 'quarantined'", "identity_status"},
		{"unknown", "identity_status = 'unknown', enabled = FALSE", "identity_status"},
		{"nullStatus", "identity_status = NULL", "identity_status"},
		{"stale", "account_identity_revision = 1", "account_identity_revision"},
		{"nullRevision", "account_identity_revision = NULL", "account_identity_revision"},
		{"pending", "source = 'created_disabled', value_status = 'masked_pending', enabled = FALSE", "created_disabled"},
		{"unknownEnabled", "enabled = NULL", "enabled"},
		{"enabledMasked", "token = 'sk-***', enabled = TRUE", "masked"},
		{"enabledBullets", "token = 'sk-•••', enabled = TRUE", "masked"},
		{"enabledPending", "value_status = 'masked_pending', enabled = TRUE", "masked"},
		{"unexpectedValue", "value_status = 'expired', enabled = FALSE", "value_status"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, db := tsTokenSource(t)
			if _, err := db.Exec("UPDATE account_tokens SET " + tc.update); err != nil {
				t.Fatal(err)
			}
			check := func(err error) {
				t.Helper()
				if err == nil || !strings.Contains(err.Error(), tc.field) || strings.Contains(err.Error(), "synthetic-token") {
					t.Fatalf("expected rejection naming %s without credentials, got %v", tc.field, err)
				}
			}
			check(AutoMigrate(db))
			if exists, err := tableExists(db, "schema_migrations"); err != nil || exists {
				t.Fatalf("takeover started migrating before rejecting policy: %v", err)
			}
			target := filepath.Join(t.TempDir(), "target.db")
			for _, dryRun := range []bool{true, false} {
				summary, err := RunMigration(RunMigrationOptions{FromPath: path, ToURL: target, Overwrite: true, DryRun: dryRun})
				check(err)
				if summary != nil {
					t.Fatal("unexpected migration summary")
				}
			}
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Fatalf("migration touched target before rejecting policy: %v", err)
			}
		})
	}
}

func TestTSRejectIncompatibleReferences(t *testing.T) {
	for _, tc := range []struct{ name, stmt, field string }{
		{"explicitPreset", "UPDATE sites SET checkin_preset = 'custom' WHERE id = 1", "checkin_preset"},
		{"nullPreset", "UPDATE sites SET checkin_preset = NULL WHERE id = 1", "checkin_preset"},
		{"noEnabled", "ALTER TABLE account_tokens RENAME COLUMN enabled TO unused_enabled", "enabled"},
		{"wrongOwner", "UPDATE route_channels SET account_id = 2 WHERE token_id IS NOT NULL", "token_id"},
		{"wrongOwnerDisabled", "UPDATE route_channels SET enabled = FALSE, account_id = 2 WHERE token_id IS NOT NULL", "token_id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, db := tsTokenSource(t)
			for _, stmt := range []string{
				"INSERT INTO token_routes (id, model_pattern) VALUES (501, 'test-model')",
				"INSERT INTO route_channels (route_id, account_id, token_id) SELECT 501, account_id, id FROM account_tokens",
				tc.stmt,
			} {
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if summary, err := RunMigration(RunMigrationOptions{FromPath: path, ToURL: ":memory:", DryRun: true}); summary != nil || err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Errorf("copy should refuse %s, got %v", tc.field, err)
			}
			if err := AutoMigrate(db); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Errorf("takeover should refuse %s, got %v", tc.field, err)
			}
		})
	}
}

func TestTSMigrationReadFailureIsNotAnEmptyTokenTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := Open(DialectSQLite, path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE VIEW account_tokens AS SELECT * FROM missing_token_table"); err != nil {
		t.Fatal(err)
	}
	summary, err := RunMigration(RunMigrationOptions{FromPath: path, ToURL: ":memory:", DryRun: true})
	if summary != nil || err == nil || !strings.Contains(err.Error(), "account_tokens") {
		t.Fatalf("unreadable source treated as an empty token table: %v", err)
	}
}

func TestTSVerifySharedColumns(t *testing.T) {
	for _, dialect := range []string{DialectSQLite, DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "target.db")
			if dialect == DialectPostgres {
				target = pgCompatDSN(t)
			}
			path, db := tsTokenSource(t)
			for _, stmt := range []string{
				"UPDATE accounts SET balance = NULL, balance_used = NULL, quota = NULL WHERE id = 1",
				"INSERT INTO token_routes (id, model_pattern) VALUES (501, 'test-model')",
				"INSERT INTO route_channels (route_id, account_id, token_id) SELECT 501, account_id, id FROM account_tokens",
				"INSERT INTO oauth_route_units (id, site_id, provider, name) SELECT 502, site_id, 'codex', 'unit' FROM accounts WHERE id = 2",
				"INSERT INTO route_channels (route_id, account_id, oauth_route_unit_id) VALUES (501, 2, 502)",
			} {
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			var log strings.Builder
			summary, err := RunMigration(RunMigrationOptions{
				FromPath: path, ToURL: target, Overwrite: true, Verify: true, LogWriter: &log,
			})
			if err != nil || summary == nil || summary.Rows["account_tokens"] != 1 {
				t.Fatalf("copy with compatible TS token: %v, %v", summary, err)
			}
			for _, col := range []string{"checkin_preset", "account_identity_revision", "model_allowlist"} {
				if !strings.Contains(log.String(), col) {
					t.Errorf("missing warning for uncopied %s", col)
				}
			}
			dst, err := Open(dialect, target, false)
			if err != nil {
				t.Fatal(err)
			}
			defer dst.Close()
			var preserved bool
			if err := dst.Get(&preserved, "SELECT balance IS NULL AND balance_used IS NULL AND quota IS NULL FROM accounts WHERE id = 1"); err != nil || !preserved {
				t.Fatalf("unknown account balances lost: %v", err)
			}
			if err := AutoMigrate(dst); err != nil {
				t.Fatalf("valid owner and OAuth unit rejected: %v", err)
			}
			if dialect == DialectPostgres {
				reverse := filepath.Join(t.TempDir(), "reverse.db")
				if _, err := RunMigration(RunMigrationOptions{FromPath: target, ToURL: reverse, Verify: true}); err != nil {
					t.Fatalf("reverse copy with NULL amounts and OAuth unit: %v", err)
				}
			}
			// Normalize the source timestamps to match the post-verify sweep.
			if _, err := normalizeLegacyTimestamps(db); err != nil {
				t.Fatal(err)
			}
			if err := runVerifyAgainstTarget(path, dst); err != nil {
				t.Fatal(err)
			}
			if _, err := dst.Exec("UPDATE account_tokens SET enabled = FALSE"); err != nil {
				t.Fatal(err)
			}
			if err := runVerifyAgainstTarget(path, dst); err == nil || !strings.Contains(err.Error(), "account_tokens: checksum mismatch") {
				t.Fatalf("shared column change went undetected: %v", err)
			}
			if _, err := db.Exec("UPDATE account_tokens SET identity_status = 'quarantined'"); err != nil {
				t.Fatal(err)
			}
			if summary, err := RunMigration(RunMigrationOptions{FromPath: path, ToURL: target, Overwrite: true, Verify: true}); summary != nil || err == nil || !strings.Contains(err.Error(), "identity_status") {
				t.Fatalf("copy of quarantined token: %v", err)
			}
			var enabled bool
			if err := dst.Get(&enabled, "SELECT enabled FROM account_tokens WHERE account_id = 1"); err != nil || enabled {
				t.Fatalf("rejected copy modified target: enabled=%v err=%v", enabled, err)
			}
			if _, err := dst.Exec("UPDATE route_channels SET account_id = 2, enabled = FALSE WHERE token_id IS NOT NULL"); err != nil {
				t.Fatal(err)
			}
			defer dst.Exec("UPDATE route_channels SET account_id = 1 WHERE token_id IS NOT NULL")
			if err := AutoMigrate(dst); err == nil || !strings.Contains(err.Error(), "token_id") {
				t.Fatalf("takeover with cross-account channel: %v", err)
			}
			if _, err := RunMigration(RunMigrationOptions{FromPath: target, ToURL: ":memory:", DryRun: true}); err == nil || !strings.Contains(err.Error(), "token_id") {
				t.Fatalf("copy with cross-account channel: %v", err)
			}
		})
	}
}
