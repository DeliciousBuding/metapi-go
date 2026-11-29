package admin

import (
	"fmt"
	"math/rand"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestPropertyAdminWritesRejectInvalidInput(t *testing.T) {
	r, db := setupProxyURLReauthTest(t)
	RegisterImportedUpstreamRoutes(r, db)
	rng := rand.New(rand.NewSource(1511))
	const validSite = `{"name":"fixture","platform":"openai","url":"https://fixture.invalid"}`
	const validKey = `{"name":"fixture","key":"sk-fixture"}`
	const validSettings = `{"checkinEnabled":true}`
	type request struct{ method, path, body string }
	for _, entry := range []request{{"POST", "/api/sites", validSite}, {"POST", "/api/downstream-keys", validKey}, {"PUT", "/api/settings/runtime", validSettings}, {"PATCH", "/api/imported-upstreams/members/1", `{"priority":1}`}} {
		for i := 0; i < 12; i++ {
			var body string
			switch i % 4 {
			case 0:
				body = entry.body[:rng.Intn(len(entry.body))]
			case 1:
				body = entry.body + fmt.Sprintf(" %d", rng.Uint64())
			case 2:
				body = fmt.Sprintf("[%d]", rng.Uint32())
			case 3:
				body = " null\n"
			}
			rr := httptest.NewRecorder()
			req := httptest.NewRequest(entry.method, entry.path, strings.NewReader(body))
			r.ServeHTTP(rr, req)
			if rr.Code != 400 {
				t.Fatalf("%s case %d: %d %s", entry.path, i, rr.Code, rr.Body.String())
			}
		}
	}
	for i := 0; i < 12; i++ {
		issue := fmt.Sprintf("schema%d://host.invalid", rng.Uint32())
		whitespace := strings.Repeat(" \t", 1+rng.Intn(5))
		invalidType := []int{rng.Intn(999)}
		negative := -1 - rng.Intn(10000)
		for _, tc := range []struct {
			method, path string
			fields       map[string]any
		}{
			{"POST", "/api/sites", map[string]any{"name": whitespace, "url": "https://example.invalid"}},
			{"POST", "/api/sites", map[string]any{"name": "example", "url": "https://example.invalid", "maxConcurrency": negative}},
			{"POST", "/api/sites", map[string]any{"name": "example", "url": "https://example.invalid", "proxyUrl": issue}},
			{"POST", "/api/downstream-keys", map[string]any{"name": "k", "key": "sk-fixture", "allowedRouteIds": invalidType[0] + 1}},
			{"POST", "/api/downstream-keys", map[string]any{"name": "k", "key": "sk-fixture", "accessPolicy": map[string]any{"quota": map[string]any{"requests": negative, "period": map[string]any{"type": "all_time"}}}}},
			{"PUT", "/api/settings/runtime", map[string]any{"systemProxyUrl": invalidType}},
			{"PUT", "/api/settings/runtime", map[string]any{"checkinIntervalHours": 25 + rng.Intn(100)}},
			{"PATCH", "/api/imported-upstreams/members/1", map[string]any{"weight": int64(2147483648) + int64(rng.Uint32())}},
			{"PATCH", "/api/imported-upstreams/members/1", map[string]any{fmt.Sprintf("unknownCondition%x", rng.Uint32()): true}},
		} {
			rr := doProxyURLRequest(t, r, tc.method, tc.path, tc.fields, proxyURLReauthMasterToken)
			if rr.Code != 400 {
				t.Fatalf("%s %v: %d %s", tc.path, tc.fields, rr.Code, rr.Body.String())
			}
		}
	}
	for _, table := range []string{"sites", "downstream_api_keys", "settings"} {
		if countBackupFixtureRows(t, db, "SELECT COUNT(*) FROM "+table) != 0 {
			t.Fatalf("invalid write changed %s", table)
		}
	}
}

// Verify against both the live GET response and the reader used after restart.
func TestPropertyRuntimeSettingsRoundTrip(t *testing.T) {
	r, db := setupProxyURLReauthTest(t)
	rng := rand.New(rand.NewSource(1658))
	for i := 0; i < 20; i++ {
		proxy := fmt.Sprintf("%s://fixture.invalid:%d", []string{"http", "https", "socks5", "socks5h"}[i%4], 1+rng.Intn(65535))
		if i%5 == 0 {
			proxy = ""
		}
		timeout := 1 + rng.Intn(100)
		name := fmt.Sprintf("测试 \"%x\"", rng.Uint64())
		if i%7 == 0 {
			name = ""
		}
		rec := doProxyURLRequest(t, r, "PUT", "/api/settings/runtime", map[string]any{"systemName": name, "systemProxyUrl": proxy, "proxyFirstByteTimeoutSec": timeout}, proxyURLReauthMasterToken)
		if rec.Code != 200 {
			t.Fatalf("write %d: %d %s", i, rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings/runtime", nil))
		got := decodeProxyURLResponse(t, rec)
		if rec.Code != 200 || got["systemName"] != name || got["systemProxyUrl"] != proxy || got["proxyFirstByteTimeoutSec"] != float64(timeout) {
			t.Fatalf("read %d did not return saved settings", i)
		}
		rt := &config.RuntimeSettings{}
		store.ApplyRuntimeSettings(&config.Config{}, rt, readAllPersistedSettings(t, db))
		if rt.SystemName != name || rt.SystemProxyUrl != proxy || rt.ProxyFirstByteTimeoutSec != timeout {
			t.Fatalf("restart %d changed persisted settings", i)
		}
	}
}

func TestPropertyDownstreamKeyQuotaWritesKeepLimits(t *testing.T) {
	r, db := setupProxyURLReauthTest(t)
	const path = "/api/downstream-keys"
	create := doPostJSON(t, r, path, map[string]any{"name": "fixture", "key": "sk-quota-fixture", "maxCost": 12.5, "maxRequests": 99, "maxRpm": 4, "maxTpm": 60})
	if create.Code != 200 {
		t.Fatal(create.Body.String())
	}
	var id int64
	if err := db.Get(&id, `SELECT id FROM downstream_api_keys`); err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewSource(1513))
	for _, field := range []string{"maxRequests", "maxRpm", "maxTpm", "maxCost"} {
		bad := []any{true, []int{rng.Intn(99)}, map[string]int{"count": 1}, fmt.Sprintf("invalid%x", rng.Uint64())}
		if field != "maxCost" {
			bad = append(bad, int64(2147483648)+rng.Int63n(1<<30), rng.Float64()+1.1)
		}
		for _, v := range bad {
			patch := map[string]any{field: v}
			rr := doPutJSON(t, r, fmt.Sprintf("%s/%d", path, id), patch)
			if rr.Code != 400 {
				t.Fatalf("update %s=%v: got %d", field, v, rr.Code)
			}
			patch["name"] = "new"
			patch["key"] = "sk-quota-new"
			rr = doPostJSON(t, r, path, patch)
			if rr.Code != 400 {
				t.Fatalf("create %s=%v: got %d", field, v, rr.Code)
			}
		}
	}
	if countBackupFixtureRows(t, db, `SELECT COUNT(*) FROM downstream_api_keys`) != 1 || countBackupFixtureRows(t, db, `SELECT COUNT(*) FROM downstream_api_keys WHERE max_cost=12.5 AND max_requests=99 AND max_rpm=4 AND max_tpm=60`) != 1 {
		t.Fatal("invalid quota changed a stored limit or created a key")
	}
	// Updates use exact JSON names to distinguish an explicit clear from omission.
	// A differently cased unknown field must not override a supplied quota.
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("PUT", fmt.Sprintf("%s/%d", path, id), strings.NewReader(`{"maxRequests":73,"MaxRequests":null}`)))
	if rec.Code != 200 || countBackupFixtureRows(t, db, `SELECT COUNT(*) FROM downstream_api_keys WHERE max_requests=73`) != 1 {
		t.Fatalf("case-sensitive quota patch did not keep the requested limit: %d", rec.Code)
	}

}
