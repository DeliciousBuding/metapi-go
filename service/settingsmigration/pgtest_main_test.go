package settingsmigration

import (
	"os"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }
