package auth

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ---------------------------------------------------------------------------
// Per-IP token-bucket rate limiter with periodic cleanup.
//
// Each IP gets its own *rate.Limiter. Idle entries older than 5 minutes
// are removed on subsequent requests.
// ---------------------------------------------------------------------------

// At capacity, preserve existing budgets and deny untracked clients until the
// next sweep frees space. A burst of new IPs cannot reset a live IP's quota.
const maxRateLimitEntries = 65_536
const rateLimitSweepInterval = time.Minute
const rateLimitIdleTTL = 5 * time.Minute

type ipRateLimiter struct {
	nextSweep time.Time
	mu        sync.Mutex
	limiters  map[string]*rateLimiterEntry
	rps       rate.Limit
	burst     int
}

type rateLimiterEntry struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

func newIPRateLimiter(rps, burst int) *ipRateLimiter {
	return &ipRateLimiter{
		limiters: make(map[string]*rateLimiterEntry),
		rps:      rate.Limit(rps),
		burst:    burst,
	}
}

// allow checks whether the given IP is within its rate limit. If the IP
// has no limiter yet, one is created with the configured rate and burst.
// Returns true if the request is allowed.
func (rl *ipRateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	now := time.Now()
	if !now.Before(rl.nextSweep) {
		for key, entry := range rl.limiters {
			if now.Sub(entry.lastSeen) > rateLimitIdleTTL {
				delete(rl.limiters, key)
			}
		}
		rl.nextSweep = now.Add(rateLimitSweepInterval)
	}
	entry, exists := rl.limiters[ip]
	if !exists {
		if len(rl.limiters) >= maxRateLimitEntries {
			rl.mu.Unlock()
			return false
		}
		entry = &rateLimiterEntry{
			limiter: rate.NewLimiter(rl.rps, rl.burst),
		}
		rl.limiters[ip] = entry
	}
	entry.lastSeen = now
	rl.mu.Unlock()
	return entry.limiter.Allow()
}

// ---------------------------------------------------------------------------
// Rate-limit middleware factories.
// ---------------------------------------------------------------------------

