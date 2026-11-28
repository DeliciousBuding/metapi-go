package auth

import (
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
)

// ---------------------------------------------------------------------------
// AdminAuth — server-side session cookie + Bearer master token + IP CIDR
// allowlist middleware (#1034 session model). Applied to /api/* routes
// (except public endpoints).
//
// Order of checks (first failure returns immediately):
// 1. Extract client IP from RemoteAddr + normalize.
// 2. If allowlist is non-empty and IP is not allowed → 403. This runs
//    before the public-route bypass so the admin network ACL covers login,
//    session and OAuth callbacks too.
// 3. Public routes (below) are admitted without credentials.
// 4. Session track: a metapi_session cookie is validated against
//    admin_sessions (sliding TTL). Valid → authenticated.
// 5. Bearer track: Authorization: Bearer <master token> still authenticates
//    (dual-track for external scripts/automation; the UI never stores the
//    master token client-side anymore).
// 6. No credentials → 401; stale cookie only → 401 Session expired;
//    wrong Bearer → 403 Invalid token.
//
// Public routes that bypass authentication (but not the IP allowlist):
// - GET /api/oauth/callback/*
// - POST /api/auth/login, POST /api/auth/logout, GET /api/auth/session
//   (the session lifecycle surface; login is master-token + rate limited,
//   logout/session are idempotent/read-only and answer without a session)
// - /health, /ready and /metrics are registered outside this middleware and
//   are not part of the admin allowlist.
// ---------------------------------------------------------------------------

