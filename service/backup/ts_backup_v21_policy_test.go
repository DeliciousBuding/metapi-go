package backup_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/service"
	backupsvc "github.com/deliciousbuding/metapi-go/service/backup"
)

const tsV21Current = `{
  "version":"2.1","timestamp":1,
  "accounts":{
    "sites":[{"id":1,"name":"fixture","platform":"new-api","url":"https://fixture.invalid","checkinPreset":"auto","maxConcurrency":0}],
    "accounts":[
      {"id":2,"siteId":1,"accessToken":"private-other","identityRevision":1},
      {"id":1,"siteId":1,"accessToken":"private-account","identityRevision":3}
    ],
    "accountTokens":[{"id":4,"accountId":1,"name":"private-name","token":"private-token","enabled":true,"identityStatus":"active",
      "accountIdentityRevision":3,"revision":8,"modelAllowlist":null}],
    "tokenRoutes":[{"id":1,"modelPattern":"fixture"}],
    "routeChannels":[{"id":7,"routeId":1,"accountId":1,"tokenId":4}]
  }
}`

func TestParseTSV21RejectsUnsupportedPolicy(t *testing.T) {
	for _, tc := range []struct{ name, from, to, field string }{
		{"quarantined", `"active"`, `"quarantined"`, "identityStatus"},
		{"disabled quarantine", `true,"identityStatus":"active"`, `false,"identityStatus":"quarantined"`, "identityStatus"},
		{"unknown status", `"active"`, `"private-status"`, "identityStatus"},
		{"null status", `"active"`, `null`, "identityStatus"},
		{"structured status", `"active"`, `{"x":"private-status"}`, "identityStatus"},
		{"stale", `"accountIdentityRevision":3`, `"accountIdentityRevision":1`, "accountIdentityRevision"},
		{"newer", `"accountIdentityRevision":3`, `"accountIdentityRevision":4`, "accountIdentityRevision"},
		{"missing token revision defaults to one", `"accountIdentityRevision":3,`, "", "accountIdentityRevision"},
		{"missing account revision defaults to one", `,"identityRevision":3`, "", "accountIdentityRevision"},
		{"null revision", `"identityRevision":3`, `"identityRevision":null`, "identityRevision"},
		{"string revision", `"accountIdentityRevision":3`, `"accountIdentityRevision":"3"`, "accountIdentityRevision"},
		{"fractional revision", `"accountIdentityRevision":3`, `"accountIdentityRevision":3.0000000000000001`, "accountIdentityRevision"},
		{"nonpositive version", `"revision":8`, `"revision":0`, "revision"},
		{"unsafe integer", `"revision":8`, `"revision":9007199254740992`, "revision"},
		{"orphan", `"id":4,"accountId":1`, `"id":4,"accountId":6`, "accountId"},
		{"rounded owner", `"id":4,"accountId":1`, `"id":4,"accountId":1.0000000000000001`, "accountId"},
		{"zero token id", `"id":4`, `"id":0`, "id"},
		{"missing owner id", `"id":1,"siteId":1`, `"siteId":1`, "id"},
		{"duplicate account", `"id":2`, `"id":1`, "id"},
		{"wrong route owner", `"accountId":1,"tokenId":4`, `"accountId":2,"tokenId":4`, "tokenId"},
		{"disabled wrong owner", `"accountId":1,"tokenId":4`, `"accountId":2,"tokenId":4,"enabled":false`, "tokenId"},
		{"tokenless orphan", `"accountId":1,"tokenId":4`, `"accountId":9`, "accountId"},
		{"missing route", `"routeId":1`, `"routeId":2`, "routeId"},
		{"missing route token", `"tokenId":4`, `"tokenId":5,"enabled":false`, "tokenId"},
		{"created disabled pending", `"enabled":true`, `"enabled":false,"source":"created_disabled","valueStatus":"masked_pending"`, "created_disabled"},
		{"created disabled masked", `"token":"private-token","enabled":true`, `"token":"private-***","enabled":false,"source":"created_disabled"`, "created_disabled"},
		{"masked pending", `"enabled":true`, `"enabled":true,"valueStatus":"masked_pending"`, "valueStatus"},
		{"masked credential", `"private-token"`, `"private-***"`, "token"},
		{"unknown value status", `"enabled":true`, `"enabled":true,"valueStatus":"private-status"`, "valueStatus"},
		{"restricted", `null`, `"[\"private-model\"]"`, "modelAllowlist"},
		{"deny all", `null`, `"[]"`, "modelAllowlist"},
		{"empty text", `null`, `""`, "modelAllowlist"},
		{"malformed", `null`, `"private-policy"`, "modelAllowlist"},
		{"array", `null`, `[]`, "modelAllowlist"},
		{"nontext", `null`, `false`, "modelAllowlist"},
		{"duplicate policy", `"modelAllowlist":null`, `"modelAllowlist":"[]","modelAllowlist":null`, "duplicate"},
		{"negative site limit", `"maxConcurrency":0`, `"maxConcurrency":-1`, "maxConcurrency"},
		{"null site limit", `"maxConcurrency":0`, `"maxConcurrency":null`, "maxConcurrency"},
		{"text site limit", `"maxConcurrency":0`, `"maxConcurrency":"1"`, "maxConcurrency"},
		{"boolean site limit", `"maxConcurrency":0`, `"maxConcurrency":true`, "maxConcurrency"},
		{"fractional site limit", `"maxConcurrency":0`, `"maxConcurrency":1.0000000000000001`, "maxConcurrency"},
		{"postgres integer overflow", `"maxConcurrency":0`, `"maxConcurrency":2147483648`, "maxConcurrency"},
		{"int64 overflow", `"maxConcurrency":0`, `"maxConcurrency":9223372036854775808`, "maxConcurrency"},
		{"disabled checkin", `"auto"`, `"none"`, "checkinPreset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := strings.Replace(tsV21Current, tc.from, tc.to, 1)
			parsed, err := backupsvc.ParseTSV21([]byte(raw))
			var input backupsvc.TSV21ClientError
			if parsed != nil || !errors.As(err, &input) || !strings.Contains(input.Message, tc.field) {
				t.Fatalf("want client error identifying %s, got %v", tc.field, err)
			}
			if strings.Contains(input.Message, "private-") {
				t.Fatal("client error leaked private input")
			}
		})
	}
}

