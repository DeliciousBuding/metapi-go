package proxyhandler

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/deliciousbuding/metapi-go/handler/shared"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/store"
	messages "github.com/deliciousbuding/metapi-go/transform/anthropic/messages"
)

// endpointAttempt carries the selected channel and its final retry limits into
// both the transport-error and upstream-response paths.
type endpointAttempt struct {
	cfg                          *UpstreamConfig
	ctx                          *Ctx
	selected                     *routing.SelectedChannel
	upstreamModel                string
	upstreamPath                 string
	requestID                    string
	retry                        int
	maxRetries                   int
	isLastEndpoint               bool
	disableCrossProtocolFallback bool
	startedAt                    time.Time
}

func (a endpointAttempt) transportFailure(w http.ResponseWriter, r *http.Request, err error, upstreamURL string, firstByteTimeoutMs, latencyMs int64, firstByteLatencyMs *int64, effectiveStream bool) (bool, *pendingUpstreamFailure, bool) {
	// Downstream client cancellation while waiting for upstream headers:
	// never trigger cross-protocol fallback, never poison channel health,
	// and record 499 + client_cancelled consistently across all endpoints.
	if r.Context().Err() != nil {
		reason := "Client canceled request"
		if proxy.IsDirectMediaPath(a.upstreamPath) {
			reason = "Client canceled media request"
		}
		writeFailureProxyLog(context.WithoutCancel(r.Context()), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, 499, effectiveStream, directMediaFailureUsage(err), a.retry, a.requestID, reason)
		w.WriteHeader(499)
		observeProxyTerminal(a.ctx, shared.OutcomeClientError, effectiveStream, time.Since(a.startedAt))
		return true, nil, false
	}
	// First-byte timeout: continue to next protocol when allowed; do not poison.
	if a.ctx.expiredBeforeHeaders(err, firstByteTimeoutMs) {
		err = proxy.ErrObservedFirstByteTimeout
	}
	if proxy.IsObservedFirstByteTimeoutError(err) {
		slog.Debug("upstream first-byte timeout",
			"url", upstreamURL,
			"model", a.upstreamModel,
			"channel_id", a.selected.Channel.ID,
			"first_byte_timeout_ms", firstByteTimeoutMs,
			"is_last_endpoint", a.isLastEndpoint,
			"request_id", a.requestID,
			"retry", a.retry,
		)
		if shouldContinueEndpointFallback(http.StatusRequestTimeout, err.Error(), a.isLastEndpoint, a.disableCrossProtocolFallback, endpointFailureFirstByteTimeout) {
			a.ctx.armRetryBudget()
			writeFailureProxyLog(r.Context(), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, http.StatusRequestTimeout, effectiveStream, ParsedUsage{Source: usageSourceUnknown}, a.retry, a.requestID, truncateErrText(err.Error()))
			return false, nil, true
		}
		// Terminal for this channel attempt.
		errText := err.Error()
		recordUpstreamFailure(r.Context(), a.cfg, a.selected, a.upstreamModel, 0, errText)
		writeFailureProxyLog(r.Context(), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, http.StatusRequestTimeout, effectiveStream, directMediaFailureUsage(err), a.retry, a.requestID, errText)
		if a.retry < a.maxRetries && proxy.ShouldRetryProxyRequest(408, errText) {
			return false, jsonPendingUpstreamFailure(http.StatusRequestTimeout, "Upstream first-byte timeout", "upstream_error"), false
		}
		writeJSONErrorWithRequest(w, http.StatusRequestTimeout, "Upstream first-byte timeout", "upstream_error", a.requestID)
		observeProxyTerminal(a.ctx, shared.OutcomeTimeout, effectiveStream, time.Since(a.startedAt))
		return true, nil, false
	}
	slog.Warn("upstream request failed",
		"err", err, "url", upstreamURL, "model", a.upstreamModel,
		"channel_id", a.selected.Channel.ID, "request_id", a.requestID, "retry", a.retry)
	errText := err.Error()
	// Transport-level failures go through the same single decision function
	// (and therefore the same same-site abort policy) as HTTP/content
	// failures; the historical bare check let them bypass the abort policy.
	if shouldContinueEndpointFallback(http.StatusBadGateway, errText, a.isLastEndpoint, a.disableCrossProtocolFallback, classifyEndpointTransportFailure(err)) {
		// Network error may still be protocol-local; allow next endpoint without poison.
		writeFailureProxyLog(r.Context(), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, http.StatusBadGateway, effectiveStream, ParsedUsage{Source: usageSourceUnknown}, a.retry, a.requestID, truncateErrText(errText))
		return false, nil, true
	}
	recordUpstreamFailure(r.Context(), a.cfg, a.selected, a.upstreamModel, 0, errText)
	writeFailureProxyLog(r.Context(), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, http.StatusBadGateway, effectiveStream, directMediaFailureUsage(err), a.retry, a.requestID, errText)
	if a.retry < a.maxRetries {
		return false, jsonPendingUpstreamFailure(http.StatusBadGateway, "Upstream request failed", "upstream_error"), false
	}
	writeJSONErrorWithRequest(w, 502, "Upstream request failed", "upstream_error", a.requestID)
	observeProxyTerminal(a.ctx, shared.OutcomeUpstreamError, effectiveStream, time.Since(a.startedAt))
	return true, nil, false
}

