package admin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestTSV21SiteConcurrencyAndRoutingOverrides(t *testing.T) {
	const raw = `{"version":"2.1","timestamp":1,"accounts":{
		"sites":[
			{"id":1,"name":"limited","platform":"sub2api","url":"https://one.invalid","maxConcurrency":1,"createdAt":"2026-01-01","updatedAt":"2026-01-01"},
			{"id":2,"name":"unlimited","platform":"sub2api","url":"https://two.invalid","maxConcurrency":0,"createdAt":"2026-01-01","updatedAt":"2026-01-01"}],
		"accounts":[
			{"id":1,"siteId":1,"accessToken":"fixture-a","createdAt":"2026-01-01","updatedAt":"2026-01-01"},
			{"id":2,"siteId":2,"accessToken":"fixture-b","createdAt":"2026-01-01","updatedAt":"2026-01-01"}],
		"tokenRoutes":[{"id":1,"modelPattern":"fixture"}],
		"routeChannels":[{"routeId":1,"accountId":1},{"routeId":1,"accountId":2}]
	}}`
	for dialect, open := range map[string]func(*testing.T) *store.DB{
		store.DialectSQLite: setupBackupTestDB, store.DialectPostgres: setupBackupPostgresTestDB,
	} {
		t.Run(dialect, func(t *testing.T) {
			db := open(t)
			r := chi.NewRouter()
			RegisterBackupRoutes(r, db)
			for _, path := range []string{"/api/settings/backup/import/preview", "/api/settings/backup/import"} {
				rec := doPostJSON(t, r, path, json.RawMessage(raw))
				if rec.Code != http.StatusOK {
					t.Fatalf("%s: got %d, want 200", path, rec.Code)
				}
			}
			// Go-local overrides and OAuth memberships are not part of the TS site mapping.
			for _, query := range []string{
				`UPDATE sites SET resin_enabled = (id = 2), use_utls = (id = 1), cf_clearance = 'fixture-cookie', browser_ua = 'fixture-ua'`,
				`INSERT INTO oauth_route_units (id,site_id,provider,name) VALUES (1,1,'google','a'),(2,2,'google','b')`,
				`INSERT INTO oauth_route_unit_members (unit_id,account_id,created_at,updated_at)
				 SELECT id,id,created_at,updated_at FROM accounts`,
			} {
				if _, err := db.Exec(query); err != nil {
					t.Fatal(err)
				}
			}
			reader := service.NewProxyRoutingStore(db)
			channels, err := reader.LoadRouteChannels(t.Context(), []int64{1})
			if err != nil || len(channels) != 2 {
				t.Fatalf("channels = %d, err = %v", len(channels), err)
			}
			members, err := reader.LoadOAuthRouteUnitMembers(t.Context(), []int64{1, 2})
			if err != nil || len(members[1]) != 1 || len(members[2]) != 1 {
				t.Fatalf("unexpected OAuth membership: err = %v", err)
			}
			limits := map[int64]int64{1: 1, 2: 0}
			for _, ch := range channels {
				id := ch.Account.SiteID
				want, found := limits[id]
				if !found {
					t.Fatalf("unexpected or duplicate site %d", id)
				}
				delete(limits, id)
				member := members[id][0]
				for _, site := range []store.Site{ch.Site, member.Site} {
					if site.ID != id || site.MaxConcurrency != want {
						t.Errorf("site %d: id=%d maxConcurrency=%d, want %d", id, site.ID, site.MaxConcurrency, want)
					}
					cfg := &config.Config{ResinEnabled: id == 1, ResinURL: "http://resin.invalid/fixture", UTLSEnabled: id == 2}
					pc := service.BuildPlatformProxyConfig(cfg, &ch.Account, &site)
					if pc == nil || (pc.ProxyURL != "") != (id == 2) || pc.UseUTLS != (id == 1) ||
						pc.ClearanceCookie != "fixture-cookie" || pc.BrowserUA != "fixture-ua" {
						t.Errorf("site %d: wrong proxy, TLS or clearance settings", id)
					}
				}
				limiter := proxy.NewSiteConcurrencyLimiter()
				first, ok := limiter.TryAcquire(ch.Site.ID, ch.Site.MaxConcurrency)
				if !ok {
					t.Fatal("first site slot unexpectedly denied")
				}
				second, ok := limiter.TryAcquire(member.Site.ID, member.Site.MaxConcurrency)
				if ok != (want == 0) {
					t.Errorf("site %d: second slot granted=%t, limit=%d", id, ok, want)
				}
				second.Release()
				first.Release()
			}
		})
	}
}