// AdminAuth returns a chi-compatible middleware that enforces admin
// authentication using the given configuration. sessions may be nil (tests,
// DB-less boot): the cookie track then simply never authenticates and the
// Bearer track keeps working unchanged.
func AdminAuth(sessions *SessionManager) func(http.Handler) http.Handler {
	// Pre-parse the allowlist once at factory creation time so we don't
	// re-parse string entries on every request. Invalid entries are surfaced
	// here (startup time) so operators notice a typo'd allowlist instead of
	// believing the IP restriction is active when it silently dropped.
	// (Allowlist entries are read from the runtime-settings snapshot at
	// wiring time; changing adminIpAllowlist at runtime still requires a
	// restart to take effect, matching pre-C1 behavior.)
	parsedAllowlist, invalidEntries := parseAllowlistWithDiagnostics(config.Runtime().AdminIpAllowlist)
	for _, entry := range invalidEntries {
		slog.Warn("admin IP allowlist: skipping invalid entry",
			"entry", entry,
			"hint", "expected an exact IP or an IPv4 CIDR like 10.0.0.0/8")
	}
	if len(invalidEntries) > 0 {
		slog.Warn("admin IP allowlist: skipped invalid entries — the allowlist may not restrict traffic as intended",
			"skipped", len(invalidEntries),
			"valid", len(parsedAllowlist))
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// ---- 1. IP allowlist (before every public bypass) ----
			// The allowlist is the operator's network ACL for the admin
			// surface; it must also cover the public lifecycle routes
			// (/api/auth/login|logout|session and OAuth callbacks). Otherwise
			// login stays reachable network-wide and GET /api/auth/session
			// becomes a master-token oracle outside the ACL (audit L17).
			// /health, /ready and /metrics are registered outside this
			// middleware and are deliberately not gated by the allowlist.
			clientIP := extractClientIP(r)
			if !isIPAllowed(clientIP, parsedAllowlist) {
				writeJSON(w, http.StatusForbidden, jsonErrorWithCode("IP not allowed", ErrorCodeAuthIPBlocked))
				return
			}

			// ---- 2. Public route bypass ----
			if isPublicAPIRoute(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			// ---- 3. Session track: HttpOnly cookie → admin_sessions row ----
			cookieToken := SessionCookieFromRequest(r)
			if cookieToken != "" {
				if sess := sessions.Validate(r.Context(), cookieToken); sess != nil {
					ctx := WithAdminAuth(r.Context())
					// Session hash prefix = stable, non-reversible audit actor.
					ctx = WithAdminSessionID(ctx, sess.TokenHash[:8])
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			// ---- 4. Bearer track: master token (dual-track, #1034) ----
			auth := r.Header.Get("Authorization")
			if auth == "" {
				if cookieToken != "" {
					// A cookie was presented but is unknown/expired: the
					// session ended, say so (the frontend redirects to sign-in).
					writeJSON(w, http.StatusUnauthorized, jsonErrorWithCode("Session expired", ErrorCodeAuthSessionExpired))
					return
				}
				writeJSON(w, http.StatusUnauthorized, jsonErrorWithCode("Missing Authorization header", ErrorCodeAuthMissingCredential))
				return
			}

			// Case-sensitive simple replace of the first "Bearer " literal.
			// TS: token = auth.replace('Bearer ', '')
			token := strings.Replace(auth, "Bearer ", "", 1)
			if subtle.ConstantTimeCompare([]byte(token), []byte(config.Runtime().AuthToken)) != 1 {
				writeJSON(w, http.StatusForbidden, jsonErrorWithCode("Invalid token", ErrorCodeAuthInvalidToken))
				return
			}

			// ---- Store admin auth marker in context ----
			r = r.WithContext(WithAdminAuth(r.Context()))
			next.ServeHTTP(w, r)
		})
	}
}

// isPublicAPIRoute returns true for routes that do not require admin auth.
// Whitelist: /api/oauth/callback/* and the session
// lifecycle surface /api/auth/{login,logout,session} (#1034). ws-ticket is
// NOT public: minting a WS ticket requires a live session.
//
// A ".." path segment anywhere in the URL disqualifies the bypass. chi does
// not clean request paths, so today traversal strings never reach a
// registered handler — but the middleware predicate itself must not hand out
// a bypass for a path that merely starts with a public prefix, or a future
// path-normalizing refactor (before or instead of chi routing) would turn
// this prefix match into a full admin auth bypass.
func isPublicAPIRoute(urlPath string) bool {
	if containsDotDotSegment(urlPath) {
		return false
	}
	if strings.HasPrefix(urlPath, "/api/oauth/callback/") {
		return true
	}
	switch urlPath {
	case "/api/auth/login", "/api/auth/logout", "/api/auth/session":
		return true
	}
	return false
}

// containsDotDotSegment reports whether any "/"-separated segment is exactly
// "..". net/http decodes percent-escapes into r.URL.Path before routing, so
// "%2e%2e" has already become ".." by the time middleware sees the path.
func containsDotDotSegment(urlPath string) bool {
	for _, segment := range strings.Split(urlPath, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// JSON response helpers.
// ---------------------------------------------------------------------------

// Machine-readable errorCode values on auth-middleware rejections. Same
// convention as handler/admin/error_codes.go: stable camelCase, optional and
// additive — the human-readable "error" stays the display fallback, and the
// frontend keeps its load-bearing substring match ("invalid token") working.
// Registered in docs/api.md "errorCode convention and registry".
const (
	// ErrorCodeAuthSessionExpired: a cookie session was presented but is
	// unknown/expired (401; the frontend redirects to sign-in).
	ErrorCodeAuthSessionExpired = "authSessionExpired"
	// ErrorCodeAuthMissingCredential: no Authorization header and no session
	// cookie (401).
	ErrorCodeAuthMissingCredential = "authMissingCredential"
	// ErrorCodeAuthInvalidToken: Bearer master-token mismatch (403).
	ErrorCodeAuthInvalidToken = "authInvalidToken"
	// ErrorCodeAuthIPBlocked: client IP not on the admin allowlist (403).
	ErrorCodeAuthIPBlocked = "authIpBlocked"
)

type jsonErrorBody struct {
	Error string `json:"error"`
	// ErrorCode is additive; empty means "no registered code" and the field
	// is omitted from the wire body.
	ErrorCode string `json:"errorCode,omitempty"`
}

func jsonError(msg string) jsonErrorBody {
	return jsonErrorBody{Error: msg}
}

func jsonErrorWithCode(msg, code string) jsonErrorBody {
	return jsonErrorBody{Error: msg, ErrorCode: code}
}

func writeJSON(w http.ResponseWriter, statusCode int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(body)
}