func (a endpointAttempt) relayResponse(w http.ResponseWriter, r *http.Request, resp *http.Response, latencyMs int64, firstByteLatencyMs *int64, effectiveStream, expectStreamUsage bool, bridgeOptions messages.Options) (bool, *pendingUpstreamFailure, bool) {
	// Provider-forced and policy-required streams finish before any JSON output.
	// Their observed usage is retained through the ordinary accounting path.
	var aggregatedUsage *ParsedUsage
	if wire := directProviderWireFromContext(r.Context()); wire != nil && (wire.Profile == "codex" || wire.Profile == "codex-image" || wire.AggregateStream) && !a.ctx.IsStream && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var collected []byte
		var usage ParsedUsage
		var aggregateErr error
		if wire.Profile == "codex-image" {
			collected, usage, aggregateErr = collectDirectCodexImagesResponse(resp, a.startedAt, a.upstreamPath)
		} else if wire.AggregateStream && wire.Profile != "codex" {
			collected, usage, aggregateErr = collectDirectPolicyResponse(r.Context(), resp, a.startedAt, a.upstreamPath)
		} else {
			collected, usage, aggregateErr = collectDirectCodexResponse(r.Context(), resp, a.startedAt)
		}
		latencyMs = time.Since(a.startedAt).Milliseconds()
		if aggregateErr != nil {
			if (wire.Profile == "codex-image" || wire.AggregateStream) && r.Context().Err() != nil {
				reason := "Client canceled media request"
				if wire.AggregateStream {
					reason = "Client canceled request"
				}
				writeFailureProxyLog(context.WithoutCancel(r.Context()), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, 499, false, usage, a.retry, a.requestID, reason)
				w.WriteHeader(499)
				observeProxyTerminal(a.ctx, shared.OutcomeClientError, false, time.Since(a.startedAt))
				return true, nil, false
			}
			reason := "Cannot aggregate upstream Codex response: " + aggregateErr.Error()
			if wire.AggregateStream {
				reason = "Cannot aggregate upstream response: " + aggregateErr.Error()
			}
			if channelPluginExecutionFailure(aggregateErr) {
				reason = "Cannot execute selected channel response plugin"
			}
			recordUpstreamFailure(r.Context(), a.cfg, a.selected, a.upstreamModel, http.StatusBadGateway, reason)
			writeFailureProxyLog(r.Context(), a.cfg, a.selected, a.ctx, a.upstreamModel, a.upstreamPath, latencyMs, firstByteLatencyMs, http.StatusBadGateway, false, usage, a.retry, a.requestID, reason)
			writeJSONErrorWithRequest(w, http.StatusBadGateway, reason, "upstream_error", a.requestID)
			observeProxyTerminal(a.ctx, shared.OutcomeUpstreamError, false, time.Since(a.startedAt))
			return true, nil, false
		}
		aggregatedUsage = &usage
		resp.Body = io.NopCloser(bytes.NewReader(collected))
		resp.Header.Set("Content-Type", "application/json")
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.Header.Del("ETag")
		effectiveStream = false
	}
	// Step 9: Handle response
	if proxy.IsDirectMediaPath(a.upstreamPath) && resp.StatusCode >= 200 && resp.StatusCode < 300 && resp.StatusCode != http.StatusNoContent {
		if isDirectVideoContentPath(a.upstreamPath) {
			effectiveStream = true
		} else if bit := proxy.DirectProtocolForPath(a.upstreamPath); bit != store.DirectProtocolVideo && !isNativeJSONProtocol(bit) {
			effectiveStream = !isJSONMediaResponse(resp.Header)
		}
	}
	if effectiveStream && a.selected.Direct != nil && a.ctx.videoTask != nil && isDirectVideoContentPath(a.upstreamPath) && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		a.ctx.videoUsageVerified = true
		if _, err := accountDirectVideoUsage(r.Context(), a.ctx, a.selected, directNativeVideoResponseUsage(resp)); err != nil {
			resp.Body.Close()
			writeJSONErrorWithRequest(w, 503, err.Error(), "upstream_error", a.requestID)
			return true, nil, false
		}
	}
	reply := endpointReply{
		response:           resp,
		startedAt:          a.startedAt,
		latencyMs:          latencyMs,
		firstByteLatencyMs: firstByteLatencyMs,
		aggregatedUsage:    aggregatedUsage,
		effectiveStream:    effectiveStream,
		expectStreamUsage:  expectStreamUsage,
		bridgeOptions:      bridgeOptions,
	}
	return reply.relay(w, r, a.ctx, a.cfg, a.selected, a.upstreamModel, a.upstreamPath,
		a.retry, a.maxRetries, a.isLastEndpoint, a.disableCrossProtocolFallback, a.requestID)
}

type endpointReply struct {
	response           *http.Response
	startedAt          time.Time
	latencyMs          int64
	firstByteLatencyMs *int64
	aggregatedUsage    *ParsedUsage
	effectiveStream    bool
	expectStreamUsage  bool
	bridgeOptions      messages.Options
}
