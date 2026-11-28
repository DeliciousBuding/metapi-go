package backup

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

func magpieEndpoints(p MagpieSourceProvider) (store.DirectEndpoints, int, []string, []string) {
	var out store.DirectEndpoints
	mask := 0
	var reasons, residuals []string
	add := func(base, suffix, auth string, modelPath bool, protocol int) {
		if base == "" {
			return
		}
		endpoint, err := buildMagpieEndpoint(base, suffix, auth, modelPath)
		if err != nil {
			reasons = append(reasons, "endpoint_url_invalid")
			return
		}
		switch protocol {
		case store.DirectProtocolChat:
			out.Chat = endpoint
		case store.DirectProtocolResponses:
			out.Responses = endpoint
		case store.DirectProtocolMessages:
			out.Messages = endpoint
		case store.DirectProtocolGemini:
			out.Gemini = endpoint
		}
		mask |= protocol
	}
	add(strings.TrimRight(p.Chat, "/"), "/chat/completions", store.DirectAuthBearer, false, store.DirectProtocolChat)
	add(strings.TrimRight(p.Responses, "/"), "/responses", store.DirectAuthBearer, false, store.DirectProtocolResponses)
	add(magpieAnthropicBase(p.Anthropic), "/v1/messages", store.DirectAuthAPIKey, false, store.DirectProtocolMessages)
	add(magpieGeminiBase(p.Gemini), "", store.DirectAuthGoogle, true, store.DirectProtocolGemini)
	if mask == 0 {
		reasons = append(reasons, "provider_endpoint_missing")
	}
	if p.Anthropic != "" && !strings.HasSuffix(strings.ToLower(hostOf(p.Anthropic)), "anthropic.com") {
		residuals = append(residuals, "anthropic_relay_bearer_header_not_imported")
	}
	var checked store.DirectEndpoints
	encoded, _ := json.Marshal(out)
	if err := checked.Scan(encoded); err != nil {
		return store.DirectEndpoints{}, 0, []string{"endpoint_configuration_invalid"}, residuals
	}
	return checked, mask, uniquifyReasons(reasons), residuals
}

func buildMagpieEndpoint(base, suffix, auth string, modelPath bool) (*store.DirectEndpoint, error) {
	full := strings.TrimRight(strings.TrimSpace(base), "/") + suffix
	u, err := url.Parse(full)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" || u.RawQuery != "" {
		return nil, errors.New("invalid endpoint URL")
	}
	if service.IsForbiddenSiteTargetURL(full) {
		return nil, errors.New("forbidden endpoint target")
	}
	return &store.DirectEndpoint{URL: full, Auth: auth, ModelPath: modelPath}, nil
}

func magpieChannelBase(endpoints store.DirectEndpoints) string {
	for _, endpoint := range []*store.DirectEndpoint{endpoints.Chat, endpoints.Responses, endpoints.Messages, endpoints.Gemini} {
		if endpoint == nil || endpoint.URL == "" {
			continue
		}
		base := endpoint.URL
		for _, suffix := range []string{"/chat/completions", "/responses", "/v1/messages"} {
			if cut, ok := strings.CutSuffix(base, suffix); ok {
				base = cut
				break
			}
		}
		return strings.TrimRight(base, "/")
	}
	return ""
}

func magpieAnthropicBase(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	for _, suffix := range []string{"/v1/messages", "/v1"} {
		if cut, ok := strings.CutSuffix(base, suffix); ok && strings.Contains(cut, "://") && len(cut) > len("https://") {
			return cut
		}
	}
	return base
}

func magpieGeminiBase(raw string) string {
	base := strings.TrimRight(strings.TrimSpace(raw), "/")
	if base == "" {
		return ""
	}
	if !strings.Contains(base, "://") {
		base = "https://" + base
	}
	if u, err := url.Parse(base); err == nil && u.Host != "" && strings.Trim(u.Path, "/") == "" {
		return base + "/v1beta"
	}
	return base
}

func magpieProxy(p MagpieSourceProvider) (bool, string, string) {
	proxy := strings.TrimSpace(p.Proxy)
	if proxy == "" {
		return true, "", ""
	}
	if proxy == "direct" {
		return false, "", ""
	}
	if !strings.Contains(proxy, "://") {
		proxy = "http://" + proxy
	}
	u, err := url.Parse(proxy)
	if err != nil || u.Host == "" {
		return false, "", "proxy_url_invalid"
	}
	switch u.Scheme {
	case "http", "https", "socks5":
	default:
		return false, "", "proxy_url_invalid"
	}
	return false, proxy, ""
}

func magpieCustomHeaders(headers map[string]string) (string, []string) {
	var out []importHeader
	var residuals []string
	for _, key := range sortedStringKeys(headers) {
		value := headers[key]
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "authorization", "x-api-key", "x-goog-api-key":
			residuals = append(residuals, "auth_override_headers_not_imported")
			continue
		}
		if !validHTTPHeaderName(key) || strings.ContainsAny(value, "\r\n") {
			residuals = append(residuals, "invalid_custom_headers_not_imported")
			continue
		}
		out = append(out, importHeader{Key: key, Value: value})
	}
	if len(out) == 0 {
		return "[]", residuals
	}
	encoded, _ := json.Marshal(out)
	return string(encoded), residuals
}

func validHTTPHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r > 127 || !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", r)) {
			return false
		}
	}
	return true
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}
