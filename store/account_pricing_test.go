package store

import (
	"errors"
	"os"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestAccountPricingSnapshotBothDialects(t *testing.T) {
	for _, dialect := range []string{DialectSQLite, DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := ":memory:"
			if dialect == DialectPostgres {
				if os.Getenv("PG_TEST_DSN") == "" {
					t.Skip("PG_TEST_DSN not set")
				}
				dsn = os.Getenv("PG_TEST_DSN")
			}
			db, err := Open(dialect, dsn, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if dialect == DialectPostgres {
				pgtest.Reset(t, db.DB)
			}
			if err := AutoMigrate(db); err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{`INSERT INTO sites (id,name,url,platform) VALUES (100,'Synthetic','https://synthetic.example','newapi')`, `INSERT INTO accounts (id,site_id,access_token) VALUES (100,100,'synthetic-only')`} {
				if _, err := db.Exec(q); err != nil {
					t.Fatal(err)
				}
			}
			ctx := t.Context()
			tx, err := db.BeginTxx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if _, err := LoadAccountPricingSource(ctx, tx, 100); err != nil {
				t.Fatal(err)
			}
			if dialect == DialectPostgres {
				// A second connection must not be able to change either identity
				// between the verification read and the pricing write.
				for _, table := range []string{"accounts", "sites"} {
					_, err := db.ExecContext(ctx, "SELECT id FROM "+table+" WHERE id=100 FOR NO KEY UPDATE NOWAIT")
					var pgErr *pgconn.PgError
					if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
						t.Fatalf("%s not locked during publication: %v", table, err)
					}
				}
			}
			row := AccountPricingSnapshot{AccountID: 100, Payload: `{"models":[]}`, FetchedAt: "2026-10-18T01:00:00Z", AttemptedAt: "2026-10-18T01:00:00Z"}
			if err := SaveAccountPricingTx(ctx, tx, row); err != nil {
				t.Fatal(err)
			}
			got, err := LoadAccountPricingTx(ctx, tx, 100)
			if err != nil || got != row {
				t.Fatalf("snapshot round trip: %+v err=%v", got, err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			rows, err := ListAccountPricing(ctx, db, " AND a.id=?", 100)
			if err != nil || len(rows) != 1 || rows[0].AccountPricingSnapshot != row || rows[0].Site.ID != 100 {
				t.Fatalf("joined snapshot count=%d err=%v", len(rows), err)
			}
			if _, err := db.Exec(`DELETE FROM accounts WHERE id=100`); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.Get(&count, `SELECT COUNT(*) FROM account_pricing`); err != nil || count != 0 {
				t.Fatalf("cascade count=%d err=%v", count, err)
			}
		})
	}
}
