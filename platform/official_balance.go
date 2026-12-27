package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultBalanceCNYPerUSD is the fixed Metapi conversion default, not a live quote.
const DefaultBalanceCNYPerUSD = 7

// BalanceConversion retains the original amounts when conversion was necessary.
// A missing USD wallet is distinct from an observed USD wallet with a zero balance.
type BalanceConversion struct {
	CNY       float64  `json:"cny"`
	CNYPerUSD float64  `json:"cnyPerUsd"`
	USD       *float64 `json:"usd,omitempty"`
}

// OfficialBalanceProvider is a separate capability from dashboard GetBalance.
// Only the provider selected for the account's primary site receives its API key.
type OfficialBalanceProvider interface {
	ReadBalance(ctx context.Context, apiKey string, proxy *ProxyConfig, cnyPerUSD float64) (*BalanceInfo, error)
}

type officialBalanceProvider struct {
	endpoint string
	currency string // Moonshot reports one currency per origin. DeepSeek labels each wallet.
}

// SupportsOfficialBalance reports the site capability. The caller still has
// to verify that the account uses an API key, without granting check-in.
func SupportsOfficialBalance(platformName, baseURL string) bool {
	return ResolveOfficialBalanceProvider(platformName, baseURL) != nil
}

// ResolveOfficialBalanceProvider accepts only the corresponding OpenAI or
// Anthropic base paths. Never derive a billing URL from an inference path.
func ResolveOfficialBalanceProvider(platformName, baseURL string) OfficialBalanceProvider {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(baseURL, "?#") {
		return nil
	}
	path := strings.TrimSuffix(u.EscapedPath(), "/")
	switch NormalizePlatformAlias(platformName) {
	case "openai":
		if path != "" && path != "/v1" {
			return nil
		}
	case "claude":
		if path != "/anthropic" {
			return nil
		}
	default:
		return nil
	}
	// Escaping the authority before case folding excludes non-ASCII lookalikes.
	switch strings.TrimSuffix(strings.ToLower(url.PathEscape(u.Host)), ":443") {
	case "api.deepseek.com":
		return officialBalanceProvider{endpoint: "https://api.deepseek.com/user/balance"}
	case "api.moonshot.cn":
		return officialBalanceProvider{endpoint: "https://api.moonshot.cn/v1/users/me/balance", currency: "CNY"}
	case "api.moonshot.ai":
		return officialBalanceProvider{endpoint: "https://api.moonshot.ai/v1/users/me/balance", currency: "USD"}
	}
	return nil
}

var officialBearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func (p officialBalanceProvider) ReadBalance(ctx context.Context, apiKey string, proxy *ProxyConfig, cnyPerUSD float64) (*BalanceInfo, error) {
	if !(cnyPerUSD >= 1 && cnyPerUSD <= 100) {
		return nil, errors.New("invalid balance conversion rate")
	}
	key := stripBearerPrefix(apiKey)
	if !officialBearerToken.MatchString(key) {
		return nil, errors.New("missing or invalid balance API key")
	}
	ctx, cancel := context.WithTimeout(WithoutRequestRedirects(ctx), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	// Keep the resolved egress route, without inference headers, cookies or TLS exceptions.
	var route ProxyConfig
	if proxy != nil {
		route.ProxyURL, route.UseUTLS = proxy.ProxyURL, proxy.UseUTLS
	}
	resp, err := DoWithProxy(ctx, req, &route)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// Raw transport errors can include proxy credentials or a redirect URL.
		return nil, errors.New("official balance endpoint unreachable")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("official balance request failed (HTTP %d)", resp.StatusCode)
	}
	body, err := readPlatformResponseBody(resp.Body, platformJSONResponseBodyLimit)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("failed to read official balance response")
	}
	var result map[string]any
	if json.Unmarshal(body, &result) != nil || result == nil {
		return nil, errors.New("invalid official balance JSON")
	}
	code, present := result["code"]
	if result["error"] != nil || (present && code != float64(0)) {
		return nil, errors.New("official balance query rejected")
	}
	if p.currency != "" {
		return moonshotBalance(result, p.currency, cnyPerUSD)
	}
	return deepSeekBalance(result, cnyPerUSD)
}

func moonshotBalance(result map[string]any, currency string, rate float64) (*BalanceInfo, error) {
	data, _ := getMap(result, "data")
	scode, _ := getString(result, "scode")
	available, hasAvailable := getFloat(data, "available_balance")
	voucher, hasVoucher := getFloat(data, "voucher_balance")
	_, hasCash := getFloat(data, "cash_balance")
	if result["code"] != float64(0) || result["status"] != true || strings.TrimSpace(scode) == "" ||
		!hasAvailable || !hasCash || !hasVoucher || voucher < 0 {
		return nil, errors.New("invalid Moonshot balance response")
	}
	for _, fields := range []map[string]any{result, data} {
		if value, ok := fields["currency"]; ok && value != currency {
			return nil, errors.New("unexpected Moonshot balance currency")
		}
	}
	// Negative cash does not necessarily offset vouchers; available is authoritative.
	if currency == "USD" {
		return &BalanceInfo{Balance: available, BalanceOnly: true}, nil
	}
	return convertOfficialBalance(available, nil, rate)
}

var deepSeekDecimal = regexp.MustCompile(`^[+-]?[0-9]+(?:\.[0-9]+)?$`)

func deepSeekAmount(value any) (float64, bool) {
	s, _ := value.(string)
	s = strings.TrimSpace(s)
	if !deepSeekDecimal.MatchString(s) {
		return 0, false
	}
	amount, err := strconv.ParseFloat(s, 64)
	return amount, err == nil
}

func deepSeekBalance(result map[string]any, rate float64) (*BalanceInfo, error) {
	// is_available=false still carries a valid observation, including debt.
	_, hasAvailability := getBool(result, "is_available")
	rows, _ := result["balance_infos"].([]any)
	if !hasAvailability || len(rows) == 0 {
		return nil, errors.New("missing DeepSeek balance data")
	}
	var cny, usd *float64
	for _, item := range rows {
		row, _ := item.(map[string]any)
		total, hasTotal := deepSeekAmount(row["total_balance"])
		_, hasGranted := deepSeekAmount(row["granted_balance"])
		_, hasToppedUp := deepSeekAmount(row["topped_up_balance"])
		if !hasTotal || !hasGranted || !hasToppedUp {
			return nil, errors.New("invalid DeepSeek balance amount")
		}
		switch {
		case row["currency"] == "CNY" && cny == nil:
			cny = &total
		case row["currency"] == "USD" && usd == nil:
			usd = &total
		default:
			return nil, errors.New("unexpected or duplicate DeepSeek balance currency")
		}
	}
	if cny == nil {
		return &BalanceInfo{Balance: *usd, BalanceOnly: true}, nil
	}
	return convertOfficialBalance(*cny, usd, rate)
}

func convertOfficialBalance(cny float64, usd *float64, rate float64) (*BalanceInfo, error) {
	balance := cny / rate
	if usd != nil {
		balance += *usd
	}
	if math.IsInf(balance, 0) || math.IsNaN(balance) {
		return nil, errors.New("official balance conversion out of range")
	}
	return &BalanceInfo{
		Balance: balance, BalanceOnly: true,
		BalanceConversion: &BalanceConversion{CNY: cny, USD: usd, CNYPerUSD: rate},
	}, nil
}