func TestTSV21PolicyEndpoints(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			open := setupBackupTestDB
			if dialect == store.DialectPostgres {
				open = setupBackupPostgresTestDB
			}
			db := open(t)
			r := chi.NewRouter()
			RegisterBackupRoutes(r, db)
			const base = "/api/settings/backup/import"
			const valid = `{
				"version":"2.1","timestamp":1,
				"accounts":{
					"sites":[{"id":1,"name":"test","url":"https://fixture.invalid","platform":"new-api","customHeadersOverrideRequestHeaders":true}],
					"accounts":[{"id":1,"siteId":1,"accessToken":"private-account","identityRevision":2}],
					"accountTokens":[
						{"id":1,"accountId":1,"name":"first","token":"private-first","accountIdentityRevision":2,"enabled":true},
						{"id":2,"accountId":1,"name":"second","token":"private-second","accountIdentityRevision":2,
						 "identityStatus":"active","revision":6,"modelAllowlist":null,"enabled":null,"source":"sync_unavailable"}
					],
					"tokenRoutes":[{"id":1,"modelPattern":"fixture-model"}],
					"routeChannels":[{"id":1,"routeId":1,"accountId":1,"tokenId":1,"enabled":true}]
				},
				"preferences":{"settings":[{"key":"fixture_setting","value":"private-setting"}]}
			}`
			post := func(path, raw string, status int) string {
				t.Helper()
				rec := doPostJSON(t, r, path, json.RawMessage(raw))
				if strings.Contains(rec.Body.String(), "private-") {
					t.Fatal("backup response leaked private values")
				}
				if rec.Code != status {
					t.Fatalf("%s: got %d, want %d, body=%s", path, rec.Code, status, rec.Body.String())
				}
				return rec.Body.String()
			}
			for _, tc := range []struct{ from, to, field string }{
				{`"active"`, `"quarantined"`, "identityStatus"},
				{`"identityRevision":2`, `"identityRevision":3`, "accountIdentityRevision"},
				{`"modelAllowlist":null`, `"modelAllowlist":"[\"private-model\"]"`, "modelAllowlist"},
				{`"source":"sync_unavailable"`, `"source":"created_disabled","valueStatus":"masked_pending"`, "created_disabled"},
			} {
				raw := strings.Replace(valid, tc.from, tc.to, 1)
				preview := post(base+"/preview", raw, http.StatusBadRequest)
				applied := post(base, raw, http.StatusBadRequest)
				if applied != preview || !strings.Contains(applied, tc.field) {
					t.Fatalf("expected the same rejection for %s, preview=%s import=%s", tc.field, preview, applied)
				}
			}
			var plan struct {
				Plan map[string]struct{ ToInsert int }
			}
			if err := json.Unmarshal([]byte(post(base+"/preview", valid, http.StatusOK)), &plan); err != nil {
				t.Fatal(err)
			}
			if plan.Plan["account_tokens"].ToInsert != 2 {
				t.Fatalf("unexpected token plan: %+v", plan.Plan)
			}
			var count int
			if err := db.Get(&count, `SELECT (SELECT COUNT(*) FROM sites) + (SELECT COUNT(*) FROM accounts)
				+ (SELECT COUNT(*) FROM account_tokens) + (SELECT COUNT(*) FROM settings WHERE key = 'fixture_setting')`); err != nil || count != 0 {
				t.Fatalf("rejected imports or preview wrote rows: count=%d err=%v", count, err)
			}
			post(base, valid, http.StatusOK)
			reader := service.NewProxyRoutingStore(db)
			if routes, err := reader.LoadEnabledRoutes(t.Context()); err != nil || len(routes) != 1 || routes[0].CreatedAt == "" || routes[0].UpdatedAt == "" {
				t.Errorf("read imported routes: count=%d err=%v", len(routes), err)
			}
			if channels, err := reader.LoadRouteChannels(t.Context(), []int64{1}); err != nil || len(channels) != 1 || channels[0].Site.CreatedAt == "" || channels[0].Site.UpdatedAt == "" {
				t.Errorf("read imported channels: count=%d err=%v", len(channels), err)
			}
			if account, err := service.GetAccountByID(db, 1); err != nil || account.CreatedAt == "" || account.UpdatedAt == "" {
				t.Errorf("read imported account: %v", err)
			}
			if token, err := service.GetTokenByID(db, 1); err != nil || token.CreatedAt == "" || token.UpdatedAt == "" {
				t.Errorf("read imported token: %v", err)
			}
			if err := db.Get(&count, `SELECT COUNT(*) FROM account_tokens t JOIN accounts a ON a.id = t.account_id
				JOIN sites s ON s.id = a.site_id WHERE s.custom_headers_override_request_headers AND a.id = 1
				AND ((t.id = 1 AND t.enabled) OR (t.id = 2 AND NOT t.enabled AND t.source = 'sync'))`); err != nil || count != 2 {
				t.Fatalf("imported token bindings: count=%d err=%v", count, err)
			}

			// A full replay is a no-op. A skipped owner cannot establish a new
			// token's generation, even when the two input revisions agree.
			post(base+"/preview", valid, http.StatusOK)
			var replay struct{ Imported map[string]int64 }
			if err := json.Unmarshal([]byte(post(base, valid, http.StatusOK)), &replay); err != nil || len(replay.Imported) != 6 {
				t.Fatalf("unexpected replay result: tables=%d err=%v", len(replay.Imported), err)
			}
			for table, count := range replay.Imported {
				if count != 0 {
					t.Errorf("replay inserted %d rows into %s", count, table)
				}
			}
			conflict := strings.NewReplacer(
				`"id":2,"accountId":1`, `"id":3,"accountId":1`,
				`"identityRevision":2`, `"identityRevision":3`,
				`"accountIdentityRevision":2`, `"accountIdentityRevision":3`,
				`"private-account"`, `"private-replacement"`,
				`"sites":[`, `"sites":[{"id":2,"name":"rollback","platform":"new-api","url":"https://rollback.invalid"},`,
			).Replace(valid)
			rejected := post(base+"/preview", conflict, http.StatusBadRequest)
			if applied := post(base, conflict, http.StatusBadRequest); applied != rejected || !strings.Contains(applied, "accountIdentityRevision") {
				t.Fatalf("identity conflict: preview=%s import=%s", rejected, applied)
			}
			if err := db.Get(&count, `SELECT (SELECT COUNT(*) FROM sites WHERE id = 2)
				+ (SELECT COUNT(*) FROM account_tokens WHERE id = 3)`); err != nil || count != 0 {
				t.Fatalf("identity conflict left partial writes: count=%d err=%v", count, err)
			}
			newRoute := strings.Replace(valid, `"id":1,"routeId":1`, `"id":2,"routeId":1`, 1)
			post(base+"/preview", newRoute, http.StatusBadRequest)
			post(base, newRoute, http.StatusBadRequest)
			disabled := strings.Replace(newRoute, `"tokenId":1,"enabled":true`, `"tokenId":1,"enabled":false`, 1)
			post(base+"/preview", disabled, http.StatusBadRequest)
			post(base, disabled, http.StatusBadRequest)
			if err := db.Get(&count, `SELECT COUNT(*) FROM route_channels`); err != nil || count != 1 {
				t.Fatalf("unexpected channel count after collision: count=%d err=%v", count, err)
			}
			// A restore with explicit IDs must leave the first normal insert usable.
			for table, insert := range map[string]string{
				"sites":          `INSERT INTO sites (name,url,platform) VALUES ('new','https://new.invalid','new-api')`,
				"accounts":       `INSERT INTO accounts (site_id,access_token) VALUES (1,'fixture')`,
				"account_tokens": `INSERT INTO account_tokens (account_id,name,token) VALUES (1,'new','fixture')`,
				"token_routes":   `INSERT INTO token_routes (model_pattern) VALUES ('new-model')`,
				"route_channels": `INSERT INTO route_channels (route_id,account_id) VALUES (1,1)`,
			} {
				var id int64
				if err := db.Get(&id, insert+" RETURNING id"); err != nil || id <= 1 {
					t.Errorf("first insert into %s: id=%d err=%v", table, id, err)
				}
			}
		})
	}
}
