package oauth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

type directRefreshPromise struct {
	done   chan struct{}
	result *DirectCredentialResult
	err    error
}

var directRefreshMu sync.Mutex
var directRefreshes = map[directRefreshKey]*directRefreshPromise{}

func (key directRefreshKey) run(ctx context.Context, refresh func(context.Context) (*DirectCredentialResult, error)) (*DirectCredentialResult, error) {
	directRefreshMu.Lock()
	promise := directRefreshes[key]
	if promise == nil {
		promise = &directRefreshPromise{done: make(chan struct{})}
		directRefreshes[key] = promise
		go func() {
			refreshCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			promise.result, promise.err = refresh(refreshCtx)
			directRefreshMu.Lock()
			delete(directRefreshes, key)
			close(promise.done)
			directRefreshMu.Unlock()
		}()
	}
	directRefreshMu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-promise.done:
		return promise.result, promise.err
	}
}

// refreshOAuth serializes rotation under the credential lease, then publishes
// the winning token while holding the provider refresh-family lease.
func (key directRefreshKey) refreshOAuth(ctx context.Context, proxyURL *string, force bool, row *directCredentialRow) (*DirectCredentialResult, error) {
	db, id := key.db, key.id
	snapshot := *row
	lease, err := store.AcquireCredentialRefreshLease(ctx, db.DB, "direct", id)
	if err != nil {
		return nil, ErrDirectCredentialRefresh
	}
	defer releaseCredentialRefreshLease(lease)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	criticalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	ctx = criticalCtx
	row, err = loadDirectCredential(ctx, db, id)
	if err != nil {
		return nil, err
	}
	if row.Kind != snapshot.Kind || row.Provider != snapshot.Provider || row.ChannelID != snapshot.ChannelID || row.RawEndpoints != snapshot.RawEndpoints ||
		row.ChannelOrigin != snapshot.ChannelOrigin || row.ChannelSource != snapshot.ChannelSource || row.Origin != snapshot.Origin || row.SourceID != snapshot.SourceID {
		return nil, ErrDirectCredentialChanged
	}
	if row.Secret != snapshot.Secret || row.RawOAuth != snapshot.RawOAuth {
		if row.Secret != "" && row.State.ExpiresAt > time.Now().Add(3*time.Minute).UnixMilli() {
			return directCredentialResult(row), nil
		}
		return nil, ErrDirectCredentialChanged
	}
	def := GetProviderDefinition(directOAuthProvider(row.Provider))
	if def == nil || def.RefreshAccessToken == nil || row.State.RefreshToken == "" {
		return nil, ErrDirectCredentialUnavailable
	}
	provider := directOAuthProvider(row.Provider)
	family, err := acquireRefreshFamily(ctx, db, provider, row.State.ClientID, row.State.RefreshToken)
	if err != nil {
		return nil, err
	}
	defer releaseRefreshFamily(family)
	published := false
	defer func() {
		if !published && family.State == "refreshing" {
			markRefreshFamilyUncertain(ctx, family)
		}
	}()
	fresh, err := refreshFamilyWinner(ctx, db, family, provider, row.Secret, force)
	if err != nil {
		return nil, err
	}
	reuse := fresh != nil
	if !reuse {
		fresh, err = refreshFamilyWithRetry(ctx, family, provider, row.Secret, func(exchangeCtx context.Context) (*TokenSet, error) {
			return def.RefreshAccessToken(exchangeCtx, RefreshTokenInput{RefreshToken: row.State.RefreshToken, ClientID: row.State.ClientID, OAuth: &RefreshOAuthContext{ProjectID: row.State.ProjectID}, ProxyURL: proxyURL})
		})
	}
	if err != nil {
		// Providers can return response bodies containing tokens. Never return
		// their raw errors to proxy logging or management endpoints.
		if errors.Is(err, ErrOAuthRefreshUncertain) {
			return nil, ErrOAuthRefreshUncertain
		}
		if IsNonRetryable(err) {
			return nil, ErrDirectCredentialRevoked
		}
		return nil, ErrDirectCredentialRefresh
	}
	if fresh == nil || strings.TrimSpace(fresh.AccessToken) == "" || fresh.TokenExpiresAt <= time.Now().UnixMilli() {
		return nil, ErrOAuthRefreshUncertain
	}
	if row.State.AccountID != "" && fresh.AccountID != "" && row.State.AccountID != fresh.AccountID {
		return nil, ErrDirectCredentialChanged
	}
	next := row.State
	next.RefreshToken = coalesceStr(fresh.RefreshToken, next.RefreshToken)
	next.IDToken = coalesceStr(fresh.IDToken, next.IDToken)
	next.AccountID = coalesceStr(fresh.AccountID, next.AccountID)
	if !reuse {
		next.ProjectID = coalesceStr(fresh.ProjectID, next.ProjectID)
	}
	next.ExpiresAt = fresh.TokenExpiresAt
	err = key.publishOAuth(ctx, family, lease, row, fresh, next, reuse)
	if err != nil {
		if errors.Is(err, ErrDirectCredentialChanged) || errors.Is(err, ErrDirectCredentialUnavailable) || errors.Is(err, ErrOAuthRefreshUncertain) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, ErrDirectCredentialRefresh
	}
	published = true
	// Also recheck channel/credential enablement after the refresh. A source
	// replacement must never authorize sending the just-superseded token.
	current, err := verifyDirectRefreshPublication(ctx, db, id, row, fresh.AccessToken, next)
	if err != nil {
		return nil, err
	}
	return directCredentialResult(current), nil
}
