package proxyhandler

import (
	"net/http"

	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/store"
)

func endpointRequestURL(r *http.Request, ctx *Ctx, selected *routing.SelectedChannel, upstreamPath, upstreamModel string, effectiveStream bool) (string, *store.DirectEndpoint) {
	upstreamBaseURL := selected.Site.URL
	if selected.Direct != nil {
		upstreamBaseURL = selected.Direct.BaseURL
	}
	upstreamURL := siteRequestURL(upstreamBaseURL, upstreamPath, upstreamModel, effectiveStream)
	var directEndpoint *store.DirectEndpoint
	if selected.Direct != nil && ctx != nil {
		var chosen *store.DirectEndpoint
		if wire := directProviderWireFromContext(r.Context()); wire != nil {
			chosen = wire.Endpoint
		}
		upstreamURL, directEndpoint = directRequestURL(selected.Direct, upstreamPath, upstreamModel, effectiveStream, chosen)
		if wire := directProviderWireFromContext(r.Context()); wire != nil && wire.DriverURL != "" {
			upstreamURL = wire.DriverURL
		}
	}
	return upstreamURL, directEndpoint
}

func prepareEndpointHeaders(w http.ResponseWriter, req, r *http.Request, selected *routing.SelectedChannel, proxyConfig *platform.ProxyConfig, directEndpoint *store.DirectEndpoint, upstreamPath, contentType, requestID string) (*platform.ProxyConfig, bool) {
	req.Header.Set("Content-Type", contentType)
	if isDirectVideoContentPath(upstreamPath) {
		query := req.URL.Query()
		if variant := r.URL.Query().Get("variant"); variant != "" {
			query.Set("variant", variant)
		}
		req.URL.RawQuery = query.Encode()
		for _, header := range []string{"Range", "If-Range", "Accept"} {
			copyHeaderIfAbsent(req.Header, r.Header, header)
		}
	}
	siteAuthHeader := siteNativeAPIKeyHeader(selected, upstreamPath)
	if siteAuthHeader != "" && selected.TokenValue != "" {
		// The native credential is a request header: an explicit site-wins
		// custom-header setting may replace it, just like other request headers.
		req.Header.Set(siteAuthHeader, selected.TokenValue)
	}
	// Native site credentials above honor the custom-header collision policy.
	// Client protocol headers fill gaps after site headers and identity; Bearer
	// and direct credentials below always use the selected token.
	applyProxyCustomHeaders(req, proxyConfig)
	applyClientProtocolHeaders(req, r.Header, upstreamPath)
	// The value of this header decides whether net/http transparently decodes
	// the answer, i.e. whether we can read the body we are about to bill for and
	// health-check — so it is never site/adapter configurable. Must run after
	// both header builders above (see stripUpstreamAcceptEncoding).
	if selected.Direct == nil {
		stripUpstreamAcceptEncoding(req, proxyConfig, selected.Site.ID, selected.Channel.ID)
	}
	directMessagesRequest := selected.Direct != nil && proxyPathIsMessages(upstreamPath)
	if directMessagesRequest && req.Header.Get("anthropic-version") == "" {
		req.Header.Set("anthropic-version", platform.ClaudeDefaultAnthropicVersion)
	}
	if selected.Direct != nil {
		req.Header.Del("x-api-key")
		req.Header.Del("x-goog-api-key")
		req.Header.Del("Authorization")
	}
	if selected.TokenValue != "" && (directEndpoint == nil || directEndpoint.Auth != store.DirectAuthNone) {
		useAPIKey := directMessagesRequest
		if directEndpoint != nil {
			useAPIKey = directEndpoint.Auth == store.DirectAuthAPIKey
		}
		if directEndpoint != nil && directEndpoint.Auth == store.DirectAuthGoogle {
			req.Header.Set("x-goog-api-key", selected.TokenValue)
		} else if useAPIKey {
			req.Header.Set("x-api-key", selected.TokenValue)
			req.Header.Del("Authorization")
		} else if siteAuthHeader == "" {
			req.Header.Set("Authorization", "Bearer "+selected.TokenValue)
		}
	}
	applyDirectProviderHeaders(req, directProviderWireFromContext(r.Context()))
	if selected.Direct != nil {
		if err := applyDirectRequestHeaderOperations(req, selected.Direct.ChannelID, directProviderWireFromContext(r.Context())); err != nil {
			writeJSONErrorWithRequest(w, http.StatusBadRequest, "Cannot apply selected channel request headers", "invalid_request_error", requestID)
			return nil, false
		}
		if wire := directProviderWireFromContext(r.Context()); wire != nil && wire.Driver != nil && directEndpoint != nil && directEndpoint.Auth != store.DirectAuthNone {
			if err := wire.Driver.ApplyAuthentication(req.Header, selected.TokenValue); err != nil {
				writeJSONErrorWithRequest(w, http.StatusServiceUnavailable, "Selected provider authentication is unavailable", "upstream_error", requestID)
				return nil, false
			}
		}
		// Custom headers were already applied before ordered operations. Do not
		// let the transport reinsert a header explicitly deleted by the channel.
		if proxyConfig != nil && selected.Direct.RequestConfig.Active() {
			configCopy := *proxyConfig
			configCopy.CustomHeaders = nil
			proxyConfig = &configCopy
		}
	}
	return proxyConfig, true
}
