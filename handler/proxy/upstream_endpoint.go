package proxyhandler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/deliciousbuding/metapi-go/handler/shared"

	"github.com/deliciousbuding/metapi-go/proxy"

	messages "github.com/deliciousbuding/metapi-go/transform/anthropic/messages"
)

type endpointRequest struct {
	body              []byte
	contentType       string
	stream            bool
	expectStreamUsage bool
	bridgeOptions     messages.Options
}

// send runs a prepared candidate. cont requests another protocol on this channel.
func (a endpointAttempt) send(w http.ResponseWriter, r *http.Request, payload endpointRequest) (finished bool, nextPending *pendingUpstreamFailure, cont bool) {
	ctx, cfg, selected := a.ctx, a.cfg, a.selected
	upstreamPath, upstreamModel := a.upstreamPath, a.upstreamModel
	if a.requestID == "" {
		a.requestID = proxy.RequestIDFromContext(r.Context())
	}
	if err := validateVideoTaskSelection(ctx, selected, upstreamPath); err != nil {
		writeJSONErrorWithRequest(w, 503, err.Error(), "upstream_error", a.requestID)
		return true, nil, false
	}
	upstreamURL, directEndpoint := endpointRequestURL(r, ctx, selected, upstreamPath, upstreamModel, payload.stream)
	a.startedAt = time.Now()
	firstByteTimeoutMs := ctx.remaining(a.firstByteTimeoutMs)

	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, bytesReader(payload.body))
	if err != nil {
		slog.Warn("upstream request construction failed",
			"err", err, "url", upstreamURL, "model", upstreamModel,
			"request_id", a.requestID, "retry", a.retry)
		if shouldContinueEndpointFallback(http.StatusBadGateway, err.Error(), a.isLastEndpoint, a.disableCrossProtocolFallback, endpointFailureTransport) {
			return false, nil, true
		}
		if a.retry < a.maxRetries {
			return false, jsonPendingUpstreamFailure(http.StatusBadGateway, "Upstream request failed", "upstream_error"), false
		}
		writeJSONErrorWithRequest(w, 502, "Upstream request failed", "upstream_error", a.requestID)
		observeProxyTerminal(ctx, shared.OutcomeUpstreamError, payload.stream, time.Since(a.startedAt))
		return true, nil, false
	}
	proxyConfig, ok := prepareEndpointHeaders(w, req, r, selected, a.proxyConfig, directEndpoint, upstreamPath, payload.contentType, a.requestID)
	if !ok {
		return true, nil, false
	}

	rateCtx, rateErr := prepareChannelRateAttempt(r.Context())
	if rateErr != nil {
		return false, nil, false
	}
	r = r.WithContext(rateCtx)
	// Paths that fail before writing an attempt log still report unknown usage.
	// A terminal log wins through the per-attempt once guard.
	defer recordChannelRateUsage(rateCtx, ParsedUsage{Source: usageSourceUnknown})

	// Allocate the observed attempt before dispatch, independent of whether a
	// log writer succeeds or this endpoint falls back to another protocol.
	r = r.WithContext(beginGatewayAttempt(r.Context()))
	if payload.stream && ctx.IsStream {
		r = r.WithContext(startAttemptStreamTiming(r.Context(), upstreamPath, a.startedAt))
	}
	req = req.WithContext(r.Context())
	var resp *http.Response
	wire := directProviderWireFromContext(r.Context())
	if wire != nil && (wire.DriverOperation == "remix" || wire.DriverOperation == "deleteTask") {
		// Both mutate a fixed owned task. A transport/response failure cannot
		// prove that the write did not execute, so do not replay or change slot.
		a.maxRetries = a.retry
		a.disableCrossProtocolFallback = true
	}
	if wire != nil && (wire.Profile == "openrouter-image" || isDirectMediaProfile(wire.Profile)) {
		// Replacing the built-in payload/consumer must not remove its image
		// submission replay boundary. A failed POST may already be billable.
		a.maxRetries = a.retry
	}
	if wire != nil && wire.DriverImageQuery != nil {
		a.maxRetries = a.retry
		a.disableCrossProtocolFallback = true
		resp, err = sendDirectImageTaskRequest(cfg, req, r, ctx, selected, wire, proxyConfig, firstByteTimeoutMs)
	} else if wire != nil && wire.DriverContentQuery {
		a.maxRetries = a.retry
		resp, err = sendDirectProviderContent(cfg, req, ctx, selected, wire, proxyConfig, firstByteTimeoutMs)
	} else if wire != nil && wire.DriverOperation == "" && isDirectNativeVideoProfile(wire.Profile) {
		a.maxRetries = a.retry
		taskID := ""
		if ctx.videoTask != nil {
			taskID = ctx.videoTask.UpstreamID
			account := func(usage ParsedUsage) error {
				ctx.videoUsageVerified = true
				_, err := accountDirectVideoUsage(r.Context(), ctx, selected, usage)
				return err
			}
			req = req.WithContext(context.WithValue(req.Context(), directVideoAccountingOperationKey{}, account))
		}
		resp, err = sendDirectNativeVideoRequest(cfg, req, proxyConfig, firstByteTimeoutMs, wire.Profile, taskID)
	} else if wire != nil && wire.Driver == nil && wire.Profile == "openrouter-image" {
		resp, err = sendDirectOpenRouterImageRequest(cfg, req, proxyConfig, firstByteTimeoutMs, wire.ImageResponseFormat)
	} else if wire != nil && wire.Driver == nil && isDirectMediaProfile(wire.Profile) {
		// Async image submission cannot be replayed after a poll/download failure.
		resp, err = sendDirectMediaProfileRequest(cfg, req, proxyConfig, firstByteTimeoutMs, wire.Profile)
	} else {
		resp, err = sendUpstreamRequest(cfg, req, proxyConfig, firstByteTimeoutMs, payload.stream)
	}
	if err == nil && resp != nil {
		if timing := streamTimingFromContext(r.Context()); timing != nil {
			timing.arrival = time.Now()
			timing.observer.MarkHeader()
		}
		if wire := directProviderWireFromContext(r.Context()); wire != nil {
			switch wire.Profile {
			case "cline":
				err = normalizeDirectClineResponse(r.Context(), resp, payload.stream)
			case "bedrock":
				err = normalizeDirectBedrockResponse(r.Context(), resp, payload.stream)
			case "ollama":
				err = normalizeDirectOllamaStream(r.Context(), resp, upstreamModel, payload.stream)
			}
			if err != nil {
				resp.Body.Close()
			}
		}
	}
	latencyMs := time.Since(a.startedAt).Milliseconds()
	var firstByteLatencyMs *int64
	if err == nil && resp != nil {
		ctx.armRetryBudget()
		firstByteLatencyMs = int64Ptr(latencyMs)
		if first := directMediaFirstByteLatencyMs(resp); first != nil {
			firstByteLatencyMs = first
		}
	}

	if err != nil {
		return a.transportFailure(w, r, err, upstreamURL, firstByteTimeoutMs, latencyMs, firstByteLatencyMs, payload.stream)
	}
	return a.relayResponse(w, r, resp, latencyMs, firstByteLatencyMs, payload.stream, payload.expectStreamUsage, payload.bridgeOptions)
}
