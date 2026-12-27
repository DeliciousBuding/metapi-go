package notify

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
)

// WebhookChannel sends notifications via webhook (WeCom/Feishu/generic).
type WebhookChannel struct{}

func (c *WebhookChannel) Name() string { return "webhook" }

func (c *WebhookChannel) Send(cfg *config.RuntimeSettings, title, message, level, timeFootnote string) error {
	if !cfg.WebhookEnabled || cfg.WebhookUrl == "" {
		return fmt.Errorf("webhook not configured")
	}

	isWeCom := isWeComBotWebhook(cfg.WebhookUrl)
	isFeishu := isFeishuBotWebhook(cfg.WebhookUrl)

	var body string
	if isWeCom {
		content := buildWeComText(title, message, level, timeFootnote)
		body = mustJSON(map[string]any{
			"msgtype": "text",
			"text":    map[string]string{"content": content},
		})
	} else if isFeishu {
		content := buildFeishuText(title, message, level, timeFootnote)
		body = mustJSON(map[string]any{
			"msg_type": "text",
			"content":  map[string]string{"text": content},
		})
	} else {
		now := time.Now()
		body = mustJSON(map[string]any{
			"title":     title,
			"message":   message,
			"level":     level,
			"timestamp": now.UTC().Format(time.RFC3339),
			"localTime": service.FormatLocalDateTime(now),
			"timeZone":  service.GetResolvedTimeZone(),
		})
	}

	req, err := http.NewRequest(http.MethodPost, cfg.WebhookUrl, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("webhook request build failed")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := doNotifyRequest(req)
	if err != nil {
		return fmt.Errorf("webhook request failed: %w", err)
	}
	defer resp.Body.Close()

	if isWeCom {
		return checkBotResponse(resp, "wecom")
	}
	if isFeishu {
		return checkBotResponse(resp, "feishu")
	}
	return checkBotResponse(resp, "webhook")
}

func isWeComBotWebhook(webhookURL string) bool {
	u, err := url.Parse(webhookURL)
	if err != nil {
		return false
	}
	return u.Hostname() == "qyapi.weixin.qq.com" && strings.Contains(u.Path, "/cgi-bin/webhook/send")
}

func isFeishuBotWebhook(webhookURL string) bool {
	u, err := url.Parse(webhookURL)
	if err != nil {
		return false
	}
	return (u.Hostname() == "open.feishu.cn" || u.Hostname() == "open.larksuite.com") &&
		strings.Contains(u.Path, "/open-apis/bot/v2/hook/")
}

func buildWeComText(title, message, level, timeFootnote string) string {
	const maxLen = 1900
	raw := fmt.Sprintf("[metapi][%s] %s\n\n%s\n\n%s", strings.ToUpper(level), title, message, timeFootnote)
	if len(raw) <= maxLen {
		return raw
	}
	return raw[:maxLen] + "\n...(truncated)"
}

func buildFeishuText(title, message, level, timeFootnote string) string {
	const maxLen = 3900
	raw := fmt.Sprintf("[metapi][%s] %s\n\n%s\n\n%s", strings.ToUpper(level), title, message, timeFootnote)
	if len(raw) <= maxLen {
		return raw
	}
	return raw[:maxLen] + "\n...(truncated)"
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
