package proxyhandler

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/proxybody"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/store"
)

// SurfConfig is the configuration for a proxy surface handler.
type SurfConfig struct {
	Endpoint       string
	DownstreamPath string
	RequireModel   bool
	DefaultModel   string
	// ForceStream forces IsStream=true even when the body omits stream:true.
	// Used by Gemini path action streamGenerateContent and CLI
	// /v1internal::streamGenerateContent where streaming is path-implied.
	ForceStream   bool
	Method        string
	MaxRetries    int
	SurfaceFormat string // "openai", "claude", or empty
}

// SurfResult is the result of processing a proxy surface request.
type SurfResult struct {
	OK         bool
	Status     int
	Body       []byte
	Error      string
	ErrorType  string
	Stream     bool
	StreamBody io.ReadCloser
	Usage      *proxy.UsageSummary
	LatencyMs  int64
	// Selected *prouting.SelectedChannel // populated after channel selection
	ClientCtx proxy.DownstreamClientContext
}

// Ctx holds all context needed for a proxy request.
type Ctx struct {
	proxyRequestScope
	retryBudget *upstreamRetryBudget
	// Retain the ingress request descriptors for post-exchange authorization;
	// rebuilding them would change conditions, trace affinity or stream intent.
	dispatchPolicy         *routing.DownstreamRoutingPolicy
	videoTask              *directVideoTask
	videoDriverFingerprint string
	videoCapture           *directVideoCapture
	// managedVideoTaskID is the client-facing public id of a shared-upstream
	// (non-direct) video mapping. The rewrite replaces it with the upstream id
	// in DownstreamPath, so the response hook needs this separate copy to delete
	// the durable mapping after a successful upstream DELETE.
	managedVideoTaskID   string
	videoAccountingTask  *directVideoTask
	videoAccounting      *directVideoAccounting
	videoAccountingError error
	videoUsageVerified   bool
	Auth                 *auth.ProxyAuthContext
	Policy               auth.DownstreamRoutingPolicy
	Body                 map[string]any
	RawBody              []byte // raw request body bytes for zero-copy model swap in upstream
	Headers              map[string]string
	ClientCtx            proxy.DownstreamClientContext
	DownstreamPath       string
	RequestedModel       string
	SurfaceFormat        string
	IsStream             bool
	Multipart            bool
	directProviderUpload *directProviderUpload
	Retries              int
	MaxRetries           int
	// ForcedChannelID pins channel selection to a specific route channel when set
	// (video mapping, tester selection, or Messages bridge continuation).
	// When non-nil and >0, SelectProxyChannelForAttempt uses SelectPreferredChannel
	// and does not fall back to other channels on retry.
	ForcedChannelID *int64
	// Bridge-owned tool history must never be forwarded without its replay state.
	messagesBridgeReplayRequired bool
	// Generated once for an OpenCode request and retained across channel retries.
	directOpenCodeSession string
}