func TestParseTSV21MaxConcurrencyUpperBound(t *testing.T) {
	raw := strings.Replace(tsV21Current, `"maxConcurrency":0`, `"maxConcurrency":2147483647`, 1)
	parsed, err := backupsvc.ParseTSV21([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Tables["sites"][0]["max_concurrency"]; got != int64(2147483647) {
		t.Fatalf("max_concurrency = %v, want 2147483647", got)
	}
}

func TestParseTSV21CurrentAndLegacyIdentity(t *testing.T) {
	for _, raw := range []string{
		tsV21Current,
		strings.NewReplacer(
			`"siteId":1,"accessToken":"private-account"`, `"siteId":1,"oauthProvider":"google","accessToken":"private-account"`,
			`"tokenId":4`, `"tokenId":null,"oauthRouteUnitId":1`,
		).Replace(tsV21Current),
		strings.NewReplacer(`"identityRevision":3`, `"identityRevision":1`, `"accountIdentityRevision":3,`, "").Replace(tsV21Current),
		strings.NewReplacer(`,"identityRevision":3`, "", `"accountIdentityRevision":3`, `"accountIdentityRevision":1`).Replace(tsV21Current),
	} {
		parsed, err := backupsvc.ParseTSV21([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.Warnings) != 0 || len(parsed.Tables["account_tokens"]) != 1 || parsed.Tables["account_tokens"][0]["enabled"] != true {
			t.Fatalf("expected current token without ignored policy fields, warnings = %v", parsed.Warnings)
		}
	}
}

func TestImportTSV21CreatedDisabledFullKeyStaysDisabledOnSync(t *testing.T) {
	db := setupBackupServiceTestDB(t)
	raw := strings.Replace(tsV21Current, `"enabled":true`, `"enabled":false,"source":"created_disabled"`, 1)
	if _, err := backupsvc.ImportTSV21(db, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	result, err := service.SyncTokensFromUpstream(db, 1, service.UpstreamTokenListing{
		Tokens:   []service.UpstreamAPIToken{{Name: "fixture", Key: "private-token", Enabled: true}},
		Complete: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := service.GetTokenByID(db, 4)
	if err != nil || token.Enabled || result.Created != 0 || result.Updated != 1 {
		t.Fatalf("expected one still-disabled token, created=%d updated=%d err=%v", result.Created, result.Updated, err)
	}
}

func TestParseTSV21NullEnabledFailsClosed(t *testing.T) {
	const raw = `{"version":"2.1","timestamp":1,"accounts":{
		"siteApiEndpoints":[{"id":1,"siteId":1,"url":"https://fixture.invalid","enabled":null}],
		"accounts":[{"id":1,"siteId":1,"accessToken":"fixture"}],
		"accountTokens":[{"id":1,"accountId":1,"name":"fixture","token":"fixture","enabled":null}],
		"tokenRoutes":[{"id":1,"modelPattern":"fixture","enabled":null}],
		"routeChannels":[{"id":1,"routeId":1,"accountId":1,"tokenId":1,"enabled":null}],
		"downstreamApiKeys":[{"name":"fixture","key":"fixture","enabled":null}]
	}}`
	parsed, err := backupsvc.ParseTSV21([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"site_api_endpoints", "account_tokens", "token_routes", "route_channels", "downstream_api_keys"} {
		if got := parsed.Tables[table][0]["enabled"]; got != false {
			t.Errorf("%s enabled=%v, want false", table, got)
		}
	}
}

func TestPreviewTSV21CannotAssumeMissingKeysOnReadFailure(t *testing.T) {
	db := setupBackupServiceTestDB(t)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	plan, err := backupsvc.PreviewTSV21(db, []byte(tsV21Current))
	var input backupsvc.TSV21ClientError
	if plan != nil || err == nil || errors.As(err, &input) {
		t.Fatalf("expected database error and no plan, got %v, %v", plan, err)
	}
}
