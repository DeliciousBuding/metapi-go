package auth

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/proxybody"
	"github.com/deliciousbuding/metapi-go/store"
)

// bearerPrefixRe is a case-insensitive regex that matches the "Bearer " prefix
// followed by optional whitespace. Used for proxy auth token extraction.
// Matches TS: /^Bearer\s+/i
var bearerPrefixRe = regexp.MustCompile(`(?i)^Bearer\s+`)

// ProxyAuth returns a chi-compatible middleware that authenticates downstream
// proxy clients using API keys from downstream_api_keys.

// Token extraction priority (EXCLUSIVE, not a fallback chain):
// 1. If Authorization header exists and is a string → use it exclusively
// (even if Bearer token is empty; NO fallback to other sources).
// 2. Otherwise, try in order: x-api-key, x-goog-api-key, the OpenAI browser
// WebSocket subprotocol, and a ?key= query parameter on model-list routes.
// ?key= is deliberately narrow (audit L2): on every other route the key would
// land in reverse-proxy logs and browser history.

// After extraction, the token is passed to AuthorizeDownstreamToken which:
// - Queries the downstream_api_keys table for a managed key match
// - Returns a ProxyAuthContext on success

// On successful managed key auth, the middleware runs soft RPM/TPM admission
// first, then atomically increments used_requests via consumeManagedKeyRequest
// so a 429 over_rpm/over_tpm never burns max_requests.
func ProxyAuth(db *store.DB) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// ---- Extract token (EXCLUSIVE priority semantics) ----
			token := extractProxyToken(r)
			if observer, ok := w.(interface{ ObserveProxyCredential(string) }); ok {
				observer.ObserveProxyCredential(token)
			}

			if token == "" {
				writeProxyError(w, http.StatusUnauthorized, "authentication_error", "missing_api_key",
					"Missing Authorization, x-api-key, or x-goog-api-key header")
				return
			}

			// Quota reservation and TPM admission can both peek at the body.
			// For compressed JSON, check access before spending decoder resources,
			// then reload the key after upload before reserving or consuming.
			var before *managedKeyView
			if proxybody.EncodedJSON(r) {
				preflight := AuthorizeDownstreamToken(db, token, config.Runtime())
				if !acceptProxyKey(w, r, preflight, nil) {
					return
				}
				before = preflight.Key
				if failure := proxybody.Decode(r); failure != nil {
					writeProxyError(w, failure.Status, "invalid_request_error", failure.Code, failure.Message)
					return
				}
			}

			// ---- Authorize downstream token ----
			// A WebSocket handshake is authorized but not billed: the session
			// loop reauthorizes (and reserves) every message. Other requests
			// atomically check-and-reserve their accessPolicy quota slot here.
			wsHandshake := isResponsesWebsocketHandshake(r)
			result := authorizeDownstreamToken(db, token, config.Runtime(), directVideoReadID(r), admissionOptions{
				reserveQuota: !wsHandshake,
				estimateTokens: func() int64 {
					return estimateAdmissionTokens(r)
				},
			})
			// Every exit that does not settle the hold must release it. A
			// settled request (logProxy) leaves nothing behind, so this is a
			// no-op then; early 4xx/5xx paths and panics stay covered.
			if result.QuotaReservationID != "" {
				defer ReleaseManagedKeyQuotaReservation(db, result.QuotaReservationID)
			}
			if !acceptProxyKey(w, r, result, before) {
				return
			}

			// ---- Managed key soft admission then request quota ----
			// RPM/TPM admission MUST run before consumeManagedKeyRequest so a
			// 429 over_rpm/over_tpm does not permanently burn used_requests.
			// Successful admit still increments used_requests exactly once.

			// Responses WebSocket handshake: authorize only.
			// TS responsesWebsocket authorizes on upgrade but bills per message
			// via consumeManagedKeyRequest in the session loop (WS C2).
			// Burning used_requests on Accept would double-count the first turn.
			//
			// Upgrade/Connection are client-controlled headers, so the skip is
			// gated on method + a registered WS route too. A forged header on
			// any other request still takes the normal admission/consume path.
			// Soft RPM/TPM admission. Fail closed with 429 + Retry-After.
			if result.Source == "managed" && result.Key != nil && !wsHandshake {
				// When maxTPM is set, reserve a best-effort estimate from the request
				// body; the estimator reserves at least one token when it cannot
				// derive a larger value, so TPM accounting is never skipped.
				estimatedTokens := int64(0)
				if result.Key.MaxTPM != nil && *result.Key.MaxTPM > 0 {
					estimatedTokens = estimateAdmissionTokens(r)
				}
				adm := GlobalKeyAdmission.Allow(r.Context(), result.Key.ID, result.Key.MaxRPM, result.Key.MaxTPM, estimatedTokens)
				if !adm.Allowed {
					msg := "API key rate limit exceeded"
					if adm.Reason == "over_tpm" {
						msg = "API key token-per-minute limit exceeded"
					}
					sec := int(adm.RetryAfter.Seconds())
					if sec < 1 {
						sec = 1
					}
					w.Header().Set("Retry-After", strconv.Itoa(sec))
					errType, code := proxyAuthErrorClass(adm.Reason)
					writeProxyError(w, http.StatusTooManyRequests, errType, code, msg)
					return
				}
				// Atomic max_requests gate - only after admission allows.
				if !result.taskRead && !consumeManagedKeyRequest(db, result.Key.ID) {
					// 429 insufficient_quota, matching AuthorizeDownstreamToken's
					// over_requests verdict for the same exhausted budget.
					writeProxyError(w, http.StatusTooManyRequests, "insufficient_quota", "insufficient_quota",
						"API key has exceeded max requests")
					return
				}
			}

			// ---- Build ProxyAuthContext and store in request context ----
			pac := &ProxyAuthContext{
				Token:              result.Token,
				Source:             result.Source,
				Policy:             result.Policy,
				QuotaReservationID: result.QuotaReservationID,
			}
			if result.Key != nil {
				pac.OwnerUserID = result.Key.OwnerUserID
				pac.UserGroupID = result.Key.UserGroupID
				pac.KeyID = &result.Key.ID
				pac.KeyName = result.Key.Name
				// Per-key egress proxy override.
				// Prefer over site/account proxy when non-empty; nil inherits.
				if result.Key.ProxyURL != nil {
					if trimmed := strings.TrimSpace(*result.Key.ProxyURL); trimmed != "" {
						pac.ProxyURL = &trimmed
					}
				}
			}

			r = r.WithContext(WithProxyAuth(r.Context(), pac))
			if pac.OwnerUserID != nil && !wsHandshake {
				// The ingress owner supplies server request identity and settlement;
				// auth does not import or depend on any handler package.
				admission, ok := w.(interface {
					AdmitProxyUserBudget(*http.Request, *ProxyAuthContext) (*http.Request, int, string)
				})
				if !ok {
					writeProxyError(w, 503, "server_error", "user_budget_unavailable", "User budget admission unavailable")
					return
				}
				var status int
				var message string
				r, status, message = admission.AdmitProxyUserBudget(r, pac)
				if status != 0 {
					writeProxyError(w, status, "insufficient_quota", "user_budget_denied", message)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func acceptProxyKey(w http.ResponseWriter, r *http.Request, result DownstreamTokenAuthResult, before *managedKeyView) bool {
	// Attribute the request once. A post-upload rejection belongs to the
	// original principal, even if the key now belongs to someone else.
	if before == nil && result.Key != nil {
		if observer, ok := w.(interface{ ObserveProxyKey(int64) }); ok {
			observer.ObserveProxyKey(result.Key.ID)
		}
		if observer, ok := w.(interface{ ObserveProxyUser(*int64, *int64) }); ok {
			observer.ObserveProxyUser(result.Key.OwnerUserID, result.Key.UserGroupID)
		}
	}
	if !result.OK {
		errType, code := proxyAuthErrorClass(result.Reason)
		writeProxyError(w, result.StatusCode, errType, code, result.Error)
		return false
	}
	if result.Source == "managed" && result.Key != nil {
		if ok, reason := CheckDownstreamKeyIP(result.Key, extractClientIP(r)); !ok {
			msg := "IP address not allowed for this API key"
			if reason == "ip_blocked" {
				msg = "IP address is blocked for this API key"
			}
			writeProxyError(w, http.StatusForbidden, "permission_error", reason, msg)
			return false
		}
	}
	if before != nil && (result.Key == nil || result.Key.ID != before.ID ||
		!sameID(before.OwnerUserID, result.Key.OwnerUserID) || !sameID(before.UserGroupID, result.Key.UserGroupID)) {
		writeProxyError(w, http.StatusForbidden, "permission_error", "identity_changed", "Request identity changed during upload")
		return false
	}
	return true
}

// extractProxyToken extracts the downstream auth token from the request using
// the exact priority rules from TS proxyAuthMiddleware:

// 1. If Authorization header is present → EXCLUSIVE source:
// Strip "Bearer " prefix (case-insensitive regex), then trim whitespace.
// Result may be empty — this is intentional; NO fallback to other headers.
// 2. If Authorization header is absent → fall back in order:
// a. x-api-key header (trimmed)
// b. x-goog-api-key header (trimmed)
// c. browser WebSocket subprotocol (openai-insecure-api-key.<key>)
// d. ?key= query parameter, only on GET model-list routes (audit L2)
func extractProxyToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")

	// Authorization header is present — exclusive extraction.
	// TS: typeof request.headers.authorization === 'string' ? auth : ''
	// In Go, r.Header.Get returns "" if not present, so this check works.
	if auth != "" {
		// Strip case-insensitive "Bearer " prefix (TS: /^Bearer\s+/i)
		token := bearerPrefixRe.ReplaceAllString(auth, "")
		return strings.TrimSpace(token)
	}

	// Fallback chain — only reached when Authorization is absent/empty.
	if apiKey := strings.TrimSpace(r.Header.Get("x-api-key")); apiKey != "" {
		return apiKey
	}
	if googKey := strings.TrimSpace(r.Header.Get("x-goog-api-key")); googKey != "" {
		return googKey
	}
	if subprotocolKey := websocketSubprotocolToken(r); subprotocolKey != "" {
		return subprotocolKey
	}
	if modelListingQueryKeyAllowed(r) {
		if queryKey := strings.TrimSpace(r.URL.Query().Get("key")); queryKey != "" {
			return queryKey
		}
	}

	return ""
}

// insecureAPIKeySubprotocolPrefix is the OpenAI browser WebSocket convention
// for carrying a key in Sec-WebSocket-Protocol instead of the URL.
const insecureAPIKeySubprotocolPrefix = "openai-insecure-api-key."

// websocketSubprotocolToken reads the key from a WebSocket upgrade's
// Sec-WebSocket-Protocol offer. Non-upgrade requests are ignored so an HTTP
// client cannot smuggle a key through a header it does not actually negotiate.
func websocketSubprotocolToken(r *http.Request) string {
	if !isWebsocketUpgradeRequest(r) {
		return ""
	}
	for _, header := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, part := range strings.Split(header, ",") {
			part = strings.TrimSpace(part)
			if !strings.HasPrefix(part, insecureAPIKeySubprotocolPrefix) {
				continue
			}
			if token := strings.TrimSpace(strings.TrimPrefix(part, insecureAPIKeySubprotocolPrefix)); token != "" {
				return token
			}
		}
	}
	return ""
}

