package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/ssrf"
)

const (
	notifyHTTPTimeout         = 10 * time.Second
	notifyMaxResponseBodySize = 64 << 10
)

var notifyHTTPClient = newNotifyHTTPClient()

func newNotifyHTTPClient() *http.Client {
	return &http.Client{
		Timeout:   notifyHTTPTimeout,
		Transport: newNotifyHTTPTransport(),
		// A redirect can silently turn POST into GET or replay a message
		// to another recipient. Require the configured destination itself.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func newNotifyHTTPTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	return &http.Transport{
		Proxy: nil,
		// The guard resolves the host once, rejects any non-public answer
		// (including 0.0.0.0/8 non-zero addresses — audit L11) and pins the
		// checked IP, so a DNS answer cannot change between validation and
		// dial.
		DialContext:           ssrf.NewPublicOnlyDialContext(net.DefaultResolver, dialer.DialContext),
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: notifyHTTPTimeout,
		IdleConnTimeout:       30 * time.Second,
	}
}

func doNotifyRequest(req *http.Request) (*http.Response, error) {
	if err := validateNotifyRequestURL(req.URL); err != nil {
		return nil, err
	}
	resp, err := notifyHTTPClient.Do(req)
	if err != nil {
		return nil, notifyTransportError(err)
	}
	return resp, nil
}

// URL errors contain private webhook paths, signatures and query strings.
// Do not propagate provider-supplied error text to dispatch logs or the UI.
func notifyTransportError(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return context.DeadlineExceeded
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return errors.New("notification transport failed")
}

// Dedicated channels and auto-detected webhooks use the same acknowledgement.
func checkBotResponse(resp *http.Response, provider string) error {
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s response status %d", provider, resp.StatusCode)
	}
	data, err := readNotifyResponseBody(resp.Body)
	if err != nil {
		return fmt.Errorf("%s response read failed: %w", provider, err)
	}
	if provider == "webhook" {
		return nil // Generic webhooks have no response schema.
	}
	var ack struct {
		Code    *int  `json:"code"`
		ErrCode *int  `json:"errcode"`
		OK      *bool `json:"ok"`
	}
	if err := json.Unmarshal(data, &ack); err != nil {
		return fmt.Errorf("%s returned invalid JSON", provider)
	}
	if provider == "telegram" {
		if ack.OK == nil || !*ack.OK {
			return errors.New("telegram API rejected the message")
		}
		return nil
	}
	code := ack.ErrCode
	if provider == "feishu" {
		code = ack.Code
	}
	if code == nil {
		return fmt.Errorf("%s acknowledgement missing status code", provider)
	}
	if *code != 0 {
		return fmt.Errorf("%s webhook error %d", provider, *code)
	}
	return nil
}

func readNotifyResponseBody(body io.Reader) ([]byte, error) {
	limited := io.LimitReader(body, notifyMaxResponseBodySize+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, errors.New("incomplete response body")
	}
	if len(data) > notifyMaxResponseBodySize {
		return nil, fmt.Errorf("notification response body exceeds %d bytes", notifyMaxResponseBodySize)
	}
	return data, nil
}

func validateNotifyRequestURL(u *url.URL) error {
	if u == nil {
		return fmt.Errorf("notification URL is empty")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("notification URL scheme %q is not allowed", u.Scheme)
	}
	if u.Host == "" || u.User != nil {
		return fmt.Errorf("notification URL host is invalid")
	}
	if port := u.Port(); port != "" {
		if _, err := net.LookupPort("tcp", port); err != nil {
			return fmt.Errorf("notification URL port is invalid: %w", err)
		}
	}
	if !ssrf.IsForbiddenPublicHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("refusing notification request to unsafe host %q", u.Hostname())
}
