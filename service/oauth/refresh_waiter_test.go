package oauth

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/deliciousbuding/metapi-go/store"
)

func TestRefreshWaiterCancellationAndLeaderExit(t *testing.T) {
	for _, outcome := range []string{"rotation", "panic"} {
		t.Run(outcome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				db, cleanup := setupTestDB(t)
				defer cleanup()
				id := insertCodexTestAccount(t, db, "waiter", `{"oauth":{"provider":"codex","accountKey":"waiter","refreshToken":"synthetic-initial"}}`)
				provider := GetProviderDefinition("codex")
				before := provider.RefreshAccessToken
				defer func() { provider.RefreshAccessToken = before }()
				started, release := make(chan struct{}), make(chan struct{})
				provider.RefreshAccessToken = func(ctx context.Context, _ RefreshTokenInput) (*TokenSet, error) {
					close(started)
					<-release
					if outcome == "panic" {
						panic("synthetic provider panic")
					}
					return &TokenSet{AccessToken: "synthetic-success", RefreshToken: "synthetic-rotated"}, ctx.Err()
				}
				leaderCtx, cancelLeader := context.WithCancel(context.Background())
				defer cancelLeader()
				leaderErr := make(chan error, 1)
				leaderPanic := make(chan any, 1)
				go func() {
					defer func() { leaderPanic <- recover() }()
					_, err := RefreshAccessTokenSingleflightContext(leaderCtx, db, id)
					leaderErr <- err
				}()
				<-started
				wait := func(ctx context.Context) <-chan error {
					done := make(chan error, 1)
					go func() { _, err := RefreshAccessTokenSingleflightContext(ctx, db, id); done <- err }()
					return done
				}
				waiterCtx, cancelWaiter := context.WithCancel(context.Background())
				defer cancelWaiter()
				canceled, joined := wait(waiterCtx), wait(context.Background())
				synctest.Wait()
				cancelWaiter()
				cancelLeader()
				if err := <-canceled; !errors.Is(err, context.Canceled) {
					t.Fatalf("canceled waiter got %v", err)
				}
				select {
				case <-joined:
					t.Fatal("unrelated waiter left before publication")
				default:
				}
				close(release)
				recovered := <-leaderPanic
				err := <-joined
				if outcome == "panic" {
					if recovered != "synthetic provider panic" || err == nil || err.Error() != "OAuth refresh interrupted" {
						t.Fatalf("leader panic=%v, waiter error=%v", recovered, err)
					}
					_, retryErr := RefreshAccessTokenSingleflight(db, id)
					if !errors.Is(retryErr, ErrOAuthRefreshUncertain) {
						t.Fatalf("next caller did not observe uncertain rotation: %v", retryErr)
					}
					return
				}
				if recovered != nil || err != nil || <-leaderErr != nil {
					t.Fatalf("rotation failed: panic=%v waiter=%v", recovered, err)
				}
				var account store.Account
				if err := db.Get(&account, `SELECT * FROM accounts WHERE id=?`, id); err != nil {
					t.Fatal(err)
				}
				if account.AccessToken != "synthetic-success" || GetOauthInfoFromAccount(&account).RefreshToken != "synthetic-rotated" {
					t.Fatal("rotated credentials were not persisted")
				}
			})
		})
	}
}
