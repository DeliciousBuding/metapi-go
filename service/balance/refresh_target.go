package balance

import (
	"context"
	"errors"
	"log/slog"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/alert"
	"github.com/deliciousbuding/metapi-go/store"
)

var errBalanceTargetChanged = errors.New("account or site changed during balance refresh")

func withBalanceTarget(ctx context.Context, db *store.DB, expected *service.AccountWithSite, event *alert.AccountAlert, apply func(*store.Tx, *service.AccountWithSite) error) error {
	var send bool
	err := service.WithAccountTarget(ctx, db, expected, func(tx *store.Tx, current *service.AccountWithSite) error {
		if err := apply(tx, current); err != nil || event == nil {
			return err
		}
		return bestEffortBalanceWrite(tx, current.Account.ID, "alert event", func() error {
			var err error
			send, err = event.RecordEvent(tx)
			return err
		})
	})
	if errors.Is(err, service.ErrAccountTargetChanged) {
		return errBalanceTargetChanged
	}
	if err != nil {
		return err
	}
	if send {
		event.Send(config.RuntimeSafe())
	}
	return nil
}

// History and events remain best effort. A failed statement in PostgreSQL
// would otherwise abort the balance/health update in the same transaction.
func bestEffortBalanceWrite(tx *store.Tx, accountID int64, name string, write func() error) error {
	if _, err := tx.Exec("SAVEPOINT balance_optional"); err != nil {
		return err
	}
	if err := write(); err != nil {
		slog.Warn("balance refresh: optional write failed", "operation", name, "accountID", accountID, "error", err)
		if _, err := tx.Exec("ROLLBACK TO SAVEPOINT balance_optional"); err != nil {
			return err
		}
	}
	_, err := tx.Exec("RELEASE SAVEPOINT balance_optional")
	return err
}
