package oauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Most token endpoints require HTTP 200 and return a raw error body on rejection.
// Device flows accept all 2xx responses; Codex exposes only a sanitized summary.
type tokenEndpoint struct {
	url       string
	headers   map[string]string
	accept2xx bool
	httpError func(int, []byte) error
}

func postOAuthForm(ctx context.Context, endpoint string, form url.Values, proxyURL *string) ([]byte, error) {
	device := tokenEndpoint{url: endpoint, accept2xx: true, httpError: func(status int, body []byte) error {
		return fmt.Errorf("xAI returned HTTP %d: %s", status, strings.TrimSpace(string(body)))
	}}
	return device.postForm(ctx, form, proxyURL)
}

func (ep tokenEndpoint) postForm(ctx context.Context, form url.Values, proxyURL *string) ([]byte, error) {
	refresh := form.Get("grant_type") == "refresh_token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ep.url, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, refreshPreparationFailure(refresh, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return ep.postOAuthToken(req, proxyURL, refresh)
}

func (ep tokenEndpoint) postJSON(ctx context.Context, body map[string]any, proxyURL *string) ([]byte, error) {
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", ep.url, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	refresh := body["grant_type"] == "refresh_token"
	return ep.postOAuthToken(req, proxyURL, refresh)
}

func (ep tokenEndpoint) postOAuthToken(req *http.Request, proxyURL *string, refresh bool) ([]byte, error) {
	req.Header.Set("Accept", "application/json")
	for name, value := range ep.headers {
		req.Header.Set(name, value)
	}
	resp, err := doRefreshHTTP(req, proxyURL, refresh)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	status := resp.StatusCode
	if status != http.StatusOK && !(ep.accept2xx && status >= 200 && status < 300) {
		body := readOAuthErrorResponseBody(resp.Body)
		var err error
		if ep.httpError == nil {
			err = errors.New(string(body))
		} else {
			err = ep.httpError(status, body)
		}
		return nil, refreshHTTPFailure(req.Context(), refresh, status, body, err)
	}
	body, err := readOAuthJSONResponseBody(resp.Body)
	if err != nil {
		return nil, successfulRefreshResponseError(refresh, "response read failed", err)
	}
	return body, nil
}

func decodeOAuthToken(body []byte, dest any, refresh bool, provider string) error {
	if err := json.Unmarshal(body, dest); err != nil {
		return successfulRefreshResponseError(refresh, "invalid payload", fmt.Errorf("%s token exchange returned invalid payload", provider))
	}
	return nil
}
