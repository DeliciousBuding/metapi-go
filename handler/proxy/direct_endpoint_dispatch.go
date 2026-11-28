package proxyhandler

import (
	"net/http"

	"github.com/deliciousbuding/metapi-go/store"
)

func (a channelAttempt) dispatchDirect(w http.ResponseWriter, r *http.Request, body []byte, contentType string) (bool, *pendingUpstreamFailure) {
	ctx, selected := a.ctx, a.selected
	openCode := selected.Direct.Provider == "opencode_go" || selected.Direct.Provider == "opencode_go_anthropic"
	if openCode && ctx.directOpenCodeSession == "" {
		ctx.directOpenCodeSession = directOpenCodeSessionID(r.Header, ctx.ClientCtx.SessionID)
	}
	if ctx.DownstreamPath == "" {
		copyCtx := *ctx
		copyCtx.DownstreamPath = r.URL.Path
		ctx = &copyCtx
	}
	if selected.Direct.CredentialKind == store.DirectCredentialNone {
		copySelected, copyDirect := *selected, *selected.Direct
		copyDirect.Protocols &= copyDirect.Endpoints.AnonymousProtocolMask()
		if !store.DirectProviderAllowsAnonymous(copyDirect.Provider) {
			copyDirect.Protocols = 0
		}
		copySelected.Direct = &copyDirect
		selected = &copySelected
	}
	var err error
	if err := selected.Direct.RequestConfig.ValidateEndpoints(selected.Direct.Endpoints); err != nil {
		writeJSONErrorWithRequest(w, http.StatusServiceUnavailable, "Selected channel request operations are incompatible with its endpoints", "upstream_error", a.requestID)
		return true, nil
	}
	selected, err = pinDirectVideoTaskCandidate(ctx, selected)
	if err != nil {
		writeJSONErrorWithRequest(w, http.StatusServiceUnavailable, err.Error(), "upstream_error", a.requestID)
		return true, nil
	}
	upstreamStream := ctx.IsStream || selected.Direct.StreamPolicy == store.DirectStreamRequire
	paths, err := directCandidatePaths(selected.Direct, ctx.DownstreamPath, a.upstreamModel, upstreamStream)
	if err != nil {
		writeJSONErrorWithRequest(w, http.StatusBadRequest, err.Error(), "invalid_request_error", a.requestID)
		return true, nil
	}
	if a.disableCrossProtocolFallback && len(paths) > 1 {
		paths = paths[:1]
	}
	if ctx.messagesBridgeReplayRequired {
		var bridged []string
		for _, path := range paths {
			if directBridgeNeeded(ctx.DownstreamPath, path) {
				bridged = append(bridged, path)
			}
		}
		paths = bridged
		if len(paths) == 0 {
			writeMessagesReplayFailure(w, ctx, a.requestID)
			return true, nil
		}
	}
	a.ctx, a.selected = ctx, selected
	// Direct candidates have their own protocol-rejection policy.
	a.disableCrossProtocolFallback = true
	for i, path := range paths {
		endpoint := endpointAttempt{channelAttempt: a, upstreamPath: path, isLastEndpoint: i == len(paths)-1}
		finished, pending, cont := endpoint.dispatchDirectCandidate(w, r, body, contentType)
		if finished || !cont {
			return finished, pending
		}
		// Match the site-channel candidate loop: refresh the shared first-byte
		// retry budget after a fallback-authorized response so the next protocol
		// gets a fresh bounded window (never leaving deadline zeroed or reusing
		// a stale clamped remainder).
		a.refreshHeaderBudget()
	}
	return false, jsonPendingUpstreamFailure(http.StatusBadGateway, "No compatible direct endpoint", "upstream_error")
}
