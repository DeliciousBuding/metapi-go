package oauth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

var directFlights refreshFlights[*DirectCredentialResult]

func (record refreshRecord) runDirectRefresh(ctx context.Context, refresh func(context.Context) (*DirectCredentialResult, error)) (*DirectCredentialResult, error) {
	call, finish := directFlights.join(record)
	if finish != nil {
		go func() {
			var result *DirectCredentialResult
			err := ErrDirectCredentialRefresh
			// The leader runs in a detached goroutine. Its callers can only receive
			// the credential-free fallback if the provider panics.
			defer func() {
				_ = recover()
				finish(result, err)
			}()
			refreshCtx, cancel := detachedRefreshContext(ctx)
			defer cancel()
			result, err = refresh(refreshCtx)
		}()
	}
	return call.wait(ctx)
}

// refreshOAuth serializes rotation under the credential lease, then publishes
// the winning token while holding the provider refresh-family lease.
func (record refreshRecord) refreshOAuth(ctx context.Context, proxyURL *string, force bool, row *directCredentialRow) (*DirectCredentialResult, error) {
	db, id := record.db, record.id
	snapshot := *row
	lease, err := record.acquireLease(ctx)
	if err != nil {
		return nil, err
	}
	defer releaseCredentialRefreshLease(lease)
	criticalCtx, cancel := detachedRefreshContext(ctx)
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
	exchange := refreshExchange{
		def: def, accessToken: row.Secret, force: force,
		input: RefreshTokenInput{
			RefreshToken: row.State.RefreshToken, ClientID: row.State.ClientID,
			OAuth: &RefreshOAuthContext{ProjectID: row.State.ProjectID}, ProxyURL: proxyURL,
		},
	}
	return rotateCredential(ctx, record, lease, exchange, func(ctx context.Context, fresh *TokenSet, reuse bool) (*refreshPublication[*DirectCredentialResult], error) {
		return record.buildDirectPublication(ctx, row, fresh, reuse)
	})
}

func safeDirectExchangeFailure(err error) error {
	if errors.Is(err, ErrOAuthRefreshUncertain) {
		return ErrOAuthRefreshUncertain
	}
	if IsNonRetryable(err) {
		return ErrDirectCredentialRevoked
	}
	return ErrDirectCredentialRefresh
}

func (record refreshRecord) buildDirectPublication(ctx context.Context, row *directCredentialRow, fresh *TokenSet, reuse bool) (*refreshPublication[*DirectCredentialResult], error) {
	if fresh.TokenExpiresAt <= time.Now().UnixMilli() {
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
	update := func(tx *store.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `UPDATE upstream_credentials SET secret=?,oauth_state=?
		WHERE id=? AND kind=? AND enabled=? AND secret=? AND oauth_state=? AND channel_id=? AND origin_key=? AND source_id=?
		AND EXISTS(SELECT 1 FROM upstream_channels c WHERE c.id=upstream_credentials.channel_id AND c.enabled=? AND c.provider=? AND c.endpoint_config=? AND c.origin_key=? AND c.source_id=?)`,
			fresh.AccessToken, next, record.id, store.DirectCredentialOAuth, true, row.Secret, row.RawOAuth, row.ChannelID, row.Origin, row.SourceID, true, row.Provider, row.RawEndpoints, row.ChannelOrigin, row.ChannelSource)
	}
	verify := func(checkCtx context.Context) (*DirectCredentialResult, error) {
		current, err := verifyDirectRefreshPublication(checkCtx, record.db, record.id, row, fresh.AccessToken, next)
		if err != nil {
			return nil, err
		}
		return directCredentialResult(current), nil
	}
	return &refreshPublication[*DirectCredentialResult]{refreshToken: next.RefreshToken, update: update, verify: verify}, nil
}
