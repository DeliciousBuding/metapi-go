package oauth

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/store"
)

// ---- ListOauthConnections ----

func TestListOauthConnections_NoDatabase(t *testing.T) {
	_, err := ListOauthConnections(nil, ListConnectionsInput{Limit: 10})
	if err == nil {
		t.Fatal("expected error when database is not initialized")
	}
	if !strings.Contains(err.Error(), "database not initialized") {
		t.Errorf("error = %v", err)
	}
}

func TestListOauthConnections_EmptyDB(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 10})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	if result.Total != 0 {
		t.Errorf("Total = %d, want 0 for empty DB", result.Total)
	}
	if len(result.Items) != 0 {
		t.Errorf("Items len = %d, want 0", len(result.Items))
	}
}

func TestListOauthConnections_EmptyProviderCountedNowhere(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Session-imported accounts carry oauth_provider = '' (empty string, not
	// NULL). They must not inflate the fleet total nor list as connections —
	// the page rendered "total: 6" over an empty table before the predicates
	// were aligned (round-2 design review finding).
	now := "2026-01-01T00:00:00Z"
	if _, err := db.Exec(
		`INSERT INTO sites (name, url, platform, status, created_at, updated_at)
		 VALUES ('sess-site', 'https://sess.example.com', 'new-api', 'active', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("insert site: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO accounts (site_id, username, access_token, status, oauth_provider, created_at, updated_at)
		 VALUES (1, 'sess-user', 'sess-access', 'active', '', ?, ?)`,
		now, now,
	); err != nil {
		t.Fatalf("insert account: %v", err)
	}

	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 50})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total != 0 {
		t.Errorf("Total = %d, want 0 (empty-string provider is not an OAuth connection)", result.Total)
	}
	if len(result.Items) != 0 {
		t.Errorf("Items len = %d, want 0", len(result.Items))
	}
}

func TestListOauthConnections_ReturnsInsertedAccount(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Insert a site + codex account.
	now := "2026-01-01T00:00:00Z"
	_, err := db.Exec(
		`INSERT INTO sites (name, url, platform, status, created_at, updated_at)
		 VALUES ('conn-site', 'https://conn.example.com', 'codex', 'active', ?, ?)`,
		now, now,
	)
	if err != nil {
		t.Fatalf("insert site: %v", err)
	}
	provider := "codex"
	_, err = db.Exec(
		`INSERT INTO accounts (site_id, username, access_token, status, oauth_provider, oauth_account_key, extra_config, created_at, updated_at)
		 VALUES (1, 'conn-user', 'conn-access', 'active', ?, 'conn-key', '{"oauth":{"provider":"codex","refreshToken":"rt"}}', ?, ?)`,
		provider, now, now,
	)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}

	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 50})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total != 1 {
		t.Errorf("Total = %d, want 1", result.Total)
	}
	if len(result.Items) != 1 {
		t.Fatalf("Items len = %d, want 1", len(result.Items))
	}
	item := result.Items[0]
	if item.Provider != "codex" {
		t.Errorf("Provider = %q", item.Provider)
	}
}

func TestListOauthConnections_LimitClampedToMax(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Limit > 200 should be clamped; no error expected.
	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 999})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestListOauthConnections_DefaultLimitWhenZero(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Limit = 0 should default to 50.
	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 0})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestListOauthConnections_WithOffset(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	// Insert a site + two accounts so offset has something to skip.
	now := "2026-01-01T00:00:00Z"
	_, err := db.Exec(
		`INSERT INTO sites (name, url, platform, status, created_at, updated_at)
		 VALUES ('off-site', 'https://off.example.com', 'codex', 'active', ?, ?)`,
		now, now,
	)
	if err != nil {
		t.Fatalf("insert site: %v", err)
	}
	provider := "codex"
	for i := 0; i < 2; i++ {
		_, err = db.Exec(
			`INSERT INTO accounts (site_id, username, access_token, status, oauth_provider, oauth_account_key, extra_config, created_at, updated_at)
			 VALUES (1, ?, ?, 'active', ?, ?, '{}', ?, ?)`,
			"off-user-"+string(rune('a'+i)), "off-access-"+string(rune('a'+i)),
			provider, "off-key-"+string(rune('a'+i)), now, now,
		)
		if err != nil {
			t.Fatalf("insert account %d: %v", i, err)
		}
	}

	// Offset=1 should skip the first account (ordered by id DESC).
	result, err := ListOauthConnections(db, ListConnectionsInput{Limit: 50, Offset: 1})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total != 2 {
		t.Errorf("Total = %d, want 2", result.Total)
	}
	if len(result.Items) != 1 {
		t.Fatalf("Items len = %d, want 1 (offset skipped one)", len(result.Items))
	}
}

