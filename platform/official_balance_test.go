package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	balanceKey = "sk-demo"
	cnyRow     = `{"currency":"CNY","total_balance":"14.50","granted_balance":"2.50","topped_up_balance":"12"}`
	usdRow     = `{"currency":"USD","total_balance":"-3.5","granted_balance":"0","topped_up_balance":"-3.50"}`
	deepReply  = `{"is_available":false,"balance_infos":[` + cnyRow + `]}`
	moonReply  = `{"code":0,"status":true,"scode":"0x0","data":{"available_balance":7.25,"voucher_balance":7.25,"cash_balance":-2}}`
)

// Exercise DoWithProxy and the production redirect policy. Only the transport
// for this fixture's proxy URL dials the local TLS listener, with its test CA.
func balanceFixture(t *testing.T, handler http.HandlerFunc) *ProxyConfig {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	transport := srv.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	proxyURL, _ := url.Parse(srv.URL)
	key := transportCacheKey(http.ProxyURL(proxyURL), false, true)
	transportCache.Store(key, transport)
	t.Cleanup(func() {
		transportCache.Delete(key)
		transport.CloseIdleConnections()
	})
	return &ProxyConfig{
		ProxyURL: srv.URL, UseUTLS: true, InsecureSkipTLS: true,
		CustomHeadersOverrideRequest: true, ClearanceCookie: "synthetic-cookie",
		CustomHeaders: map[string]string{"X-Private": "private", "Authorization": "wrong"},
	}
}

func TestOfficialBalanceDestinations(t *testing.T) {
	for _, tc := range []struct{ platform, site string }{
		{"openai", "not a url"},
		{"openai", "api.deepseek.com"},
		{"openai", "http://api.deepseek.com"},
		{"openai", "https://api.deepseek.com.example.test"},
		{"openai", "https://api.deepseeK.com"},
		{"openai", "https://api.deepseek.com."},
		{"openai", "https://api.deepseek.com:8443"},
		{"openai", "https://api.deepseek.com:"},
		{"openai", "https://api.moonshot.cn@example.test"},
		{"openai", "https://demo@api.moonshot.cn"},
		{"openai", "https://extra.api.moonshot.ai"},
		{"openai", "https://example.test/api.deepseek.com"},
		{"openai", "https://example.test?q=api.moonshot.cn"},
		{"openai", "https://api.moonshot.cn/v1?target=other"},
		{"openai", "https://api.deepseek.com/#host"},
		{"openai", "https://api.deepseek.com/%761"},
		{"openai", "https://api.deepseek.com/v1//"},
		{"openai", "https://api.deepseek.com/v1/../v1"},
		{"openai", "https://api.moonshot.ai/anthropic"},
		{"claude", "https://api.moonshot.ai/v1"},
		{"claude", "https://api.deepseek.com/anthropic/v1"},
		{"openai", "https://api.kimi.com/coding/v1"},
		{"openai", "https://api.moonshot.ai/coding/v1"},
		{"new-api", "https://api.deepseek.com/v1"},
		{"gemini", "https://api.moonshot.cn"},
	} {
		if SupportsOfficialBalance(tc.platform, tc.site) {
			t.Errorf("unexpected provider for %s %q", tc.platform, tc.site)
		}
	}
}

func TestOfficialBalanceHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, platform, site, wantURL, body string
		want                                float64
		conversion                          string
	}{
		{"dual", "claude", "https://API.DEEPSEEK.COM:443/anthropic/", "api.deepseek.com/user/balance",
			`{"is_available":false,"balance_infos":[` + usdRow + "," + cnyRow + `]}`, -1.5, `{"cny":14.5,"cnyPerUsd":7.25,"usd":-3.5}`},
		{"CNY", "openai", "https://api.deepseek.com/", "api.deepseek.com/user/balance",
			deepReply, 2, `{"cny":14.5,"cnyPerUsd":7.25}`},
		{"USD", "openai", "https://api.deepseek.com/v1", "api.deepseek.com/user/balance",
			`{"code":0,"is_available":true,"balance_infos":[` + usdRow + `]}`, -3.5, "null"},
		{"zero", "openai", "https://api.deepseek.com", "api.deepseek.com/user/balance",
			strings.Replace(deepReply, "14.50", "0", 1), 0, `{"cny":0,"cnyPerUsd":7.25}`},
		{"CN", "openai", "https://api.moonshot.cn/v1/", "api.moonshot.cn/v1/users/me/balance",
			moonReply, 1, `{"cny":7.25,"cnyPerUsd":7.25}`},
		{"international", "anthropic", "https://api.moonshot.ai/anthropic", "api.moonshot.ai/v1/users/me/balance",
			moonReply, 7.25, "null"},
		{"CN zero", "claude", "https://api.moonshot.cn/anthropic", "api.moonshot.cn/v1/users/me/balance",
			strings.ReplaceAll(moonReply, "7.25", "0"), 0, `{"cny":0,"cnyPerUsd":7.25}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			proxy := balanceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.TLS == nil || r.Method != http.MethodGet || r.Host+r.RequestURI != tc.wantURL {
					t.Errorf("unexpected request: %s %s%s", r.Method, r.Host, r.RequestURI)
				}
				if r.Header.Get("Authorization") != "Bearer "+balanceKey || r.Header.Get("Cookie") != "" || r.Header.Get("X-Private") != "" {
					t.Error("wrong key or inherited inference credentials")
				}
				_, _ = io.WriteString(w, tc.body)
			})
			provider := ResolveOfficialBalanceProvider(tc.platform, tc.site)
			if provider == nil || !SupportsOfficialBalance(tc.platform, tc.site) {
				t.Fatal("official provider not recognized")
			}
			info, err := provider.ReadBalance(t.Context(), " Bearer "+balanceKey+" ", proxy, 7.25)
			if err != nil || info == nil || info.Balance != tc.want || !info.BalanceOnly || calls.Load() != 1 {
				t.Fatalf("info=%+v err=%v calls=%d", info, err, calls.Load())
			}
			conversion, err := json.Marshal(info.BalanceConversion)
			if err != nil || string(conversion) != tc.conversion {
				t.Fatalf("conversion=%s err=%v, want %s", conversion, err, tc.conversion)
			}
			if !proxy.InsecureSkipTLS || proxy.CustomHeaders["X-Private"] != "private" {
				t.Fatal("mutated shared proxy configuration")
			}
		})
	}
}

func TestOfficialBalanceErrorsDoNotExposeSecretsOrFollowRedirects(t *testing.T) {
	provider := ResolveOfficialBalanceProvider("openai", "https://api.deepseek.com")
	for _, status := range []int{200, 204, 301, 302, 307, 308, 401, 403, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			var calls atomic.Int32
			proxy := balanceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) > 1 {
					t.Error("followed redirect or retried")
				}
				location := "/other"
				if status == 302 || status == 308 {
					location = "https://elsewhere.invalid/other"
				}
				w.Header().Set("Location", location+"?s="+balanceKey)
				w.WriteHeader(status)
				_, _ = io.WriteString(w, "private response "+balanceKey)
			})
			info, err := provider.ReadBalance(t.Context(), balanceKey, proxy, 7)
			if err == nil || info != nil || strings.Contains(err.Error(), balanceKey) || calls.Load() != 1 {
				t.Fatalf("info=%+v err=%v calls=%d", info, err, calls.Load())
			}
			if status != 200 && !strings.Contains(err.Error(), fmt.Sprintf("HTTP %d", status)) {
				t.Fatalf("missing status: %v", err)
			}
		})
	}
	proxyUser := url.UserPassword("demo", "private-proxy")
	badProxy := &ProxyConfig{ProxyURL: "http://" + proxyUser.String() + "@host:invalid"}
	if info, err := provider.ReadBalance(t.Context(), balanceKey, badProxy, 7); info != nil || err == nil || strings.Contains(err.Error(), "private-proxy") {
		t.Fatalf("proxy failure not sanitized: info=%+v err=%v", info, err)
	}
}

func TestOfficialBalanceFailsBeforeSending(t *testing.T) {
	provider := ResolveOfficialBalanceProvider("openai", "https://api.moonshot.ai")
	proxy := balanceFixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected network request") })
	for _, key := range []string{"", "  ", "sk-***", "sk-•", "session=private", "abc\r\nX-Key: private"} {
		if info, err := provider.ReadBalance(t.Context(), key, proxy, 7); info != nil || err == nil {
			t.Errorf("accepted invalid key, info=%+v", info)
		}
	}
	for _, rate := range []float64{-1, 0, .9999, 100.01, math.NaN(), math.Inf(1)} {
		if info, err := provider.ReadBalance(t.Context(), balanceKey, proxy, rate); info != nil || err == nil {
			t.Errorf("accepted invalid rate %g", rate)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if info, err := provider.ReadBalance(ctx, balanceKey, proxy, 7); info != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: info=%+v err=%v", info, err)
	}
}

func TestOfficialBalanceRejectsUnusableObservations(t *testing.T) {
	deep := ResolveOfficialBalanceProvider("openai", "https://api.deepseek.com")
	moon := ResolveOfficialBalanceProvider("openai", "https://api.moonshot.cn")
	replace := func(input, old, value string) string {
		t.Helper()
		if !strings.Contains(input, old) {
			t.Fatalf("missing fixture field %s", old)
		}
		return strings.Replace(input, old, value, 1)
	}
	for _, tc := range []struct {
		name     string
		provider OfficialBalanceProvider
		body     string
	}{
		{"malformed", deep, deepReply + "{}"},
		{"oversize", deep, deepReply + strings.Repeat(" ", platformJSONResponseBodyLimit)},
		{"empty object", deep, "{}"},
		{"error", deep, `{"error":{"message":"` + balanceKey + `"},` + deepReply[1:]},
		{"business error", deep, `{"code":1,` + deepReply[1:]},
		{"missing availability", deep, replace(deepReply, `"is_available":false,`, "")},
		{"missing wallets", deep, replace(deepReply, cnyRow, "")},
		{"duplicate", deep, replace(deepReply, cnyRow, cnyRow+","+cnyRow)},
		{"unknown currency", deep, replace(deepReply, "CNY", "EUR")},
		{"partial", deep, replace(deepReply, cnyRow, usdRow+","+replace(cnyRow, "14.50", ""))},
		{"nondecimal", deep, replace(deepReply, "14.50", "0x10")},
		{"invalid amount", deep, replace(deepReply, "14.50", "NaN")},
		{"numeric instead of string", deep, replace(deepReply, `"14.50"`, "0")},
		{"null grant", deep, replace(deepReply, `"2.50"`, "null")},
		{"invalid top-up", deep, replace(deepReply, `"12"`, `"1 USD"`)},
		{"overflow", deep, replace(deepReply, "14.50", strings.Repeat("9", 320))},
		{"invalid Moonshot code", moon, replace(moonReply, `"code":0`, `"code":123`)},
		{"missing code", moon, replace(moonReply, `"code":0,`, "")},
		{"failed status", moon, replace(moonReply, "true", "false")},
		{"blank scode", moon, replace(moonReply, "0x0", " ")},
		{"currency mismatch", moon, `{"currency":"USD",` + moonReply[1:]},
		{"data currency mismatch", moon, replace(moonReply, `"data":{`, `"data":{"currency":"USD",`)},
		{"null amount", moon, replace(moonReply, "7.25", "null")},
		{"missing amount", moon, replace(moonReply, `"available_balance":7.25,`, "")},
		{"string instead of number", moon, replace(moonReply, "7.25", `"0"`)},
		{"negative voucher", moon, replace(moonReply, `"voucher_balance":7.25`, `"voucher_balance":-1`)},
		{"missing cash", moon, replace(moonReply, `,"cash_balance":-2`, "")},
		{"overflow in cash", moon, replace(moonReply, "-2", "1e999")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := balanceFixture(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, tc.body)
			})
			info, err := tc.provider.ReadBalance(t.Context(), balanceKey, proxy, 7)
			if info != nil || err == nil || strings.Contains(err.Error(), balanceKey) {
				t.Fatalf("expected sanitized failure, got %+v err=%v", info, err)
			}
		})
	}
}
