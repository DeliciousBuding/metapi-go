package router

import (
	"context"
	"embed"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/app"
	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/handler/admin"
	proxyhandler "github.com/deliciousbuding/metapi-go/handler/proxy"
	userhandler "github.com/deliciousbuding/metapi-go/handler/user"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/catalogsync"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

// New creates and configures the Chi router with the full middleware stack,
// route groups, SPA fallback, and asset caching.
func New(db *store.DB, cfg *config.Config, webFS embed.FS) chi.Router {
	r := chi.NewRouter()

	// 405 responses must not enumerate the supported methods for API paths:
	// chi's default handler answers "405 Allow: GET, POST" before any route
	// middleware (including auth and rate limiting) runs, which lets an
	// unauthenticated caller map the admin/proxy surface (audit L18). Answer
	// the same 404 shape as an unknown route instead. Non-API paths keep a
	// bodyless 405 without the Allow list.
	r.MethodNotAllowed(func(w http.ResponseWriter, req *http.Request) {
		if isAPIPath(req.URL.Path) {
			writeAPINotFound(w)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})

	// ---- Middleware stack ----
	r.Use(WithRequestID)
	r.Use(SecurityHeaders)
	r.Use(TrustedRealIP(cfg))
	r.Use(RequestLogger)
	r.Use(proxyhandler.RequestLifecycle(db))
	r.Use(Recoverer)
	r.Use(BodyLimitPathAware(cfg.RequestBodyLimit, cfg.FileUploadLimitBytes))

	// ---- /health and /ready (design addition, not in TS) ----
	// Registered before route groups so it bypasses auth middleware.
	r.With(CORS()).Get("/health", app.Health)
	r.With(CORS()).Get("/ready", app.Ready(db))

	// ---- /metrics (Prometheus text format, bypasses auth) ----
	r.With(CORS()).Get("/metrics", app.PrometheusHandler(db))

	// Admin route registrars use absolute /api/... paths so they can also be
	// tested on standalone routers. Keep this as a middleware group rather
	// than Route("/api"), otherwise production paths become /api/api/....
	// Server-side admin sessions (#1034): the UI authenticates with an
	// HttpOnly cookie minted at POST /api/auth/login; the master token stays
	// server-side. nil when the database is unavailable (handlers fail closed).
	sessions := auth.NewSessionManager(db,
		time.Duration(cfg.AdminSessionTTLMinutes)*time.Minute)
	userSessions := auth.NewUserSessionManager(db)
	userhandler.RegisterRoutes(r, db, userSessions, cfg.AdminSessionCookieSecure, func() userhandler.ModelCatalog {
		catalog, _ := app.TokenRouteDecisionRuntime()
		if catalog == nil {
			return nil
		}
		return catalog
	})

	r.Group(func(r chi.Router) {
		r.Use(AdminCORS(cfg))
		// Apply the per-IP admin bucket before authentication so rejected requests
		// also consume capacity. Auth and OAuth paths have stricter buckets.
		r.Use(auth.AdminRateLimit(
			resolveRateLimit(cfg.AdminRateLimitRPS, config.DefaultAdminRateLimitRPS),
			resolveRateLimit(cfg.AdminRateLimitBurst, config.DefaultAdminRateLimitBurst)))
		r.Use(auth.AuthRateLimit(
			resolveRateLimit(cfg.AuthRateLimitRPS, config.DefaultAuthRateLimitRPS),
			resolveRateLimit(cfg.AuthRateLimitBurst, config.DefaultAuthRateLimitBurst)))
		r.Use(auth.OAuthRateLimit(
			resolveRateLimit(cfg.OAuthRateLimitRPS, config.DefaultOAuthRateLimitRPS),
			resolveRateLimit(cfg.OAuthRateLimitBurst, config.DefaultOAuthRateLimitBurst)))
		// Dual-track admin auth: session cookie (UI) or Bearer master token
		// (external scripts) — see auth.AdminAuth (#1034).
		r.Use(auth.AdminAuth(sessions))
		// Cookie-authenticated admin writes must originate from the gateway's
		// own origin. SameSite=Strict blocks cross-site requests but not
		// sibling subdomains or other ports on the same host; Origin and
		// Sec-Fetch-Site close that gap. Non-browser clients send neither.
		r.Use(auth.SameOriginGuard(cfg.AdminCorsAllowedOrigins))
		// Sensitive operations (backup/key export, token rotation) require the
		// master token re-presented in X-Admin-Confirm-Token (#1034).
		r.Use(auth.RequireReauth())
		// Only validated cookie reads and writes extend the browser session.
		// Public lifecycle routes, rejected writes and Bearer auth have no actor ID.
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if auth.GetAdminSessionID(r.Context()) != "" {
					auth.RenewSessionCookie(w, r, sessions.TTL(), cfg.AdminSessionCookieSecure)
				}
				next.ServeHTTP(w, r)
			})
		})
		// B1: audit admin write operations.
		if db != nil {
			r.Use(admin.AuditMiddleware(db))
		}

		// /debug/vars moved behind admin auth
		r.Get("/api/debug/vars", app.MetricsHandler)

		// Build provenance for the About page. Registered outside the
		// db != nil block because every field comes from the linker or the
		// Go runtime, never the database.
		admin.RegisterAboutRoutes(r)

		// Session lifecycle (#1034): login/session/logout live on the public
		// AdminAuth allowlist; ws-ticket requires a live session. Registered
		// outside the db != nil block because the handlers fail closed (503)
		// when sessions is nil.
		admin.RegisterSessionRoutes(r, cfg, sessions)

		// Sites + Accounts + AccountTokens CRUD API
		if db != nil {
			// Load the in-process redirect registry so routing eligibility
			// and forward rewriting see canonical→actual mappings from boot.
			service.ReloadRedirectRegistry(context.Background(), db)
			admin.RegisterSitesRoutes(r, db)
			admin.RegisterGatewayUserRoutes(r, db)
			admin.RegisterUserBudgetRoutes(r, db)
			admin.RegisterUserActivationRoutes(r, db, userSessions)
			admin.RegisterAccountsRoutes(r, db, cfg)
			admin.RegisterAccountTokensRoutes(r, db)

			// Admin API routes
			admin.RegisterStatsRoutes(r, db)
			admin.RegisterSettingsRoutes(r, db, cfg)
			admin.RegisterDatabaseRoutes(r, db, cfg)
			admin.RegisterBackupRoutes(r, db)
			admin.RegisterNotifyRoutes(r)
			admin.RegisterMaintenanceRoutes(r, db)
			admin.RegisterDownstreamKeysRoutes(r, db)
			admin.RegisterEventsRoutes(r, db)
			admin.RegisterSearchRoutes(r, db)
			admin.RegisterTasksRoutes(r, db)
			// I1: accounts/sites global tag system.
			admin.RegisterTagsRoutes(r, db)
			// H1: product risk banners.
			admin.RegisterAnnouncementsRoutes(r, db)
			// K1a: model name redirects.
			admin.RegisterModelRedirectRoutes(r, db)
			// Read-only multiplier/rate overview.
			admin.RegisterModelRatesRoutes(r, db)
			// Model-catalog data source registry + manual/auto sync control.
			admin.RegisterCatalogSourceRoutes(r, catalogsync.NewStore(db))
			// B1: admin write-operation audit log.
			admin.RegisterAuditLogsRoutes(r, db)
			// C1: unified recurring-scheduler run history.
			admin.RegisterSchedulerStatusRoutes(r, db)
			admin.RegisterTestRoutes(r, db, cfg)
			admin.RegisterSiteAnnouncementsRoutes(r, db)
			admin.RegisterAuthSettingsRoutes(r, db)
			admin.RegisterCheckinRoutes(r, db, cfg)
			admin.RegisterTokenRoutesWithDeps(r, db, tokenRoutesDeps())
			admin.RegisterChannelTestRoutes(r, db, cfg)
			admin.RegisterImportedUpstreamRoutes(r, db)
			admin.RegisterUpdateCenterRoutes(r)
			admin.RegisterOauthRoutes(r, db)
			// Resin (#678): observability status endpoint for the
			// sticky-proxy-pool integration. Read-only surface.
			admin.RegisterResinRoutes(r, db, cfg)
		} else {
			slog.Warn("router: database not initialized, P3 routes skipped")
		}

		// Monitor configuration routes (/api/monitor/*) stay inside this
		// Bearer-gated group. The cookie-authenticated LDOH iframe proxy
		// (/monitor-proxy/*) is registered outside the group below.
		if db != nil {
			admin.RegisterMonitorRoutes(r, db, cfg)
		}
	})

	// The LDOH iframe proxy authenticates via the
	// HttpOnly meta_monitor_auth cookie — iframe sub-resource requests cannot
	// carry an Authorization header, so this surface must stay OUTSIDE the
	// Bearer AdminAuth group above (which answered 401 "Missing Authorization
	// header" and broke the iframe). The handler enforces its own cookie auth
	// (ensureMonitorAuth) and rejects ".." traversal paths.
	if db != nil {
		admin.RegisterMonitorProxyRoutes(r, db, cfg)
	}

	// /v1/* proxy routes → proxy rate limiting + proxy auth middleware.
	// Per-IP RPM limiter runs BEFORE auth so unauthenticated brute-force floods
	// are rejected without burning a DB lookup. The global-token cap runs AFTER
	// auth since it needs the resolved auth source to know whether the request
	// used the global PROXY_TOKEN (managed keys have their own RPM admission).
	r.Route("/v1", func(r chi.Router) {
		r.Use(ProxyWriteDeadline)
		r.Use(CORS())
		r.Use(auth.ProxyRateLimit(cfg.ProxyRateLimitRPM))
		r.Use(auth.ProxyAuth(db))
		proxyhandler.RegisterProxyRoutes(r)
		// Downstream-key-visible cross-site price catalog (not admin auth).
		// Mounted under /v1 so it inherits ProxyAuth; reuses the admin
		// modelPriceCompare data surface (no separate catalog to drift).
		if db != nil {
			admin.RegisterDownstreamPricingRoutes(r, db)
		}
	})

	// Non-/v1 proxy routes (chat alias, responses aliases, Gemini native paths).
	// Use an inline group instead of Route("/") so proxy auth only applies to
	// the exact registered proxy paths and does not shadow the SPA fallback.
	// Same rate-limiting stack as /v1: per-IP before auth, global-token after.
	r.Group(func(r chi.Router) {
		r.Use(ProxyWriteDeadline)
		r.Use(CORS())
		r.Use(auth.ProxyRateLimit(cfg.ProxyRateLimitRPM))
		r.Use(auth.ProxyAuth(db))
		proxyhandler.RegisterNonV1ProxyRoutes(r)
	})

	setupSPAFallback(r, webFS)

	// B2: live ops WebSocket. Mounted after the admin auth group because
	// browser WS cannot send headers — the endpoint redeems a one-time
	// ticket minted at POST /api/auth/ws-ticket (#1034) instead of ever
	// seeing the master token.
	admin.RegisterOpsWSRoutes(r, cfg, sessions)

	return r
}

func resolveRateLimit(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

// tokenRoutesDeps bridges app-published TokenRouter/RouteDecisionService into
// admin handlers without creating an app↔admin import cycle.
// Only assign non-nil concrete pointers so interface fields stay truly nil
// (avoid typed-nil interface traps).
func tokenRoutesDeps() admin.TokenRoutesDeps {
	router, decisions := app.TokenRouteDecisionRuntime()
	deps := admin.TokenRoutesDeps{}
	if router != nil {
		deps.Router = router
	}
	if decisions != nil {
		deps.Decisions = decisions
	}
	return deps
}

// isAPIPath reports whether the path belongs to the JSON API surface (admin
// /api/* or proxy /v1/*). The SPA fallback and the custom 405 handler use the
// same predicate so unreachable API routes never answer with HTML.
func isAPIPath(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/v1/")
}

// writeAPINotFound answers with the flat JSON 404 contract shared by the SPA
// fallback and the MethodNotAllowed handler.
func writeAPINotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte(`{"error":"Not found"}`))
}
