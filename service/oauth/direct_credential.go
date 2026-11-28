package oauth

import (
	"context"
	"errors"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/gcpsa"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/jmoiron/sqlx"
)

var (
	ErrDirectCredentialUnavailable = errors.New("direct credential unavailable")
	ErrDirectCredentialExpired     = errors.New("direct OAuth credential expired; replace or refresh the credential")
	ErrDirectCredentialRefresh     = errors.New("direct OAuth refresh failed")
	ErrDirectCredentialRevoked     = errors.New("direct OAuth refresh rejected; replace the credential")
	ErrDirectCredentialChanged     = errors.New("direct credential changed during refresh; retry selection")
)

type DirectCredentialResult struct {
	AccessToken string `json:"-"`
	Kind        string `json:"kind"`
	Provider    string `json:"provider"`
	AccountID   string `json:"accountId,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
}

func (DirectCredentialResult) String() string { return "DirectCredentialResult([REDACTED])" }

type directRefreshKey struct {
	db *sqlx.DB
	id int64
}

func loadDirectCredential(ctx context.Context, db *sqlx.DB, id int64) (*directCredentialRow, error) {
	if db == nil || id <= 0 {
		return nil, ErrDirectCredentialUnavailable
	}
	var row directCredentialRow
	if err := db.GetContext(ctx, &row, db.Rebind(`SELECT k.channel_id,k.origin_key,k.source_id,k.secret,k.kind,k.oauth_state,k.gcp_service_account,k.enabled,c.origin_key AS channel_origin,c.source_id AS channel_source,c.provider,c.endpoint_config,c.enabled AS channel_enabled FROM upstream_credentials k JOIN upstream_channels c ON c.id=k.channel_id WHERE k.id=?`), id); err != nil {
		return nil, ErrDirectCredentialUnavailable
	}
	if err := row.validate(); err != nil {
		return nil, err
	}
	return &row, nil
}

// ResolveDirectCredential reads current storage after selection. Refresh tokens
// never enter route caches. Concurrent requests share one refresh per DB/id;
// caller cancellation cannot cancel another request's refresh.
func ResolveDirectCredential(ctx context.Context, db *sqlx.DB, id int64, proxyURL *string, forceRefresh bool) (*DirectCredentialResult, error) {
	row, err := loadDirectCredential(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if row.Kind == store.DirectCredentialAPIKey || row.Kind == store.DirectCredentialNone {
		return directCredentialResult(row), nil
	}
	if row.Kind == store.DirectCredentialGCPServiceAccount && row.State.RefreshToken == "" {
		// Cached-token fast path; the slow path exchanges via the singleflight
		// below. The refresh-token distinction does not apply to SA exchange.
		now := time.Now().UnixMilli()
		if !forceRefresh && row.State.ExpiresAt > now+3*60*1000 && row.Secret != "" {
			return directCredentialResult(row), nil
		}
		return resolveGCPCredential(ctx, db, id, proxyURL)
	}
	now := time.Now().UnixMilli()
	if !forceRefresh && row.Secret != "" && row.State.ExpiresAt > now+3*60*1000 {
		return directCredentialResult(row), nil
	}
	if row.State.RefreshToken == "" {
		if !forceRefresh && (row.State.ExpiresAt == 0 || row.State.ExpiresAt > now) {
			return directCredentialResult(row), nil
		}
		return nil, ErrDirectCredentialExpired
	}
	key := directRefreshKey{db: db, id: id}
	return key.run(ctx, func(refreshCtx context.Context) (*DirectCredentialResult, error) {
		return refreshDirectCredential(refreshCtx, db, id, proxyURL, forceRefresh)
	})
}

// resolveGCPCredential exchanges the service-account material for an access
// token under the shared per-credential singleflight, then caches it in
// secret + oauth_state.expiresAt with the same optimistic-concurrency guard
// as OAuth refresh.
func resolveGCPCredential(ctx context.Context, db *sqlx.DB, id int64, proxyURL *string) (*DirectCredentialResult, error) {
	return (directRefreshKey{db: db, id: id}).run(ctx, func(exchangeCtx context.Context) (*DirectCredentialResult, error) {
		return exchangeGCPCredential(exchangeCtx, db, id, proxyURL)
	})
}

func exchangeGCPCredential(ctx context.Context, db *sqlx.DB, id int64, proxyURL *string) (*DirectCredentialResult, error) {
	row, err := loadDirectCredential(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if row.Kind != store.DirectCredentialGCPServiceAccount || row.GCPMaterial == nil {
		return nil, ErrDirectCredentialUnavailable
	}
	token, expiresAt, err := gcpsa.Exchange(ctx, *row.GCPMaterial, proxyURL)
	if err != nil {
		if errors.Is(err, gcpsa.ErrExchangeRejected) {
			return nil, ErrDirectCredentialRevoked
		}
		return nil, ErrDirectCredentialRefresh
	}
	next := store.DirectOAuthState{ExpiresAt: expiresAt}
	result, err := db.ExecContext(ctx, db.Rebind(`UPDATE upstream_credentials SET secret=?,oauth_state=?
		WHERE id=? AND kind=? AND enabled=? AND secret=? AND oauth_state=? AND gcp_service_account=?
		AND channel_id=? AND origin_key=? AND source_id=?
		AND EXISTS(SELECT 1 FROM upstream_channels c WHERE c.id=upstream_credentials.channel_id AND c.enabled=? AND c.provider=? AND c.endpoint_config=? AND c.origin_key=? AND c.source_id=?)`),
		token, next, id, store.DirectCredentialGCPServiceAccount, true, row.Secret, row.RawOAuth, *row.GCPMaterial,
		row.ChannelID, row.Origin, row.SourceID, true, row.Provider, row.RawEndpoints, row.ChannelOrigin, row.ChannelSource)
	if err != nil {
		return nil, ErrDirectCredentialRefresh
	}
	if count, err := result.RowsAffected(); err != nil || count != 1 {
		// Another process or DB handle may have exchanged the exact same
		// GCP service-account material concurrently and published a fresh
		// cached token. Re-read and verify all identity/material/channel
		// fields still match before reusing it.
		current, loadErr := loadDirectCredential(ctx, db, id)
		if loadErr == nil &&
			current.Kind == row.Kind &&
			current.Provider == row.Provider &&
			current.ChannelID == row.ChannelID &&
			current.RawEndpoints == row.RawEndpoints &&
			current.ChannelOrigin == row.ChannelOrigin &&
			current.ChannelSource == row.ChannelSource &&
			current.Origin == row.Origin &&
			current.SourceID == row.SourceID &&
			coalesceStrPtr(current.GCPMaterial) == coalesceStrPtr(row.GCPMaterial) &&
			current.Secret != "" &&
			current.State.ExpiresAt > time.Now().Add(3*time.Minute).UnixMilli() {
			return directCredentialResult(current), nil
		}
		return nil, ErrDirectCredentialChanged
	}
	// Recheck enablement after the exchange; a mid-flight replacement must
	// never authorize the just-superseded token.
	current, err := verifyDirectRefreshPublication(ctx, db, id, row, token, next)
	if err != nil {
		return nil, err
	}
	return directCredentialResult(current), nil
}

func refreshDirectCredential(ctx context.Context, db *sqlx.DB, id int64, proxyURL *string, force bool) (*DirectCredentialResult, error) {
	row, err := loadDirectCredential(ctx, db, id)
	if err != nil {
		return nil, err
	}
	return refreshDirectCredentialSnapshot(ctx, db, id, proxyURL, force, row)
}

func refreshDirectCredentialSnapshot(ctx context.Context, db *sqlx.DB, id int64, proxyURL *string, force bool, row *directCredentialRow) (*DirectCredentialResult, error) {
	if row.Kind != store.DirectCredentialOAuth || (!force && row.Secret != "" && row.State.ExpiresAt > time.Now().Add(3*time.Minute).UnixMilli()) {
		return directCredentialResult(row), nil
	}
	return (directRefreshKey{db: db, id: id}).refreshOAuth(ctx, proxyURL, force, row)
}

func (key directRefreshKey) publishOAuth(ctx context.Context, family *store.CredentialRefreshFamily, lease *store.CredentialRefreshLease, row *directCredentialRow, fresh *TokenSet, next store.DirectOAuthState, reuse bool) error {
	db, id := key.db, key.id
	verify := func(checkCtx context.Context) error {
		_, err := verifyDirectRefreshPublication(checkCtx, db, id, row, fresh.AccessToken, next)
		return err
	}
	return publishRefreshedCredential(ctx, family, lease, reuse, store.OAuthRefreshFingerprint(family.Provider, next.RefreshToken), "direct", id, ErrDirectCredentialChanged, func(tx *sqlx.Tx) error {
		result, err := tx.ExecContext(ctx, db.Rebind(`UPDATE upstream_credentials SET secret=?,oauth_state=?
		WHERE id=? AND kind=? AND enabled=? AND secret=? AND oauth_state=? AND channel_id=? AND origin_key=? AND source_id=?
		AND EXISTS(SELECT 1 FROM upstream_channels c WHERE c.id=upstream_credentials.channel_id AND c.enabled=? AND c.provider=? AND c.endpoint_config=? AND c.origin_key=? AND c.source_id=?)`),
			fresh.AccessToken, next, id, store.DirectCredentialOAuth, true, row.Secret, row.RawOAuth, row.ChannelID, row.Origin, row.SourceID, true, row.Provider, row.RawEndpoints, row.ChannelOrigin, row.ChannelSource)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrDirectCredentialChanged
		}
		return nil
	}, verify)
}

func verifyDirectRefreshPublication(ctx context.Context, db *sqlx.DB, id int64, row *directCredentialRow, accessToken string, next store.DirectOAuthState) (*directCredentialRow, error) {
	current, err := loadDirectCredential(ctx, db, id)
	if err != nil {
		return nil, err
	}
	expectedOAuth, err := next.Value()
	if err != nil || current.Kind != row.Kind || current.Provider != row.Provider || current.ChannelID != row.ChannelID ||
		current.RawEndpoints != row.RawEndpoints || current.Secret != accessToken || current.RawOAuth != expectedOAuth ||
		current.ChannelOrigin != row.ChannelOrigin || current.ChannelSource != row.ChannelSource || current.Origin != row.Origin || current.SourceID != row.SourceID ||
		coalesceStrPtr(current.GCPMaterial) != coalesceStrPtr(row.GCPMaterial) {
		return nil, ErrDirectCredentialChanged
	}
	return current, nil
}
