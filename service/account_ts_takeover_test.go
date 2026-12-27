package service

import (
	"os"
	"testing"

	"github.com/deliciousbuding/metapi-go/store"
)

func TestTSAccountAndTokenReads(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := ":memory:"
			if dialect == store.DialectPostgres {
				dsn = os.Getenv("PG_TEST_DSN")
				if dsn == "" {
					t.Skip("PG_TEST_DSN not set")
				}
			}
			db, err := store.Open(dialect, dsn, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.AutoMigrate(db); err != nil {
				t.Fatal(err)
			}
			for _, column := range []struct{ table, name, definition string }{
				{"sites", "checkin_preset", "TEXT DEFAULT 'auto'"},
				{"sites", "preserve_original_content", "INTEGER DEFAULT 0"},
				{"accounts", "identity_revision", "INTEGER DEFAULT 1"},
				{"accounts", "private_metadata", "TEXT DEFAULT 'private'"},
				{"account_tokens", "account_identity_revision", "INTEGER DEFAULT 1"},
				{"account_tokens", "identity_status", "TEXT DEFAULT 'active'"},
				{"account_tokens", "model_allowlist", "TEXT"},
				{"account_tokens", "revision", "INTEGER DEFAULT 3"},
			} {
				if _, err := db.Exec("ALTER TABLE " + column.table + " ADD COLUMN " + column.name + " " + column.definition); err != nil {
					t.Fatal(err)
				}
				defer func() {
					if _, err := db.Exec("ALTER TABLE " + column.table + " DROP COLUMN " + column.name); err != nil {
						t.Error(err)
					}
				}()
			}
			var siteID, accountID, tokenID int64
			if err := db.Get(&siteID, `INSERT INTO sites (name, url, platform, created_at, updated_at)
				VALUES ('TS', 'https://takeover.example', 'new-api', '2026-01-01', '2026-01-01') RETURNING id`); err != nil {
				t.Fatal(err)
			}
			defer db.Exec("DELETE FROM sites WHERE id = ?", siteID)
			if err := db.Get(&accountID, `INSERT INTO accounts (site_id, username, access_token, remark, created_at, updated_at, identity_revision)
				VALUES (?, 'example', 'session', 'keep', '2026-01-01', '2026-01-01', 7) RETURNING id`, siteID); err != nil {
				t.Fatal(err)
			}
			if err := db.Get(&tokenID, `INSERT INTO account_tokens (account_id, name, token, created_at, updated_at, account_identity_revision)
				VALUES (?, 'example', 'synthetic-token', '2026-01-01', '2026-01-01', 7) RETURNING id`, accountID); err != nil {
				t.Fatal(err)
			}
			if err := store.AutoMigrate(db); err != nil {
				t.Fatal(err)
			}
			if site, err := LoadSiteWithEndpoints(db, siteID); err != nil || site["name"] != "TS" {
				t.Fatalf("site lookup: %v", err)
			}
			if a, err := GetAccountByID(db, accountID); err != nil || a.Remark == nil || *a.Remark != "keep" {
				t.Fatalf("account lookup: %v", err)
			}
			rows, total, err := ListAccountsWithSitesPaginated(db, 1, 0, AccountListFilter{SiteIDs: []int64{siteID}})
			if err != nil || total != 1 || len(rows) != 1 || rows[0]["remark"] != "keep" || rows[0]["privateMetadata"] != nil {
				t.Fatalf("account projection: total=%d, err=%v", total, err)
			}
			if token, err := GetTokenByID(db, tokenID); err != nil || !IsUsableAccountToken(token) {
				t.Fatalf("token lookup: %v", err)
			}
			if ok, err := SetDefaultToken(db, tokenID); !ok || err != nil {
				t.Fatalf("set default: %v", err)
			}
			if id, err := EnsureDefaultTokenForAccount(db, accountID, "synthetic-token", "", "", "", true); err != nil || id != tokenID {
				t.Fatalf("ensure default: id=%d, err=%v", id, err)
			}
			sync, err := SyncTokensFromUpstream(db, accountID, UpstreamTokenListing{
				Tokens: []UpstreamAPIToken{{Key: "synthetic-token", Enabled: true}}, Complete: true,
			})
			if err != nil || sync.Updated != 1 || sync.Created != 0 || sync.DefaultTokenID == nil || *sync.DefaultTokenID != tokenID {
				t.Fatalf("token sync and repair: %+v, %v", sync, err)
			}
			if token, err := GetDefaultTokenForAccount(db, accountID); err != nil || token.ID != tokenID {
				t.Fatalf("default lookup: %v", err)
			}
			if id, err := EnsureDefaultTokenForAccount(db, accountID, "new-default", "", "", "", true); err != nil || id == tokenID {
				t.Fatalf("new default: id=%d, err=%v", id, err)
			}
			sync, err = SyncTokensFromUpstream(db, accountID, UpstreamTokenListing{
				Tokens: []UpstreamAPIToken{{Key: "new-synced", Enabled: true}},
			})
			if err != nil || sync.Created != 1 {
				t.Fatalf("new synced token: %+v, %v", sync, err)
			}
			if err := store.AutoMigrate(db); err != nil {
				t.Fatalf("restart after inserting new tokens: %v", err)
			}
			var matching int
			if err := db.Get(&matching, `SELECT COUNT(*) FROM account_tokens t JOIN accounts a ON a.id = t.account_id
				WHERE a.id = ? AND a.identity_revision = 7 AND t.account_identity_revision = 7 AND t.revision = 3`, accountID); err != nil || matching != 3 {
				t.Fatalf("tokens retaining account generation and token revision: %d, err=%v", matching, err)
			}
			if _, err := db.Exec("UPDATE account_tokens SET account_identity_revision = 1 WHERE id = ?", tokenID); err != nil {
				t.Fatal(err)
			}
			if err := store.AutoMigrate(db); err == nil {
				t.Fatal("accepted a stale token after a previous successful takeover")
			}
		})
	}
}
