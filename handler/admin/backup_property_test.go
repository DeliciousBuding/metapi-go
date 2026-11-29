package admin

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"reflect"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
)

// Compare the database rows directly: an exporter and importer that both omit a
// column (or even a whole table) must not be able to agree on a false round trip.
func TestPropertyPortableBackupRoundTrip(t *testing.T) {
	for _, seed := range []int64{1517, 1563, 1628} {
		for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
			t.Run(fmt.Sprintf("%s/seed%d", dialect, seed), func(t *testing.T) {
				var source, target *store.DB
				if dialect == store.DialectPostgres {
					source, target = openQuotaBackupPostgresSchemas(t)
				} else {
					source, target = sqlitetest.Open(t), sqlitetest.Open(t)
				}
				rng := rand.New(rand.NewSource(seed))
				seedPortableGraph(t, source, rng)
				const localKey = "backup_webdav_config_v1"
				execBackupFixture(t, source, `INSERT INTO settings (key,value) VALUES (?,?)`, localKey, `"source-only"`)
				execBackupFixture(t, target, `INSERT INTO settings (key,value) VALUES (?,?)`, localKey, `"target-only"`)
				raw := exportBackupAll(t, source)
				tables, err := decodeBackupImportBodyFrom(raw)
				if err != nil {
					t.Fatal(err)
				}
				if _, present := tables[quotaReservationBackupTable]; present {
					t.Fatal("export included in-flight reservations")
				}
				for pass := 1; pass <= 2; pass++ {
					status, body := postBackupJSON(t, target, "/api/settings/backup/import", raw)
					if status != http.StatusOK {
						t.Fatalf("import %d: %d %s", pass, status, body)
					}
					for _, table := range []string{"sites", "accounts", "account_tokens", "token_routes", "route_channels", "downstream_api_keys", "downstream_quota_usage", "credential_refresh_families", "credential_refresh_aliases"} {
						query := `SELECT * FROM ` + table + ` ORDER BY 1`
						want, err := queryRowsErr(source, query)
						if err != nil || len(want) == 0 {
							t.Fatalf("source %s rows=%d: %v", table, len(want), err)
						}
						got, err := queryRowsErr(target, query)
						if err != nil || !reflect.DeepEqual(want, got) {
							t.Fatalf("pass %d: %s differs (source %d rows, target %d): %v", pass, table, len(want), len(got), err)
						}
					}
					prefs := readAllPersistedSettings(t, source)
					prefs[localKey] = `"target-only"`
					if !reflect.DeepEqual(prefs, readAllPersistedSettings(t, target)) {
						t.Fatalf("pass %d: portable or deployment-local settings changed", pass)
					}
					if countBackupFixtureRows(t, target, `SELECT COUNT(*) FROM downstream_quota_reservations`) != 0 {
						t.Fatalf("pass %d restored transient holds", pass)
					}
				}
			})
		}
	}
}

func seedPortableGraph(t *testing.T, db *store.DB, rng *rand.Rand) {
	t.Helper()
	const timestamp = "2026-01-01T01:02:03Z"
	var sites, routes []int64
	for i := range 2 + rng.Intn(3) {
		name := fmt.Sprintf("fixture-%d-%x", i, rng.Uint32())
		sites = append(sites, insertBackupFixtureID(t, db, `INSERT INTO sites (name,url,platform,created_at,updated_at) VALUES (?,?,'new-api',?,?)`, name, "https://"+name+".invalid", timestamp, timestamp))
		routes = append(routes, insertBackupFixtureID(t, db, `INSERT INTO token_routes (model_pattern) VALUES (?)`, name))
	}
	accountCount := 3 + rng.Intn(5)
	for i := 0; i < accountCount; i++ {
		name := fmt.Sprintf("fixture-user-%d-%x", i, rng.Uint32())
		account := insertBackupFixtureID(t, db, `INSERT INTO accounts (site_id,username,access_token,is_pinned) VALUES (?,?,?,?)`, sites[rng.Intn(len(sites))], name, "synthetic-"+name, rng.Intn(2) == 0)
		tokenCount := 1 + rng.Intn(3)
		for j := 0; j < tokenCount; j++ {
			token := insertBackupFixtureID(t, db, `INSERT INTO account_tokens (account_id,name,token,enabled) VALUES (?,?,?,?)`, account, fmt.Sprintf("%s-%d", name, j), fmt.Sprintf("fixture-%x", rng.Uint64()), rng.Intn(2) == 0)
			execBackupFixture(t, db, `INSERT INTO route_channels (route_id,account_id,token_id,priority,weight) VALUES (?,?,?,?,?)`, routes[rng.Intn(len(routes))], account, token, rng.Intn(7), 1+rng.Intn(100))
		}
		key := insertBackupFixtureID(t, db, `INSERT INTO downstream_api_keys (name,key) VALUES (?,?)`, name, "synthetic-key-"+name)
		execBackupFixture(t, db, `INSERT INTO downstream_quota_usage (key_id,event_key,occurred_at,requests,total_tokens,cost) VALUES (?,?,?,?,?,?)`, key, name, 1770000000000, 1+rng.Intn(9), rng.Intn(1000), float64(rng.Intn(100))/8)
		execBackupFixture(t, db, `INSERT INTO downstream_quota_reservations (reservation_id,key_id,window_start,window_end,requests,created_at) VALUES (?,?,1,2000000000000,?,1770000000000)`, name, key, 1+rng.Intn(7))
		const scope = `["codex","fixture-client"]`
		fp := store.OAuthRefreshFingerprint(scope, name)
		state, attempt := "active", ""
		if rng.Intn(2) == 0 {
			state, attempt = "uncertain", fmt.Sprintf("%032x", rng.Uint64())
		}
		execBackupFixture(t, db, `INSERT INTO credential_refresh_families (id,provider,current_fingerprint,state,attempt_id) VALUES (?,?,?,?,?)`, fp, scope, fp, state, attempt)
		execBackupFixture(t, db, `INSERT INTO credential_refresh_aliases (fingerprint,family_id) VALUES (?,?)`, fp, fp)
	}
	execBackupFixture(t, db, `INSERT INTO settings (key,value) VALUES (?,?), (?,?)`, "system_name", fmt.Sprintf(`"Example %x"`, rng.Uint32()), "proxy_first_byte_timeout_sec", fmt.Sprint(1+rng.Intn(100)))
}

