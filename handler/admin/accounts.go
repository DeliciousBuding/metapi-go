package admin

import (
	"time"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

// RegisterAccountsRoutes registers all /api/accounts routes.
func RegisterAccountsRoutes(r chi.Router, db *store.DB, cfg *config.Config) {
	handler := &accountsHandler{db: db, cfg: cfg}

	r.Get("/api/accounts", handler.listAccounts)
	r.Post("/api/accounts", handler.createAccount)
	r.Post("/api/accounts/login", handler.loginAccount)
	r.Post("/api/accounts/verify-token", handler.verifyToken)
	r.Post("/api/accounts/{id}/rebind-session", handler.rebindSession)
	r.Put("/api/accounts/{id}", handler.updateAccount)
	r.Delete("/api/accounts/{id}", handler.deleteAccount)
	r.Post("/api/accounts/batch", handler.batchAccounts)
	r.Post("/api/accounts/health/refresh", handler.healthRefresh)
	r.Get("/api/accounts/probe-history", handler.accountProbeHistory)
	r.Post("/api/accounts/{id}/balance", handler.refreshBalance)
	r.Get("/api/accounts/{id}/models", handler.getAccountModels)
	r.Post("/api/accounts/{id}/models/manual", handler.manualModels)
}

type accountsHandler struct {
	db  *store.DB
	cfg *config.Config
}

// The account list has a single unpaged snapshot.
const accountsSnapshotKey = "snapshot"

type accountsSnapshotCache struct{ ttlSnapshotCache[[]byte] }

func (c *accountsSnapshotCache) clear() {
	c.ttlSnapshotCache.clear()
	attentionRevision.Add(1)
}

func (c *accountsSnapshotCache) get() ([]byte, bool) {
	return c.ttlSnapshotCache.get(accountsSnapshotKey)
}

func (c *accountsSnapshotCache) set(data []byte) {
	c.ttlSnapshotCache.set(accountsSnapshotKey, data)
}

var globalAccountsCache = &accountsSnapshotCache{ttlSnapshotCache[[]byte]{ttl: 30 * time.Second, valid: nonNilSnapshot}}

func init() {
	// Site mutations invalidate process-local admin list cache via service hook.
	service.RegisterSiteProxyCacheInvalidator(globalAccountsCache.clear)
}
