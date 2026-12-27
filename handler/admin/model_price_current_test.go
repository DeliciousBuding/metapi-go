package admin

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

func pricingFixtureURL(t *testing.T, response string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/pricing" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestAccountPricingComparisonIdentity(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			setup := setupStatsSQLiteTest
			if dialect == store.DialectPostgres {
				setup = setupStatsPostgresTest
			}
			db, router := setup(t)
			router.Route("/v1", func(r chi.Router) { RegisterDownstreamPricingRoutes(r, db) })
			var fail atomic.Bool
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if fail.Load() {
					http.Error(w, "private-token", http.StatusBadGateway)
					return
				}
				_, _ = w.Write([]byte(`{"success":true,"data":[{"model_name":"fixture-price"}],"usable_group":{}}`))
			}))
			defer srv.Close()
			exec := func(query string, args ...any) {
				t.Helper()
				if _, err := db.Exec(query, args...); err != nil {
					t.Fatal(err)
				}
			}
			exec(`INSERT INTO sites (id,name,url,platform,custom_headers) VALUES (1,'fixture',?,'new-api','{"X-Test":"private-header"}')`, srv.URL)
			exec(`INSERT INTO accounts (id,site_id,username,access_token,api_token,extra_config,created_at,updated_at)
				VALUES (1,1,'demo','private-token','private-relay','{"platformUserId":42}','same','same')`)
			refresh := func(status int) {
				t.Helper()
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/models/price-compare/accounts/1/refresh", nil))
				if rec.Code != status || strings.Contains(rec.Body.String(), "private-") {
					t.Fatalf("unexpected refresh response, status %d", rec.Code)
				}
				var row store.AccountPricingSnapshot
				if err := db.Get(&row, "SELECT * FROM account_pricing WHERE account_id=1"); err != nil {
					t.Fatal(err)
				}
				if strings.Contains(row.Payload, "private-") || strings.Contains(row.LastError, "private-") {
					t.Fatal("credential or private header persisted with pricing")
				}
			}
			check := func(count int, lastError string) {
				t.Helper()
				policy := auth.DownstreamRoutingPolicy{SupportedModels: []string{"fixture-price"}}
				for route, rec := range map[string]*httptest.ResponseRecorder{
					"admin":      doGet(t, router, "/api/models/price-compare"),
					"downstream": doDownstreamPricingGet(t, router, "/v1/pricing", policy),
				} {
					var body struct {
						Prices   []currentPrice                 `json:"currentPrices"`
						Page     currentPricePage               `json:"currentPage"`
						Accounts []store.AccountPricingSnapshot `json:"pricingAccounts"`
					}
					if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
						t.Fatalf("invalid comparison response, status %d", rec.Code)
					}
					if strings.Contains(rec.Body.String(), "private-") || strings.Contains(rec.Body.String(), "_identity") {
						t.Fatal("private pricing context in response")
					}
					if len(body.Prices) != count || body.Page.TotalModels != count {
						t.Errorf("%s got %d prices, total %d, want %d", route, len(body.Prices), body.Page.TotalModels, count)
					}
					if route == "downstream" {
						assertNoInternalFields(t, rec.Body.String())
						if count == 0 && len(body.Accounts) != 0 {
							t.Error("site with no visible prices leaked downstream")
						}
					}
					if (route == "admin" || count > 0) && len(body.Accounts) != 1 {
						t.Errorf("missing %s pricing metadata", route)
					}
					for _, a := range body.Accounts {
						if (a.FetchedAt != "") != (count > 0) || (a.AttemptedAt != "") != (count > 0 || lastError != "") {
							t.Errorf("wrong %s snapshot timestamps", route)
						}
						if route == "admin" && a.LastError != lastError {
							t.Errorf("got last error %q, want %q", a.LastError, lastError)
						}
					}
				}
			}

			refresh(http.StatusOK)
			exec(`UPDATE accounts SET balance=42, updated_at='later', extra_config='{"platformUserId":42,"runtimeHealth":{"status":"healthy"}}'`)
			fail.Store(true)
			refresh(http.StatusBadGateway)
			check(1, "upstream_error")
			exec(`UPDATE accounts SET access_token='private-rotated'`)
			check(0, "")
			refresh(http.StatusBadGateway)
			check(0, "upstream_error")
			fail.Store(false)
			refresh(http.StatusOK)
			check(1, "")
			// Move the account to another site with identical request inputs.
			exec(`UPDATE sites SET url='https://retired.invalid' WHERE id=1`)
			exec(`INSERT INTO sites (id,name,url,platform,custom_headers) VALUES (2,'new',?,'new-api','{"X-Test":"private-header"}')`, srv.URL)
			exec(`UPDATE accounts SET site_id=2`)
			check(0, "")
			refresh(http.StatusOK)
			check(1, "")
			exec(`UPDATE sites SET proxy_url='http://private-proxy.invalid'`)
			check(0, "")
			exec(`UPDATE sites SET proxy_url=NULL`)
			exec(`UPDATE account_pricing SET payload='{"models":[{"model":"fixture-price"}]}'`)
			check(0, "")
			fail.Store(true)
			refresh(http.StatusBadGateway)
			check(0, "upstream_error")
		})
	}
}