// ---- ListOAuthRefreshCandidates ----

func TestListOAuthRefreshCandidates_NoDatabase(t *testing.T) {
	_, err := ListOAuthRefreshCandidates(nil)
	if err == nil {
		t.Fatal("expected error when database is not initialized")
	}
}

func TestListOAuthRefreshCandidates_ReturnsAccounts(t *testing.T) {
	db, cleanup := setupTestDB(t)
	defer cleanup()

	now := "2026-01-01T00:00:00Z"
	_, err := db.Exec(
		`INSERT INTO sites (name, url, platform, status, created_at, updated_at)
		 VALUES ('rc-site', 'https://rc.example.com', 'codex', 'active', ?, ?)`,
		now, now,
	)
	if err != nil {
		t.Fatalf("insert site: %v", err)
	}
	provider := "codex"
	_, err = db.Exec(
		`INSERT INTO accounts (site_id, username, access_token, status, oauth_provider, oauth_account_key, extra_config, created_at, updated_at)
		 VALUES (1, 'rc-user', 'rc-access', 'active', ?, 'rc-key', '{"oauth":{"provider":"codex","refreshToken":"rt"}}', ?, ?)`,
		provider, now, now,
	)
	if err != nil {
		t.Fatalf("insert account: %v", err)
	}

	candidates, err := ListOAuthRefreshCandidates(db)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("candidates len = %d, want 1", len(candidates))
	}
	if candidates[0].Account.OAuthProvider == nil || *candidates[0].Account.OAuthProvider != "codex" {
		t.Errorf("Provider = %v, want codex", candidates[0].Account.OAuthProvider)
	}
}

func TestListOauthConnectionInventory(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*testing.T) (*store.DB, func())
	}{{"sqlite", setupTestDB}, {"postgres", setupPostgresRouteUnitDB}} {
		t.Run(tc.name, func(t *testing.T) {
			db, closeDB := tc.open(t)
			defer closeDB()
			if db.Dialect == store.DialectPostgres {
				pgtest.Reset(t, db.DB)
			}
			exec := func(q string, args ...any) {
				t.Helper()
				if _, err := db.Exec(q, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(`INSERT INTO sites(id,name,url,platform) VALUES(1,'sample','https://sample.example','codex')`)
			for i := 1; i <= 2; i++ {
				exec(`INSERT INTO accounts(id,site_id,created_at,updated_at,access_token,oauth_provider,oauth_account_key) VALUES (?,1,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','synthetic','codex',?)`, i, fmt.Sprint(i))
			}
			for i := 10; i >= 0; i-- {
				exec(`INSERT INTO model_availability(account_id,model_name,available) VALUES(2,?,?)`, fmt.Sprintf("m%02d", i), i != 0)
			}
			exec(`INSERT INTO token_routes(id,model_pattern) VALUES(1,'sample')`)
			exec(`INSERT INTO route_channels(route_id,account_id) VALUES (1,2),(1,2)`)
			for offset := 0; offset < 2; offset++ {
				page, err := ListOauthConnections(db, ListConnectionsInput{Limit: 1, Offset: offset})
				if err != nil {
					t.Fatal(err)
				}
				if len(page.Items) != 1 {
					t.Fatal(page)
				}
				item := page.Items[0]
				if offset == 0 {
					if item.ModelCount != 10 || item.RouteChannelCount != 2 || len(item.ModelsPreview) != 8 || item.ModelsPreview[0] != "m01" || item.ModelsPreview[7] != "m08" {
						t.Fatal(item)
					}
				} else {
					raw, err := json.Marshal(item.ModelsPreview)
					if err != nil || string(raw) != "[]" || item.ModelCount != 0 || item.RouteChannelCount != 0 {
						t.Fatal(item, err)
					}
				}
			}
		})
	}
}