func TestPropertyInvalidBackupIsAtomic(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := catalogTestDB(t, dialect, ":memory:")
			execBackupFixture(t, db, `INSERT INTO sites (name,url,platform) VALUES ('original','https://original.invalid','openai')`)
			rng := rand.New(rand.NewSource(1501))
			for i := 0; i < 40; i++ {
				candidate := map[string]any{"name": fmt.Sprintf("candidate-%d", i), "url": "https://example.invalid", "platform": "openai"}
				tables := map[string]any{"sites": []any{candidate}}
				envelope := map[string]any{"tables": tables}
				switch i % 10 {
				case 0:
					tables["sites"] = []any{candidate, map[string]any{"name": " ", "url": "https://example.invalid", "platform": "openai"}}
				case 1:
					tables["sites"] = []any{candidate, map[string]any{"name": "other", "url": "https://example.invalid", "platform": "openai", fmt.Sprintf("future%x", rng.Uint32()): true}}
				case 2:
					tables["downstream_quota_usage"] = []any{map[string]any{"requests": -1 - rng.Intn(1000)}}
				case 3:
					tables["downstream_quota_usage"] = []any{map[string]any{"occurred_at": 4102444800001 + rng.Int63n(10000)}}
				case 4:
					envelope["metadata"] = map[string]any{"version": fmt.Sprintf("%d.0", 2+rng.Intn(900))}
				case 5:
					tables["upstream_group_items"] = []any{map[string]any{"association_conditions": fmt.Sprintf(`[{"priority":1,"protocolOrder":[1],"future%x":true}]`, rng.Uint32())}}
				case 6:
					tables["upstream_channels"] = []any{map[string]any{"rate_limit": fmt.Sprintf(`{"rpm":-%d}`, 1+rng.Intn(999))}}
				case 7:
					tables["upstream_channels"] = []any{map[string]any{"stream_policy": fmt.Sprintf("future%x", rng.Uint32())}}
				case 8:
					tables["upstream_channels"] = []any{map[string]any{"request_config": fmt.Sprintf(`{"future%x":true}`, rng.Uint32())}}
				case 9:
					tables["downstream_api_keys"] = []any{map[string]any{"name": "fixture", "key": "sk-fixture", "access_policy": fmt.Sprintf(`{"quota":{"requests":-%d,"period":{"type":"all_time"}}}`, 1+rng.Intn(999))}}
				}
				if (i/10)%2 == 0 {
					envelope = map[string]any{"data": envelope}
				}
				raw, err := json.Marshal(envelope)
				if err != nil {
					t.Fatal(err)
				}
				for _, path := range []string{"/api/settings/backup/import/preview", "/api/settings/backup/import"} {
					status, body := postBackupJSON(t, db, path, raw)
					if status != http.StatusBadRequest {
						t.Errorf("case %d %s: got %d %s, want 400", i, path, status, body)
					}
				}
				if n := countBackupFixtureRows(t, db, `SELECT COUNT(*) FROM sites`); n != 1 {
					t.Fatalf("case %d left %d sites after rejected import", i, n)
				}
			}
		})
	}
}
