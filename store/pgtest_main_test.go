package store

import (
	"os"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
)

// Database-level migration fixtures derive a different database from this DSN.
// The per-process schema only exists in the original database.
var scratchBaseDSN = os.Getenv("PG_TEST_DSN")

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }
