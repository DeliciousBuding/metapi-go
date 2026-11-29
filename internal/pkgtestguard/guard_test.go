package pkgtestguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckDirDetectsViolationsAndVacuousScans(t *testing.T) {
	t.Run("clean package passes", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "ok.go"), []byte("package sample\nfunc Hello() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		violations, scanned, err := CheckDir(dir)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if scanned != 1 || len(violations) != 0 {
			t.Fatalf("scanned=%d violations=%v, want 1 / empty", scanned, violations)
		}
	})

	t.Run("red-check catches direct sqlx import and store.GetDB", func(t *testing.T) {
		dir := t.TempDir()
		badSrc := `package sample
import (
	"github.com/jmoiron/sqlx"
	st "github.com/deliciousbuding/metapi-go/store"
)
var _ *sqlx.DB
func bad() { _ = st.GetDB() }
`
		if err := os.WriteFile(filepath.Join(dir, "bad.go"), []byte(badSrc), 0o600); err != nil {
			t.Fatal(err)
		}
		violations, scanned, err := CheckDir(dir)
		if err != nil {
			t.Fatalf("unexpected err: %v", err)
		}
		if scanned != 1 || len(violations) != 2 {
			t.Fatalf("expected 2 violations, got scanned=%d violations=%v", scanned, violations)
		}
		joined := strings.Join(violations, "\n")
		if !strings.Contains(joined, "github.com/jmoiron/sqlx") || !strings.Contains(joined, "store.GetDB()") {
			t.Fatalf("missing expected diagnostics:\n%s", joined)
		}
	})

	t.Run("red-check refuses empty directory vacuous pass", func(t *testing.T) {
		dir := t.TempDir()
		if _, _, err := CheckDir(dir); err == nil || !strings.Contains(err.Error(), "vacuous scan") {
			t.Fatalf("expected vacuous scan error, got: %v", err)
		}
	})
}
