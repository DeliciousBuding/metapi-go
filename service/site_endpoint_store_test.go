package service

import (
	"os"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

func TestReplaceSiteEndpointsRollsBackOnInvalidTarget(t *testing.T) {
	for _, dialect := range []string{store.DialectSQLite, store.DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			dsn := ":memory:"
			if dialect == store.DialectPostgres {
				dsn = os.Getenv("PG_TEST_DSN")
				if dsn == "" {
					t.Skip("PG_TEST_DSN not set")
				}
			}
			db, err := store.Open(dialect, dsn, false)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err := store.AutoMigrate(db); err != nil {
				t.Fatal(err)
			}
			const original = "https://original.example.test"
			id, err := CreateSite(db, map[string]any{
				"name": "test", "url": "https://site.example.test", "platform": "openai",
				"apiEndpoints": []store.SiteAPIEndpoint{{URL: original, Enabled: true}},
			})
			if err != nil {
				t.Fatal(err)
			}
			err = UpdateSite(db, id, map[string]any{
				"apiEndpoints": []store.SiteAPIEndpoint{
					{URL: "https://replacement.example.test", Enabled: true},
					{URL: "http://169.254.169.254", Enabled: true},
				},
			})
			if err == nil || !strings.Contains(err.Error(), "link-local") {
				t.Fatalf("expected rejected endpoint, got %v", err)
			}
			endpoints, err := LoadSiteAPIEndpoints(db, []int64{id, id + 1})
			if err != nil {
				t.Fatal(err)
			}
			if len(endpoints) != 1 || len(endpoints[id]) != 1 || endpoints[id][0].URL != original {
				t.Fatalf("endpoints after rollback: %+v", endpoints)
			}
		})
	}
}
