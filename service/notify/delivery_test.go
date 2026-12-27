package notify

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
)

func TestNotificationAcknowledgement(t *testing.T) {
	cfg := &config.RuntimeSettings{
		FeishuEnabled: true, FeishuWebhook: "https://example.com/fixture",
		DingtalkEnabled: true, DingtalkWebhook: "https://example.com/fixture",
		WecomEnabled: true, WecomWebhook: "https://example.com/fixture",
		TelegramEnabled: true, TelegramBotToken: "synthetic", TelegramChatId: "1",
		WebhookEnabled: true, WebhookUrl: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=fixture",
	}
	for _, ch := range []Channel{&FeishuChannel{}, &WecomChannel{}, &DingtalkChannel{}, &WebhookChannel{}, &TelegramChannel{}} {
		t.Run(ch.Name(), func(t *testing.T) {
			for _, tc := range []struct {
				name, body string
				want       bool
			}{
				{"ok", `{"code":0,"errcode":0,"ok":true}`, true},
				{"missing", "{}", false}, {"invalid", "html", false}, {"null", `{"errcode":null,"code":null}`, false},
				{"rejected", `{"code":11,"errcode":11,"ok":false,"errmsg":"fixture-private","msg":"fixture-private"}`, false},
				{"oversize", `{"code":0,"errcode":0,"ok":true}` + strings.Repeat(" ", notifyMaxResponseBodySize), false},
			} {
				t.Run(tc.name, func(t *testing.T) {
					var captured []*http.Request
					cli := newTestClient(t, &captured, tc.body, 200)
					useTelegramTestClient(t, cli.Transport)
					err := ch.Send(cfg, "title", "body", "info", "time")
					if (err == nil) != tc.want || err != nil && strings.Contains(err.Error(), "fixture-private") || len(captured) != 1 {
						t.Errorf("bad acknowledgement, err=%v, calls=%d", err, len(captured))
					}
				})
			}
		})
	}
}

func TestNotifyRequestDoesNotEchoURLOrFollowRedirect(t *testing.T) {
	old := notifyHTTPClient
	t.Cleanup(func() { notifyHTTPClient = old })
	for _, status := range []int{0, 302, 307} {
		n := 0
		notifyHTTPClient = newNotifyHTTPClient()
		notifyHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			n++
			if status == 0 {
				return nil, errors.New("fixture transport failed")
			}
			code := status
			if n > 1 {
				code = 200
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Location": []string{"https://other.example/endpoint"}}, Body: io.NopCloser(strings.NewReader("")), Request: r}, nil
		})
		err := (&WebhookChannel{}).Send(&config.RuntimeSettings{WebhookEnabled: true, WebhookUrl: "https://example.com/hook?key=fixture-private"}, "fixture", "message", "info", "time")
		if err == nil || n != 1 || strings.Contains(err.Error(), "fixture-private") {
			t.Errorf("status %d: err=%v calls=%d", status, err, n)
		}
	}
}

func TestSMTPConfiguredAuthRequiresTLS(t *testing.T) {
	old := smtpDialContext
	t.Cleanup(func() { smtpDialContext = old })
	a, b := net.Pipe()
	defer b.Close()
	smtpDialContext = func(context.Context, string, string) (net.Conn, error) { return a, nil }
	sent := make(chan bool, 1)
	go func() {
		defer b.Close()
		_ = b.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = fmt.Fprint(b, "220 fixture ready\r\n")
		rd := bufio.NewReader(b)
		if _, err := rd.ReadString('\n'); err != nil {
			sent <- true
			return
		}
		_, _ = fmt.Fprint(b, "250 fixture\r\n")
		line, _ := rd.ReadString('\n')
		sent <- strings.HasPrefix(line, "MAIL") || strings.HasPrefix(line, "AUTH")
	}()
	err := (&SMTPChannel{}).Send(&config.RuntimeSettings{SmtpEnabled: true, SmtpHost: "smtp.example.com", SmtpPort: 587, SmtpUser: "fixture", SmtpPass: "fixture", SmtpFrom: "from@example.com", SmtpTo: "to@example.com"}, "test", "body", "info", "time")
	if <-sent || err == nil || !strings.Contains(err.Error(), "TLS") {
		t.Errorf("authentication silently downgraded: %v", err)
	}
}
