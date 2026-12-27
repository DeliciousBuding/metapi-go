package balance

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/notify"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestRefreshBalancePublication(t *testing.T) {
	// A dispatch consumes its task cooldown even with no external channels.
	// Use a fresh throttle per case to observe real dispatches without egress.
	prev, throttle := config.RuntimeSafe(), notify.GlobalThrottle
	t.Cleanup(func() { config.SetRuntime(prev); notify.GlobalThrottle = throttle })
	config.SetRuntime(&config.RuntimeSettings{NotifyCooldownSec: 3600})
	t.Run("sqlite", func(t *testing.T) { testBalancePublication(t, sqlitetest.Open(t)) })
	t.Run("postgres", func(t *testing.T) {
		if pgDSN() == "" {
			t.Skip("PG_TEST_DSN not set")
		}
		db, err := store.Open(store.DialectPostgres, pgDSN(), false)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		pgtest.Reset(t, db.DB)
		if err := store.AutoMigrate(db); err != nil {
			t.Fatal(err)
		}
		testBalancePublication(t, db)
	})
}

func testBalancePublication(t *testing.T, db *store.DB) {
	t.Run("official-key", func(t *testing.T) { testOfficialBalancePublication(t, db) })
	cfg := &config.Config{AccountCredentialSecret: "synthetic-fixture-key"}
	cipher, err := service.EncryptPassword(cfg, "synthetic-password")
	if err != nil {
		t.Fatal(err)
	}
	const (
		low     = `{"success":true,"data":{"id":7,"quota":125000,"used_quota":250000,"today_income":50000}}`
		expired = `{"success":false,"message":"invalid access token"}`
		outage  = `{"success":false,"message":"service unavailable"}`
		rotate  = "UPDATE accounts SET access_token='replacement', balance=99 WHERE id=?"
		disable = "UPDATE accounts SET status='disabled' WHERE id=?"
		checkin = `UPDATE accounts SET extra_config='{"platformUserId":7,"operatorFlag":true,"runtimeHealth":{"state":"degraded","source":"checkin","reason":"unsupported"}}' WHERE id=?`
	)
	for i, tc := range []struct {
		name, change, during, response string
		relogin                        bool
	}{
		{"disabled", disable, "self", low, false},
		{"rotated", rotate, "self", low, false},
		{"api-token", "UPDATE accounts SET api_token='replacement' WHERE id=?", "self", low, false},
		{"username", "UPDATE accounts SET username='replacement' WHERE id=?", "self", low, false},
		{"oauth", "UPDATE accounts SET oauth_account_key='other' WHERE id=?", "self", low, false},
		{"platform-user", `UPDATE accounts SET extra_config='{"platformUserId":8}' WHERE id=?`, "self", low, false},
		{"credential-mode", `UPDATE accounts SET extra_config='{"platformUserId":7,"credentialMode":"apikey"}' WHERE id=?`, "self", low, false},
		{"refresh-token", `UPDATE accounts SET extra_config='{"platformUserId":7,"sub2apiAuth":{"refreshToken":"replacement"}}' WHERE id=?`, "self", low, false},
		{"account-proxy", `UPDATE accounts SET extra_config='{"platformUserId":7,"proxyUrl":"http://proxy.invalid"}' WHERE id=?`, "self", low, false},
		{"site-disabled", "UPDATE sites SET status='disabled' WHERE id=?", "self", low, false},
		{"site-url", "UPDATE sites SET url='https://other.invalid' WHERE id=?", "self", low, false},
		{"site-platform", "UPDATE sites SET platform='one-api' WHERE id=?", "self", low, false},
		{"site-proxy", "UPDATE sites SET proxy_url='http://proxy.invalid' WHERE id=?", "self", low, false},
		{"system-proxy", "UPDATE sites SET use_system_proxy=TRUE WHERE id=?", "self", low, false},
		{"resin", "UPDATE sites SET resin_enabled=TRUE WHERE id=?", "self", low, false},
		{"tls", "UPDATE sites SET use_utls=TRUE WHERE id=?", "self", low, false},
		{"user-agent", "UPDATE sites SET browser_ua='new' WHERE id=?", "self", low, false},
		{"cookie", "UPDATE sites SET cf_clearance='fixture' WHERE id=?", "self", low, false},
		{"site-header", `UPDATE sites SET custom_headers='{"X-User":"other"}' WHERE id=?`, "self", low, false},
		{"failed", rotate, "self", outage, false},
		{"expired", disable, "self", expired, false},
		{"before-login", rotate, "self", expired, true},
		{"during-login", rotate, "login", low, true},
		{"disabled-during-login", disable, "login", low, true},
		{"password-replaced", `UPDATE accounts SET extra_config='{"platformUserId":7}' WHERE id=?`, "login", low, true},
		{"site-edited-during-login", "UPDATE sites SET status='disabled' WHERE id=?", "login", low, true},
		{"during-retry", rotate, "retry", low, true},
		{"failed-retry", disable, "retry", expired, true},
		{"valid-checkin", checkin, "self", low, false},
		{"history-unavailable", "", "", low, false},
		{"valid-low", "", "", low, false},
		{"valid-expiry", "", "", expired, false},
		{"valid-login", "", "", low, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id := int64(i + 1)
			// The edit commits inside the HTTP handler, before the old reply can
			// arrive. A transaction spanning the request would block this writer.
			edited := make(chan *service.AccountWithSite, 1)
			var once sync.Once
			var logins, retries atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				stage, reply := "self", tc.response
				switch r.URL.Path {
				case "/api/user/login":
					logins.Add(1)
					stage, reply = "login", `{"success":true,"data":{"access_token":"renewed"}}`
				case "/api/user/self":
					if r.Header.Get("Authorization") == "Bearer renewed" {
						stage = "retry"
						retries.Add(1)
					} else if tc.relogin {
						reply = expired
					}
				default:
					http.NotFound(w, r)
					return
				}
				if stage == tc.during {
					once.Do(func() {
						ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
						defer cancel()
						result, err := db.ExecContext(ctx, tc.change, id)
						if err != nil {
							t.Error(err)
							return
						}
						if n, err := result.RowsAffected(); err != nil || n != 1 {
							t.Errorf("edited %d rows, err=%v", n, err)
							return
						}
						row, err := service.GetAccountWithSiteByID(db, id)
						if err != nil {
							t.Error(err)
							return
						}
						edited <- row
					})
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, reply)
			}))
			defer srv.Close()

			extra, status := `{"platformUserId":7}`, "active"
			if tc.relogin {
				status = "expired"
				extra = fmt.Sprintf(`{"platformUserId":7,"autoRelogin":{"username":"fixture","passwordCipher":%q}}`, cipher)
			}
			now := time.Now().UTC().Format(time.RFC3339)
			if _, err := db.Exec(`INSERT INTO sites (id,name,url,platform,status,created_at,updated_at)
				VALUES (?, ?, ?, 'new-api','active',?,?)`, id, tc.name, srv.URL, now, now); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO accounts (id,site_id,username,access_token,status,balance,balance_used,quota,extra_config,created_at,updated_at)
				VALUES (?,?,'fixture','original',?,11,2,13,?,?,?)`, id, id, status, extra, now, now); err != nil {
				t.Fatal(err)
			}

			wantHistory := 1
			if tc.name == "history-unavailable" {
				if _, err := db.Exec("ALTER TABLE balance_history RENAME TO unavailable_history"); err != nil {
					t.Fatal(err)
				}
				wantHistory = 0
			}
			notify.GlobalThrottle = notify.NewNotificationThrottle()
			res, refreshErr := RefreshBalance(cfg, db, id)
			if wantHistory == 0 {
				if _, err := db.Exec("ALTER TABLE unavailable_history RENAME TO balance_history"); err != nil {
					t.Fatal(err)
				}
			}
			got, err := service.GetAccountWithSiteByID(db, id)
			if err != nil {
				t.Fatal(err)
			}
			history := countBalanceHistoryRows(t, db, id)
			var events []string
			if err := db.Select(&events, "SELECT type FROM events WHERE related_id=? AND related_type='account'", id); err != nil {
				t.Fatal(err)
			}
			a := &got.Account
			health := service.ExtractRuntimeHealth(a.ExtraConfig)
			stale := tc.change != "" && tc.change != checkin
			wantTag := "low_balance"
			if stale {
				wantTag = ""
			} else if tc.response == expired {
				wantTag = "token_expired"
			}
			for tag, level := range map[string]notify.NotificationLevel{"low_balance": notify.LevelWarning, "token_expired": notify.LevelError} {
				dispatch, err := notify.SendNotification(config.RuntimeSafe(), "fixture", "", string(level), &notify.SendNotificationOptions{TaskTag: tag})
				expected := tag == wantTag
				if err != nil || dispatch.Throttled != expected {
					t.Errorf("notification %s: expected dispatch=%v, next attempt=%+v err=%v", tag, expected, dispatch, err)
				}
			}
			if stale {
				select {
				case want := <-edited:
					if !reflect.DeepEqual(got, want) || history != 0 || len(events) != 0 || res != nil || !errors.Is(refreshErr, errBalanceTargetChanged) {
						t.Errorf("stale result: account changed=%v, status=%s, balance=%g, history=%d, events=%v, result=%v, err=%v", !reflect.DeepEqual(got, want), a.Status, a.BalanceOrZero(), history, events, res != nil, refreshErr)
					}
				default:
					t.Fatal("upstream did not observe the edit point")
				}
				if tc.during == "self" && logins.Load() != 0 || tc.during != "retry" && retries.Load() != 0 {
					t.Error("retried a superseded session")
				}
				return
			}
			if tc.response == expired {
				if refreshErr == nil || res != nil || a.Status != "expired" || a.BalanceOrZero() != 11 || history != 0 || health == nil || health.Source != service.HealthSourceAuth || health.State != service.HealthUnhealthy || !reflect.DeepEqual(events, []string{"token"}) {
					t.Errorf("expiry not recorded correctly: status=%s, history=%d health=%v events=%v err=%v", a.Status, history, health, events, refreshErr)
				}
				return
			}
			if tc.relogin && (logins.Load() != 1 || retries.Load() != 1 || a.AccessToken != "renewed") {
				t.Error("renewal was not persisted and retried exactly once")
			}
			wantHealth := service.HealthHealthy
			if tc.change == checkin {
				wantHealth = service.HealthDegraded
				if service.ParseExtraConfig(a.ExtraConfig)["operatorFlag"] != true || health == nil || health.Source != service.HealthSourceCheckin {
					t.Error("lost concurrent account configuration or check-in health")
				}
			}
			if refreshErr != nil || res == nil || res.Skipped || a.Status != "active" || a.BalanceOrZero() != 0.25 || a.BalanceUsedOrZero() != 0.5 || a.QuotaOrZero() != 0.75 || history != wantHistory || health == nil || health.State != wantHealth || !reflect.DeepEqual(events, []string{"balance"}) {
				t.Errorf("balance not recorded correctly: status=%s, balance=%g, history=%d health=%v events=%v err=%v", a.Status, a.BalanceOrZero(), history, health, events, refreshErr)
			}
		})
	}
}

func testOfficialBalancePublication(t *testing.T, db *store.DB) {
	now := time.Now().UTC().Format(time.RFC3339)
	const id = 1001
	if _, err := db.Exec("INSERT INTO sites(id,name,url,platform,status,created_at,updated_at) VALUES (?, 'fixture','https://api.deepseek.com/v1','openai','active',?,?)", id, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO accounts(id,site_id,access_token,api_token,status,balance,balance_used,quota,created_at,updated_at) VALUES (?,?, '', 'synthetic','active',1,4,5,?,?)", id, id, now, now); err != nil {
		t.Fatal(err)
	}
	row, err := service.GetAccountWithSiteByID(db, id)
	if err != nil {
		t.Fatal(err)
	}
	info := &platform.BalanceInfo{Balance: 2, BalanceOnly: true, BalanceConversion: &platform.BalanceConversion{CNY: 14, CNYPerUSD: 7}}
	res, err := publishBalance(t.Context(), db, row, info)
	if err != nil || res.Balance != 2 || res.BalanceInfo.BalanceConversion.CNY != 14 {
		t.Fatalf("result=%+v err=%v", res, err)
	}
	current, err := service.GetAccountWithSiteByID(db, id)
	if err != nil {
		t.Fatal(err)
	}
	if current.Account.BalanceOrZero() != 2 || current.Account.BalanceUsed != nil || current.Account.Quota != nil || countBalanceHistoryRows(t, db, id) != 0 {
		t.Fatal("balance-only response must leave consumption and quota unknown")
	}
	if _, err := db.Exec("UPDATE accounts SET api_token='new-key',balance=99 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err = publishBalance(t.Context(), db, row, info); !errors.Is(err, errBalanceTargetChanged) {
		t.Fatalf("stale balance result: %v", err)
	}
}
