package proxyhandler

import (
	"os"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/pgtest"
)

func TestMain(m *testing.M) {
	// Initialize config before tests run (PrepareCtx calls config.Get());
	// the hot-path failure judge / first-byte guard read the runtime
	// snapshot, so publish an empty baseline too.
	config.Set(&config.Config{
		ProxyMaxChannelAttempts: 10,
	})
	config.SetRuntime(&config.RuntimeSettings{})
	// Most proxy surface tests exercise the historical local stub path.
	// Production keeps the stub disabled unless this flag is set explicitly.
	os.Setenv("METAPI_ENABLE_PROXY_STUB", "1")
	// Media-download tests use loopback httptest CDNs; the production policy is
	// exercised explicitly in media_target_guard_test.go.
	mediaTargetAllowPrivate = true
	os.Exit(pgtest.Run(m))
}
