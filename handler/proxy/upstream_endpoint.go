package proxyhandler

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/deliciousbuding/metapi-go/handler/shared"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/routing"
	messages "github.com/deliciousbuding/metapi-go/transform/anthropic/messages"
)

// dispatchEndpointAttempt sends one selected native endpoint without walking
// protocol candidates. Multipart callers use this single-attempt path.
func dispatchEndpointAttempt(
	w http.ResponseWriter,
	r *http.Request,
	ctx *Ctx,
	cfg *UpstreamConfig,
	selected *routing.SelectedChannel,
	upstreamModel string,
	proxyConfig *platform.ProxyConfig,
	upstreamPath string,
	contentType string,
	bodyBytes []byte,
	firstByteTimeoutMs int64,
	retry int,
	maxRetries int,
	recordFailure bool,
	requestID string,
) (finished bool, nextPending *pendingUpstreamFailure) {
	finished, pending, _ := dispatchEndpointAttemptWithContinue(
		w, r, ctx, cfg, selected, upstreamModel, proxyConfig,
		upstreamPath, contentType, bodyBytes, firstByteTimeoutMs,
		retry, maxRetries, true, true, ctx != nil && ctx.IsStream, false, requestID, messages.Options{},
	)
	if !recordFailure {
		return finished, pending
	}
	return finished, pending
}

// dispatchEndpointAttemptWithContinue runs one endpoint path.
// cont=true means the caller should try the next protocol candidate without
// recording channel failure / without writing a terminal response.
func dispatchEndpointAttemptWithContinue(
	w http.ResponseWriter,
	r *http.Request,
	ctx *Ctx,
	cfg *UpstreamConfig,
	selected *routing.SelectedChannel,
	upstreamModel string,
	proxyConfig *platform.ProxyConfig,
	upstreamPath string,
	contentType string,
	bodyBytes []byte,
	firstByteTimeoutMs int64,
	retry int,
	maxRetries int,
	isLastEndpoint bool,
	disableCrossProtocolFallback bool,
	effectiveStream bool,
	expectStreamUsage bool,
	requestID string,
	bridgeOptions messages.Options,
) (finished bool, nextPending *pendingUpstreamFailure, cont bool) {
	if requestID == "" {
		requestID = proxy.RequestIDFromContext(r.Context())
	}
	if err := validateVideoTaskSelection(ctx, selected, upstreamPath); err != nil {
		writeJSONErrorWithRequest(w, 503, err.Error(), "upstream_error", requestID)
		return true, nil, false
	}
	upstreamURL, directEndpoint := endpointRequestURL(r, ctx, selected, upstreamPath, upstreamModel, effectiveStream)
	startedAt := time.Now()
	firstByteTimeoutMs = ctx.remaining(firstByteTimeoutMs)

	req, err := http.NewRequestWithContext(r.Context(), r.Method, upstreamURL, bytesReader(bodyBytes))
	if err != nil {
		slog.Warn("upstream request construction failed",
			"err", err, "url", upstreamURL, "model", upstreamModel,
			"request_id", requestID, "retry", retry)
		if shouldContinueEndpointFallback(http.StatusBadGateway, err.Error(), isLastEndpoint, disableCrossProtocolFallback, endpointFailureTransport) {
			return false, nil, true
		}
		if retry < maxRetries {
			return false, jsonPendingUpstreamFailure(http.StatusBadGateway, "Upstream request failed", "upstream_error"), false
		}
		writeJSONErrorWithRequest(w, 502, "Upstream request failed", "upstream_error", requestID)
		observeProxyTerminal(ctx, shared.OutcomeUpstreamError, effectiveStream, time.Since(startedAt))
		return true, nil, false
	}
	proxyConfig, ok := prepareEndpointHeaders(w, req, r, selected, proxyConfig, directEndpoint, upstreamPath, contentType, requestID)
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
	if effectiveStream && ctx.IsStream {
		r = r.WithContext(startAttemptStreamTiming(r.Context(), upstreamPath, startedAt))
	}
	req = req.WithContext(r.Context())
	var resp *http.Response
	wire := directProviderWireFromContext(r.Context())
	if wire != nil && (wire.DriverOperation == "remix" || wire.DriverOperation == "deleteTask") {
		// Both mutate a fixed owned task. A transport/response failure cannot
		// prove that the write did not execute, so do not replay or change slot.
		maxRetries = retry
		disableCrossProtocolFallback = true
	}
	if wire != nil && (wire.Profile == "openrouter-image" || isDirectMediaProfile(wire.Profile)) {
		// Replacing the built-in payload/consumer must not remove its image
		// submission replay boundary. A failed POST may already be billable.
		maxRetries = retry
	}
	if wire != nil && wire.DriverImageQuery != nil {
		maxRetries = retry
		disableCrossProtocolFallback = true
		resp, err = sendDirectImageTaskRequest(cfg, req, r, ctx, selected, wire, proxyConfig, firstByteTimeoutMs)
	} else if wire != nil && wire.DriverContentQuery {
		maxRetries = retry
		resp, err = sendDirectProviderContent(cfg, req, ctx, selected, wire, proxyConfig, firstByteTimeoutMs)
	} else if wire != nil && wire.DriverOperation == "" && isDirectNativeVideoProfile(wire.Profile) {
		maxRetries = retry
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
		resp, err = sendUpstreamRequest(cfg, req, proxyConfig, firstByteTimeoutMs, effectiveStream)
	}
	if err == nil && resp != nil {
		if timing := streamTimingFromContext(r.Context()); timing != nil {
			timing.arrival = time.Now()
			timing.observer.MarkHeader()
		}
		if wire := directProviderWireFromContext(r.Context()); wire != nil {
			switch wire.Profile {
			case "cline":
				err = normalizeDirectClineResponse(r.Context(), resp, effectiveStream)
			case "bedrock":
				err = normalizeDirectBedrockResponse(r.Context(), resp, effectiveStream)
			case "ollama":
				err = normalizeDirectOllamaStream(r.Context(), resp, upstreamModel, effectiveStream)
			}
			if err != nil {
				resp.Body.Close()
			}
		}
	}
	latencyMs := time.Since(startedAt).Milliseconds()
	var firstByteLatencyMs *int64
	if err == nil && resp != nil {
		ctx.armRetryBudget()
		firstByteLatencyMs = int64Ptr(latencyMs)
		if first := directMediaFirstByteLatencyMs(resp); first != nil {
			firstByteLatencyMs = first
		}
	}

	attempt := endpointAttempt{
		cfg:                          cfg,
		ctx:                          ctx,
		selected:                     selected,
		upstreamModel:                upstreamModel,
		upstreamPath:                 upstreamPath,
		requestID:                    requestID,
		retry:                        retry,
		maxRetries:                   maxRetries,
		isLastEndpoint:               isLastEndpoint,
		disableCrossProtocolFallback: disableCrossProtocolFallback,
		startedAt:                    startedAt,
	}
	if err != nil {
		return attempt.transportFailure(w, r, err, upstreamURL, firstByteTimeoutMs, latencyMs, firstByteLatencyMs, effectiveStream)
	}
	return attempt.relayResponse(w, r, resp, latencyMs, firstByteLatencyMs, effectiveStream, expectStreamUsage, bridgeOptions)
}