// AdminRateLimit returns middleware that rate-limits every request by IP
// using a token bucket with the given sustained rate (req/s) and burst.
//
// Intended for the /api/* route group (all admin endpoints).
func AdminRateLimit(rps, burst int) func(http.Handler) http.Handler {
	rl := newIPRateLimiter(rps, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := extractClientIP(r)
			if !rl.allow(ip) {
				w.Header().Set("Retry-After", "1")
				writeJSON(w, http.StatusTooManyRequests, jsonError("Too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// AuthRateLimit returns middleware that rate-limits ONLY /api/auth/*
// requests by IP (#1034). Login is the single surface that accepts the
// master token, so it gets a strict bucket regardless of the general admin
// bucket size. All other paths pass through without consuming tokens.
//
// Intended to be stacked alongside AdminRateLimit so auth endpoints are
// subject to both the general /api/ cap and this stricter cap.
func AuthRateLimit(rps, burst int) func(http.Handler) http.Handler {
	rl := newIPRateLimiter(rps, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/auth/") {
				next.ServeHTTP(w, r)
				return
			}
			ip := extractClientIP(r)
			if !rl.allow(ip) {
				w.Header().Set("Retry-After", "1")
				writeJSON(w, http.StatusTooManyRequests, jsonError("Too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OAuthRateLimit returns middleware that rate-limits ONLY /api/oauth/*
// requests by IP. All other paths pass through without consuming tokens.
//
// Intended to be stacked after AdminRateLimit so OAuth endpoints are subject
// to both the general /api/ cap and this stricter cap.
func OAuthRateLimit(rps, burst int) func(http.Handler) http.Handler {
	rl := newIPRateLimiter(rps, burst)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.URL.Path, "/api/oauth/") {
				next.ServeHTTP(w, r)
				return
			}
			ip := extractClientIP(r)
			if !rl.allow(ip) {
				w.Header().Set("Retry-After", "1")
				writeJSON(w, http.StatusTooManyRequests, jsonError("Too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ---------------------------------------------------------------------------
// Fixed-window per-IP RPM rate limiter for /v1 proxy routes.
//
// Unlike the token-bucket ipRateLimiter above (which is RPS-based and does
// not expose remaining/reset for standard X-RateLimit-* headers), this uses
// a simple fixed-window counter per IP per minute. The fixed-window model
// naturally provides Limit/Remaining/Reset values that map 1:1 to the
// conventional rate-limit response headers.
//
// In-memory only (sync.Mutex + map). Requests sweep idle entries at most once per minute.
// ---------------------------------------------------------------------------

// fixedWindowRateLimitResult holds the outcome of a fixed-window rate check.
type fixedWindowRateLimitResult struct {
	Allowed   bool
	Limit     int
	Remaining int
	ResetAt   time.Time
}

// fixedWindowIPRateLimiter is a per-IP fixed-window counter with a one-minute
// window. Each IP gets its own {count, resetAt} entry. When the current time
// passes resetAt, the window rolls over (count resets to 0, resetAt advances).
type fixedWindowIPRateLimiter struct {
	nextSweep time.Time
	mu        sync.Mutex
	windows   map[string]*fixedWindowEntry
	limit     int
	window    time.Duration
}

type fixedWindowEntry struct {
	count   int
	resetAt time.Time
}

// newFixedWindowIPRateLimiter creates a per-IP fixed-window limiter that allows
// at most limit requests per window per IP. A limit <= 0 means the limiter is
// disabled and allow() always returns Allowed=true.
func newFixedWindowIPRateLimiter(limit int) *fixedWindowIPRateLimiter {
	return &fixedWindowIPRateLimiter{
		windows: make(map[string]*fixedWindowEntry),
		limit:   limit,
		window:  time.Minute,
	}
}

// allow checks whether ip is within its per-minute request budget. On the
// first request (or after the window rolled over), a fresh window is created.
func (rl *fixedWindowIPRateLimiter) allow(ip string) fixedWindowRateLimitResult {
	if rl.limit <= 0 {
		return fixedWindowRateLimitResult{Allowed: true, Limit: 0, Remaining: 0, ResetAt: time.Time{}}
	}
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	if !now.Before(rl.nextSweep) {
		for key, entry := range rl.windows {
			if now.Sub(entry.resetAt) > rateLimitIdleTTL {
				delete(rl.windows, key)
			}
		}
		rl.nextSweep = now.Add(rateLimitSweepInterval)
	}
	entry, exists := rl.windows[ip]
	if !exists && len(rl.windows) >= maxRateLimitEntries {
		return fixedWindowRateLimitResult{Limit: rl.limit, ResetAt: rl.nextSweep}
	}
	if !exists || now.After(entry.resetAt) {
		entry = &fixedWindowEntry{count: 0, resetAt: now.Add(rl.window)}
		rl.windows[ip] = entry
	}
	entry.count++
	remaining := rl.limit - entry.count
	if remaining < 0 {
		remaining = 0
	}
	if entry.count > rl.limit {
		return fixedWindowRateLimitResult{Allowed: false, Limit: rl.limit, Remaining: 0, ResetAt: entry.resetAt}
	}
	return fixedWindowRateLimitResult{Allowed: true, Limit: rl.limit, Remaining: remaining, ResetAt: entry.resetAt}
}

// writeProxyRateLimitHeaders writes the conventional X-RateLimit-* response
// headers so compliant clients can back off intelligently.
func writeProxyRateLimitHeaders(w http.ResponseWriter, result fixedWindowRateLimitResult) {
	if result.Limit <= 0 {
		return
	}
	w.Header().Set("X-RateLimit-Limit", strconv.Itoa(result.Limit))
	w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))
	w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))
}

// ProxyRateLimit returns middleware that enforces a per-IP RPM cap on /v1 proxy
// routes using a fixed-window counter. rpm<=0 disables the limiter (pass-through).
//
// On limit exceedance it responds with 429 Too Many Requests, a JSON error body,
// Retry-After, and X-RateLimit-Limit/Remaining/Reset headers.
func ProxyRateLimit(rpm int) func(http.Handler) http.Handler {
	if rpm <= 0 {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(w, r)
			})
		}
	}
	rl := newFixedWindowIPRateLimiter(rpm)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := extractClientIP(r)
			result := rl.allow(ip)
			writeProxyRateLimitHeaders(w, result)
			if !result.Allowed {
				sec := int(time.Until(result.ResetAt).Seconds())
				if sec < 1 {
					sec = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(sec))
				writeProxyError(w, http.StatusTooManyRequests, "rate_limit_error", "rate_limit_exceeded",
					"Too many requests")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
