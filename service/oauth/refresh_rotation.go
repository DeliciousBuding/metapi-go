package oauth

import (
	"context"
	"database/sql"
	"strings"

	"github.com/deliciousbuding/metapi-go/store"
)

type refreshRecord struct {
	db    *store.DB
	id    int64
	scope string
}

func (record refreshRecord) changedError() error {
	if record.scope == "account" {
		return ErrAccountChangedDuringRefresh
	}
	return ErrDirectCredentialChanged
}

func (record refreshRecord) acquireLease(ctx context.Context) (*store.CredentialRefreshLease, error) {
	lease, err := store.AcquireCredentialRefreshLease(ctx, record.db, record.scope, record.id)
	if err != nil {
		if record.scope == "direct" {
			return nil, ErrDirectCredentialRefresh
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		releaseCredentialRefreshLease(lease)
		return nil, err
	}
	return lease, nil
}

type refreshExchange struct {
	def          *OAuthProviderDefinition
	input        RefreshTokenInput
	accessToken  string
	sessionToken string
	force        bool
}

// Build the successor once. Publication retries use the same values and CAS,
// and verification reads the current credential after the commit.
type refreshPublication[T any] struct {
	refreshToken string
	update       func(*store.Tx) (sql.Result, error)
	verify       func(context.Context) (T, error)
}

func rotateCredential[T any](ctx context.Context, record refreshRecord, lease *store.CredentialRefreshLease, exchange refreshExchange, buildNext func(context.Context, *TokenSet, bool) (*refreshPublication[T], error)) (T, error) {
	var zero T
	provider := string(exchange.def.Metadata.Provider)
	managed := record.scope == "account"
	family, err := acquireRefreshFamily(ctx, record.db, provider, exchange.input.ClientID, exchange.input.RefreshToken)
	if err != nil {
		if managed {
			if ctx.Err() != nil {
				return zero, ctx.Err()
			}
			return zero, safeAccountRefreshFailure(err)
		}
		return zero, err
	}
	defer releaseRefreshFamily(family)
	// Direct refresh already has a bounded context from its record lease.
	// A managed caller can cancel up until it owns the family as well.
	if managed {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		var cancel context.CancelFunc
		ctx, cancel = detachedRefreshContext(ctx)
		defer cancel()
	}
	defer func() {
		if family.State == "refreshing" {
			markRefreshFamilyUncertain(ctx, family)
		}
	}()
	fresh, err := refreshFamilyWinner(ctx, record.db, family, provider, exchange.accessToken, exchange.force)
	if err != nil {
		return zero, err
	}
	reuse := fresh != nil
	if !reuse {
		fresh, err = exchange.refresh(ctx, family)
		if err != nil {
			if managed {
				return zero, safeAccountRefreshFailure(err)
			}
			return zero, safeDirectExchangeFailure(err)
		}
	}
	if fresh == nil || strings.TrimSpace(fresh.AccessToken) == "" {
		return zero, ErrOAuthRefreshUncertain
	}
	next, err := buildNext(ctx, fresh, reuse)
	if err != nil {
		return zero, err
	}
	if err := publishRefreshedCredential(ctx, family, lease, record, reuse, next); err != nil {
		return zero, err
	}
	return next.verify(ctx)
}
