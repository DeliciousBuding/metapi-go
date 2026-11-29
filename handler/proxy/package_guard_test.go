package proxyhandler

import (
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/internal/pkgtestguard"
)

func TestPackageCouplingGuard(t *testing.T) {
	violations, scanned, err := pkgtestguard.CheckDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if scanned == 0 {
		t.Fatal("expected non-zero production files scanned")
	}
	if len(violations) > 0 {
		t.Fatalf("handler/proxy coupling violations:\n%s", strings.Join(violations, "\n"))
	}
}
