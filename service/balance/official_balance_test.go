package balance

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

type officialBalanceReader func(context.Context, string, *platform.ProxyConfig, float64) (*platform.BalanceInfo, error)

func (f officialBalanceReader) ReadBalance(ctx context.Context, key string, proxy *platform.ProxyConfig, rate float64) (*platform.BalanceInfo, error) {
	return f(ctx, key, proxy, rate)
}

func TestOfficialBalanceAPIKeyAndProxy(t *testing.T) {
	key, siteKey := "sk-account", "sk-site"
	siteProxy := "http://site-proxy.invalid"
	for _, tc := range []struct{ name, accessToken, extra, wantProxy string }{
		{"api token only", "", "{}", siteProxy},
		{"legacy mirrored", key, "", siteProxy},
		{"explicit API key", "session-secret", `{"credentialMode":"apikey","proxyUrl":"http://account-proxy.invalid"}`, "http://account-proxy.invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aws := &service.AccountWithSite{
				Account: store.Account{APIToken: &key, AccessToken: tc.accessToken, ExtraConfig: &tc.extra},
				Site:    store.Site{Platform: "openai", URL: "https://api.deepseek.com/v1", ProxyURL: &siteProxy, APIKey: &siteKey},
			}
			want := &platform.BalanceInfo{Balance: 6, BalanceOnly: true, BalanceConversion: &platform.BalanceConversion{CNY: 42, CNYPerUSD: 7}}
			calls := 0
			provider := officialBalanceReader(func(ctx context.Context, got string, proxy *platform.ProxyConfig, rate float64) (*platform.BalanceInfo, error) {
				calls++
				if got != key || rate != 7 || proxy == nil || proxy.ProxyURL != tc.wantProxy {
					t.Error("incorrect key, rate or proxy route")
				}
				return want, nil
			})
			info, err := readOfficialAPIKeyBalance(t.Context(), &config.Config{}, aws, provider)
			if err != nil || info != want || calls != 1 {
				t.Fatalf("info=%+v err=%v calls=%d", info, err, calls)
			}
		})
	}
}

func TestReadOfficialBalanceNoCredentialFallback(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("unexpected balance request")
	}))
	defer proxy.Close()
	key, masked, blank := "sk-demo", "sk-mask***", " "
	apiKeyMode, sessionMode := `{"credentialMode":"apikey"}`, `{"credentialMode":"session"}`
	oauth, legacyOAuth, malformed := "codex", `{"oauth":{"provider":"codex"}}`, `{"oauth":`
	for _, tc := range []struct {
		name    string
		account store.Account
		wantErr bool
	}{
		{"disabled", store.Account{Status: "disabled", APIToken: &key}, false},
		{"session", store.Account{AccessToken: "session", APIToken: &key}, false},
		{"explicit session", store.Account{AccessToken: key, APIToken: &key, ExtraConfig: &sessionMode}, false},
		{"oauth", store.Account{OAuthProvider: &oauth, APIToken: &key, ExtraConfig: &apiKeyMode}, false},
		{"legacy oauth", store.Account{APIToken: &key, ExtraConfig: &legacyOAuth}, false},
		{"malformed config", store.Account{APIToken: &key, ExtraConfig: &malformed}, true},
		{"missing", store.Account{AccessToken: "session", ExtraConfig: &apiKeyMode}, true},
		{"blank", store.Account{APIToken: &blank}, true},
		{"masked", store.Account{APIToken: &masked}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			aws := &service.AccountWithSite{
				Account: tc.account,
				Site:    store.Site{Platform: "claude", URL: "https://api.moonshot.cn/anthropic", ProxyURL: &proxy.URL, APIKey: &key},
			}
			info, official, err := ReadOfficialBalance(t.Context(), &config.Config{}, aws)
			if official != tc.wantErr || info != nil || (err != nil) != tc.wantErr || err != nil && strings.Contains(err.Error(), "sk-") {
				t.Fatalf("info=%+v official=%t err=%v", info, official, err)
			}
		})
	}
	aws := &service.AccountWithSite{
		Account: store.Account{APIToken: &key},
		Site:    store.Site{Platform: "openai", URL: "https://api.deepseek.com.example.test/v1", ProxyURL: &proxy.URL},
	}
	if info, official, err := ReadOfficialBalance(t.Context(), nil, aws); info != nil || official || err != nil {
		t.Fatalf("unrelated site: info=%+v official=%t err=%v", info, official, err)
	}
	aws.Site.URL = "https://api.deepseek.com/v1"
	aws.Site.Status = "disabled"
	if info, official, err := ReadOfficialBalance(t.Context(), nil, aws); info != nil || official || err != nil {
		t.Fatalf("disabled site: info=%+v official=%t err=%v", info, official, err)
	}
}

func TestReadOfficialBalanceConnectFailureAndCancellation(t *testing.T) {
	var calls atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodConnect || r.Host != "api.moonshot.ai:443" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected tunnel destination or credentials exposed to proxy")
		}
		http.Error(w, "private proxy message", http.StatusBadGateway)
	}))
	defer proxy.Close()
	key := "sk-demo"
	aws := &service.AccountWithSite{
		Account: store.Account{APIToken: &key},
		Site:    store.Site{Platform: "openai", URL: "https://api.moonshot.ai/v1", ProxyURL: &proxy.URL},
	}
	info, official, err := ReadOfficialBalance(t.Context(), &config.Config{}, aws)
	if info != nil || !official || err == nil || strings.Contains(err.Error(), "private") || calls.Load() != 1 {
		t.Fatalf("info=%+v official=%t err=%v calls=%d", info, official, err, calls.Load())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	info, official, err = ReadOfficialBalance(ctx, nil, aws)
	if info != nil || !official || !errors.Is(err, context.Canceled) || calls.Load() != 1 {
		t.Fatalf("canceled: info=%+v official=%t err=%v calls=%d", info, official, err, calls.Load())
	}
}
