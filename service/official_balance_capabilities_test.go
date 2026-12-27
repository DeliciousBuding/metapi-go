package service

import "testing"

func TestAccountOverviewOfficialBalance(t *testing.T) {
	for _, tc := range []struct {
		name, platform, url, extra, token string
		want                              bool
	}{
		{"deepseek", "openai", "https://api.deepseek.com/v1", `{"credentialMode":"apikey"}`, "fixture", true},
		{"kimi", "claude", "https://api.moonshot.cn/anthropic", `{}`, "fixture", true},
		{"unrelated", "openai", "https://api.deepseek.com.example.org/v1", `{}`, "fixture", false},
		{"oauth", "openai", "https://api.deepseek.com", `{"oauth":{"provider":"other"}}`, "fixture", false},
		{"invalid config", "openai", "https://api.deepseek.com", `{`, "fixture", false},
		{"empty", "openai", "https://api.deepseek.com", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := enrichAccountOverviewRow(map[string]any{
				"sitePlatform": tc.platform, "siteUrl": tc.url, "extraConfig": tc.extra, "apiToken": tc.token,
			})
			caps := row["capabilities"].(AccountCapabilities)
			if caps.CanCheckin || caps.CanRefreshBalance != tc.want || caps.ProxyOnly == tc.want || row["credentialMode"] != "apikey" {
				t.Fatalf("capabilities=%+v, mode=%v", caps, row["credentialMode"])
			}
			if value, ok := row["apiToken"].(string); ok && value != "" {
				t.Fatal("credential in account overview")
			}
		})
	}
}
