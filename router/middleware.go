package router

import (
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/proxybody"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/go-chi/cors"
)

// CORS returns a CORS middleware handler configured for Metapi.
// It is intentionally permissive for public health and proxy endpoints.
func CORS() func(http.Handler) http.Handler {
	return cors.Handler(corsOptions([]string{"*"}))
}

// AdminCORS returns a CORS middleware for admin API routes. By default it does
// not allow cross-origin browser access; operators can opt in with
// ADMIN_CORS_ALLOWED_ORIGINS for separately hosted admin frontends.
func AdminCORS(cfg *config.Config) func(http.Handler) http.Handler {
	if cfg == nil || len(cfg.AdminCorsAllowedOrigins) == 0 {
		return func(next http.Handler) http.Handler {
			return next
		}
	}
	return cors.Handler(corsOptions(cfg.AdminCorsAllowedOrigins))
}

func corsOptions(allowedOrigins []string) cors.Options {
	return cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		ExposedHeaders:   []string{"Link", "X-Request-Id"},
		AllowCredentials: false,
		MaxAge:           300,
	}
}

// ProxyWriteDeadline re-arms the connection write deadline for the proxy
// surface (/v1 plus the non-/v1 proxy aliases).
//
// net/http arms that deadline from Server.WriteTimeout (60s, see
// app.newHTTPServer) immediately after the request header is read, so it also
// covers the time the handler spends waiting for the upstream. That inverted
// against the executor's whole-request ceiling (90s, or 2x the configured
// first-byte window): a buffered response arriving between 61s and 90s was
// killed while being written back to the client. proxy.WriteBudget is derived
// from the same SSOT as the executor ceiling, so the write side can no longer
// be shorter than the request side, while admin routes keep the strict 60s.
//
// SSE relays replace this one-shot budget: the relay arms a short downstream
// write deadline around each write+flush (PROXY_STREAM_WRITE_TIMEOUT_SEC) and
// clears it between chunks. A healthy stream is therefore never bounded by
// total elapsed time, while a client that stops reading cannot block the
// relay indefinitely.
func ProxyWriteDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(proxyWriteBudget()))
		next.ServeHTTP(w, r)
	})
}

// proxyWriteBudget reads the first-byte window from the published runtime
// settings. RuntimeSafe (not Runtime) because the middleware can be exercised
// by tests that never publish config.
func proxyWriteBudget() time.Duration {
	firstByteSec := 0
	if rt := config.RuntimeSafe(); rt != nil {
		firstByteSec = rt.ProxyFirstByteTimeoutSec
	}
	return proxy.WriteBudget(firstByteSec)
}

// BodyLimit enforces a maximum request body size using http.MaxBytesReader.
// Returns a middleware that wraps the request body so that reads beyond the
// limit return an error, causing the handler to receive a closed body.
func BodyLimit(limitBytes int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if limitBytes > 0 {
				proxybody.Limit(w, r, int64(limitBytes))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// isFileUploadPath reports whether the given request path targets a multipart
// upload route that should use the higher file-upload body limit instead of
// the general RequestBodyLimit. Covers /v1/files (POST upload) and
// /v1/images/* (POST edits/variations may carry multipart image payloads).
func isFileUploadPath(path string) bool {
	if path == "/v1/files" {
		return true
	}
	if strings.HasPrefix(path, "/v1/images/") {
		return true
	}
	return false
}

// AnonymousRequestBodyLimit caps unauthenticated POST bodies on the session
// lifecycle surface. Login carries one short master token and logout/session
// carry no meaningful body, so 8 KiB is ample; the global 20 MB admin limit
// would let an unauthenticated client allocate tens of MB per request. This
// mirrors NewAPI's AnonymousRequestBodyLimit (see the security audit M15 and
// §6.9): the anonymous bucket is separate from the authenticated and proxy
// limits, which keep their configured values.
const AnonymousRequestBodyLimit = 8 << 10 // 8 KiB

// isAnonymousAuthPath reports whether the request targets one of the public
// session-lifecycle routes that accept a request body without admin auth.
// Only POST is limited: GET /api/auth/session is a bodyless probe.
func isAnonymousAuthPath(method, path string) bool {
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/api/auth/login", "/api/auth/logout", "/api/auth/session":
		return true
	}
	return false
}

// writeBodyLimitError emits a 413 Request Entity Too Large response with a
// JSON error body, so clients receive a clean rejection instead of a silently
// truncated body. The body limit is mounted globally, so the shape follows
// the surface: /api and /auth keep the flat {"error": "..."} admin contract,
// everything else (the /v1 proxy surface and its aliases) gets the
// OpenAI-shaped envelope the proxy auth middleware and handlers emit.
func writeBodyLimitError(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusRequestEntityTooLarge)
	if strings.HasPrefix(r.URL.Path, "/api") || strings.HasPrefix(r.URL.Path, "/auth") {
		_, _ = w.Write([]byte(`{"error":"Request body too large"}`))
		return
	}
	_, _ = w.Write([]byte(`{"error":{"message":"Request body too large","type":"invalid_request_error"}}`))
}

// BodyLimitPathAware enforces a maximum request body size, selecting between a
// general limit and a higher file-upload limit based on the request path.
// Multipart upload routes (/v1/files, /v1/images/*) use the higher
// fileUploadLimitBytes; all other paths use defaultLimitBytes. The public
// session-lifecycle POSTs are additionally capped at AnonymousRequestBodyLimit
// so an unauthenticated caller cannot make the server buffer a multi-MB body
// before authentication runs.
//
// A Content-Length that already exceeds the selected limit is rejected early
// with a 413 JSON response before the handler runs, so the client gets a
// clean error instead of a truncated read. For chunked requests (no
// Content-Length) http.MaxBytesReader still caps the body as a safety net.
func BodyLimitPathAware(defaultLimitBytes, fileUploadLimitBytes int) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := defaultLimitBytes
			if isFileUploadPath(r.URL.Path) && fileUploadLimitBytes > 0 {
				limit = fileUploadLimitBytes
			}
			if isAnonymousAuthPath(r.Method, r.URL.Path) &&
				(limit == 0 || limit > AnonymousRequestBodyLimit) {
				limit = AnonymousRequestBodyLimit
			}
			if limit > 0 {
				if r.ContentLength > int64(limit) {
					writeBodyLimitError(w, r)
					return
				}
				proxybody.Limit(w, r, int64(limit))
			}
			next.ServeHTTP(w, r)
		})
	}
}
