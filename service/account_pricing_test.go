package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestRefreshAccountPricingManagementContextAndFailure(t *testing.T) {
	db := openModelRefreshTestDB(t)
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pricing" || r.Header.Get("New-API-User") != "42" || r.Header.Get("Authorization") != "Bearer synthetic-management" {
			t.Errorf("missing account context: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		if fail.Load() {
			w.WriteHeader(500)
			_, _ = w.Write([]byte(`{"error":"synthetic-management"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"data":[{"model_name":"synthetic","quota_type":0,"model_ratio":1,"completion_ratio":2,"enable_groups":["all"]}],"group_ratio":{"default":0.5},"usable_group":{"default":"Standard"}}`))
	}))
	defer server.Close()
	siteID := seedSiteOnPlatform(t, db, "pricing-synthetic", server.URL, "new-api")
	accountID, _ := seedNewAPIAccountCredentials(t, db, siteID, "synthetic-relay", "synthetic-management")
	if err := RefreshAccountPricing(context.Background(), db, accountID); err != nil {
		t.Fatal(err)
	}
	var initial store.AccountPricingSnapshot
	if err := db.Get(&initial, `SELECT * FROM account_pricing WHERE account_id=?`, accountID); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := RefreshAccountPricing(context.Background(), db, accountID); err == nil || strings.Contains(err.Error(), "synthetic-management") {
		t.Fatalf("error=%v", err)
	}
	var got store.AccountPricingSnapshot
	if err := db.Get(&got, `SELECT * FROM account_pricing WHERE account_id=?`, accountID); err != nil {
		t.Fatal(err)
	}
	if got.Payload != initial.Payload || got.FetchedAt != initial.FetchedAt || got.LastError != "upstream_error" || strings.Contains(got.Payload, "synthetic-management") {
		t.Fatalf("saved snapshot: %+v", got)
	}
}

func TestRefreshAccountPricingInFlight(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			var db *store.DB
			if dialect == store.DialectSQLite {
				db = sqlitetest.Open(t)
			} else {
				dsn := os.Getenv("PG_TEST_DSN")
				if dsn == "" {
					t.Skip("PG_TEST_DSN not set")
				}
				var err error
				db, err = store.Open(dialect, dsn, false)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				pgtest.Reset(t, db.DB)
				if err := store.AutoMigrate(db); err != nil {
					t.Fatal(err)
				}
			}

			for _, tc := range []struct {
				name, change        string
				newRefresh, failOld bool
			}{
				{"rotate", "UPDATE accounts SET access_token='new-token'", false, false},
				{"late success", "UPDATE accounts SET access_token='new-token'", true, false},
				{"late failure", "UPDATE accounts SET access_token='new-token'", true, true},
				{"account disabled", "UPDATE accounts SET status='disabled'", false, false},
				{"site disabled", "UPDATE sites SET status='disabled'", false, true},
				{"username", "UPDATE accounts SET username='replacement'", false, false},
				{"api token", "UPDATE accounts SET api_token='new-key'", false, false},
				{"oauth identity", "UPDATE accounts SET oauth_account_key='new-owner'", false, false},
				{"site key", "UPDATE sites SET api_key='new-key'", false, false},
				{"account proxy", `UPDATE accounts SET extra_config='{"platformUserId":42,"proxyUrl":"http://private.invalid"}'`, false, false},
				{"site proxy", "UPDATE sites SET proxy_url='http://private.invalid'", false, true},
				{"account system proxy", `UPDATE accounts SET extra_config='{"platformUserId":42,"useSystemProxy":true}'`, false, false},
				{"site system proxy", "UPDATE sites SET use_system_proxy=TRUE", false, false},
				{"resin override", "UPDATE sites SET resin_enabled=FALSE", false, false},
				{"transport override", "UPDATE sites SET use_utls=TRUE", false, false},
				{"user agent", "UPDATE sites SET browser_ua='fixture-agent'", false, false},
				{"clearance cookie", "UPDATE sites SET cf_clearance='fixture-cookie'", false, false},
				{"site headers", `UPDATE sites SET custom_headers='{"X-Group":"new"}'`, false, false},
				{"platform user", `UPDATE accounts SET extra_config='{"platformUserId":43}'`, false, false},
				{"platform", "UPDATE sites SET platform='openai'", false, false},
				{"url", "UPDATE sites SET url='https://new.invalid'", false, false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					// Finish the replacement refresh before releasing the old HTTP response.
					srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						if r.URL.Path != "/api/pricing" {
							t.Errorf("unexpected path: %s", r.URL.Path)
							return
						}
						w.Header().Set("Content-Type", "application/json")
						model := "new-price"
						switch r.Header.Get("Authorization") {
						case "Bearer old-token":
							model = "old-price"
							if _, err := db.Exec(tc.change); err != nil {
								t.Error(err)
								return
							}
							if tc.newRefresh {
								if err := RefreshAccountPricing(r.Context(), db, 1); err != nil {
									t.Error(err)
									return
								}
							}
							if tc.failOld {
								http.Error(w, "old-token", http.StatusBadGateway)
								return
							}
						case "Bearer new-token":
						default:
							t.Error("unexpected pricing credential")
							return
						}
						fmt.Fprintf(w, `{"success":true,"data":[{"model_name":%q}],"usable_group":{}}`, model)
					}))
					defer srv.Close()
					if _, err := db.Exec("DELETE FROM sites WHERE id=1"); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec("INSERT INTO sites (id,name,url,platform) VALUES (1,'fixture',?,'new-api')", srv.URL); err != nil {
						t.Fatal(err)
					}
					if _, err := db.Exec(`INSERT INTO accounts (id,site_id,access_token,extra_config,created_at,updated_at) VALUES (1,1,'old-token','{"platformUserId":42}','same','same')`); err != nil {
						t.Fatal(err)
					}
					if err := RefreshAccountPricing(t.Context(), db, 1); err == nil || strings.Contains(err.Error(), "old-token") {
						t.Errorf("stale refresh error = %v", err)
					}
					var rows []store.AccountPricingSnapshot
					if err := db.Select(&rows, "SELECT * FROM account_pricing"); err != nil {
						t.Fatal(err)
					}
					if !tc.newRefresh {
						if len(rows) != 0 {
							t.Error("stale refresh inserted a snapshot")
						}
					} else if len(rows) != 1 || rows[0].LastError != "" || !strings.Contains(rows[0].Payload, "new-price") || strings.Contains(rows[0].Payload, "old-price") {
						t.Error("stale refresh polluted the new snapshot")
					}
				})
			}
		})
	}
}