// modelListingQueryKeyAllowed reports whether ?key= may authenticate this
// request. It is limited to the GET model-list routes Metapi actually serves
// (/v1/models, /v1beta/models, /gemini/{version}/models) so keys stay out of
// reverse-proxy logs and browser history on every other route (audit L2).
func modelListingQueryKeyAllowed(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet || r.URL == nil {
		return false
	}
	switch r.URL.Path {
	case "/v1/models", "/v1beta/models":
		return true
	}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	return len(parts) == 3 && parts[0] == "gemini" && parts[2] == "models"
}

// isWebsocketUpgradeRequest mirrors proxyhandler.IsWebsocketUpgradeRequest
// without importing that package (auth must stay free of handler deps).
func isWebsocketUpgradeRequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		return false
	}
	for _, part := range strings.Split(r.Header.Get("Connection"), ",") {
		if strings.EqualFold(strings.TrimSpace(part), "upgrade") {
			return true
		}
	}
	return false
}

// isResponsesWebsocketHandshake reports whether r is a WebSocket handshake on a
// route that actually serves the Responses WebSocket transport. Only these
// requests may skip the per-request admission/consume in ProxyAuth; the session
// loop bills every message instead.
//
// The Upgrade headers alone are not evidence: any client can set them. The
// method must be GET and the path must be one of the registered upgrade
// endpoints (handler/proxy/router.go: GET /v1/responses, GET /responses,
// GET /responses/* which resolves to /v1/responses or /v1/responses/compact).
func isResponsesWebsocketHandshake(r *http.Request) bool {
	if r == nil || r.Method != http.MethodGet {
		return false
	}
	if !isWebsocketUpgradeRequest(r) {
		return false
	}
	switch r.URL.Path {
	case "/v1/responses", "/responses", "/responses/compact":
		return true
	default:
		return false
	}
}