// PrepareCtx extracts all context needed for proxy request handling.
func PrepareCtx(r *http.Request, cfg SurfConfig) (*Ctx, *SurfResult) {
	authCtx := GetProxyAuth(r)
	scope := proxyScopeFromContext(r.Context())
	scope.lifecycle.bind(authCtx, cfg.DownstreamPath, "")
	if authCtx == nil {
		return nil, &SurfResult{OK: false, Status: 401, Error: "unauthorized", ErrorType: "invalid_request_error"}
	}

	isMultipart := IsMultipartRequest(r)
	var bodyBytes []byte
	body := make(map[string]any)

	if isMultipart {
		mp, err := ParseMultipartFormData(r)
		if err != nil {
			return nil, requestBodyFailure(r, err, err.Error())
		}
		if mp != nil {
			for key, values := range mp.Values {
				if len(values) > 0 {
					body[key] = strings.TrimSpace(values[0])
				}
			}
		}
	} else {
		// Standalone routes may receive an already authenticated request
		// without ProxyAuth. Production admission removes the encoding.
		if proxybody.EncodedJSON(r) {
			if failure := proxybody.Decode(r); failure != nil {
				scope.lifecycle.reject(failure.Code)
				return nil, &SurfResult{Status: failure.Status, Error: failure.Message, ErrorType: "invalid_request_error"}
			}
		}
		var err error
		bodyBytes, err = proxybody.ReadAll(r)
		if err != nil {
			return nil, requestBodyFailure(r, err, "failed to read request body")
		}
		r.Body.Close()

		if len(bodyBytes) > 0 {
			if err := json.Unmarshal(bodyBytes, &body); err != nil || body == nil {
				return nil, &SurfResult{OK: false, Status: 400, Error: "invalid JSON body", ErrorType: "invalid_request_error"}
			}
		}
	}

	// Validate requested model
	requestedModel, _ := body["model"].(string)
	requestedModel = strings.TrimSpace(requestedModel)
	if proxy.DirectProtocolForPath(cfg.DownstreamPath) == store.DirectProtocolGeminiEmbeddings && cfg.DefaultModel != "" {
		requestedModel = cfg.DefaultModel
	}
	if requestedModel == "" && cfg.DefaultModel != "" {
		requestedModel = cfg.DefaultModel
		body["model"] = requestedModel
	}
	scope.lifecycle.bind(authCtx, cfg.DownstreamPath, requestedModel)
	if requestedModel == "" && cfg.RequireModel {
		return nil, &SurfResult{OK: false, Status: 400, Error: "model is required", ErrorType: "invalid_request_error"}
	}

	// Reasoning suffix: a suffix like -thinking/-high/
	// -medium/-low requests a reasoning variant. Strip it so routing matches
	// the base model; inject OpenAI reasoning_effort on OpenAI surfaces when
	// the client didn't already set it. Non-OpenAI dialects strip for routing
	// only (cross-dialect injection is a documented follow-up).
	if requestedModel != "" && !proxy.IsDirectMediaPath(cfg.DownstreamPath) {
		if base, effort := ParseReasoningSuffix(requestedModel); effort != "" {
			requestedModel = base
			body["model"] = base
			if cfg.SurfaceFormat == "openai" {
				if _, hasEffort := body["reasoning_effort"]; !hasEffort {
					if _, hasReasoning := body["reasoning"]; !hasReasoning {
						body["reasoning_effort"] = effort
					}
				}
				// Re-serialize RawBody so the injected field survives the
				// zero-copy model-swap in the upstream construction path.
				if !isMultipart {
					if b, err := json.Marshal(body); err == nil {
						bodyBytes = b
					}
				}
			}
		}
	}

	// Downstream policy check: ensure the requested model is allowed
	if requestedModel != "" && !IsModelAllowedByPolicy(requestedModel, authCtx.Policy) {
		return nil, &SurfResult{OK: false, Status: 403, Error: "model not allowed by downstream policy", ErrorType: "invalid_request_error"}
	}

	// Check stream flag (body and optional path/surface force).
	isStream := isStreamFromBody(body)
	if cfg.ForceStream {
		isStream = true
	}

	// Client detection
	headers := HeaderMapFromRequest(r.Header)
	clientCtx := proxy.DetectClientContext(cfg.DownstreamPath, headers, body)

	maxRetries := cfg.MaxRetries
	if maxRetries <= 0 {
		maxRetries = proxy.GetProxyMaxChannelRetries(config.Get().ProxyMaxChannelAttempts)
	}

	downstreamPath := cfg.DownstreamPath
	if downstreamPath == "" {
		downstreamPath = r.URL.Path
	}
	return &Ctx{
		proxyRequestScope: scope,
		Auth:              authCtx,
		Policy:            authCtx.Policy,
		Body:              body,
		RawBody:           bodyBytes,
		Headers:           headers,
		ClientCtx:         clientCtx,
		DownstreamPath:    downstreamPath,
		RequestedModel:    requestedModel,
		SurfaceFormat:     cfg.SurfaceFormat,
		IsStream:          isStream,
		Multipart:         isMultipart,
		MaxRetries:        maxRetries,
	}, nil
}

func requestBodyFailure(r *http.Request, err error, message string) *SurfResult {
	result := &SurfResult{OK: false, Status: http.StatusBadRequest, Error: message, ErrorType: "invalid_request_error"}
	var timeout net.Error
	switch {
	case isRequestBodyTooLarge(err):
		result.Status, result.Error = http.StatusRequestEntityTooLarge, "request body too large"
	case errors.As(err, &timeout) && timeout.Timeout():
		result.Status, result.Error = http.StatusRequestTimeout, "request body read timed out"
		requestLifecycleFromContext(r.Context()).reject("request_body_timeout")
	}
	return result
}

func isRequestBodyTooLarge(err error) bool {
	var maxBytesErr *http.MaxBytesError
	return errors.As(err, &maxBytesErr) || errors.Is(err, ErrMultipartLimitExceeded)
}

// isStreamFromBody checks the stream flag from the request body.
func isStreamFromBody(body map[string]any) bool {
	if v, ok := body["stream"]; ok {
		if b, ok := v.(bool); ok && b {
			return true
		}
		if s, ok := v.(string); ok && (s == "true" || s == "1") {
			return true
		}
		if n, ok := v.(float64); ok && n != 0 {
			return true
		}
	}
	return false
}

// writeSSEHeaders sets SSE response headers. X-Accel-Buffering disables
// response buffering in nginx-style reverse proxies so first tokens are not
// held in proxy buffers (new-api and sub2api set the same header).
func writeSSEHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
}

// sseEvent formats an SSE data event.
func sseEvent(data string) []byte {
	return []byte("data: " + data + "\n\n")
}

// sseDone returns the SSE [DONE] marker.
func sseDone() []byte {
	return []byte("data: [DONE]\n\n")
}
