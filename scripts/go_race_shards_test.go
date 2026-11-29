package scripts

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoRaceShardsScript(t *testing.T) {
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not available")
	}
	root := filepath.Dir(mustWorkingDir(t))

	t.Run("runs interleaved shards cleanly on a real package", func(t *testing.T) {
		cmd := exec.Command("bash", "scripts/go-race-shards.sh", "./internal/ssrf", "2")
		cmd.Dir = root
		cmd.Env = append(cmd.Environ(), "METAPI_RACE_SHARD_NO_RACE=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go-race-shards failed: %v\n%s", err, out)
		}
		if !strings.Contains(string(out), "go-race-shards: PASS (./internal/ssrf") {
			t.Fatalf("expected PASS summary, got:\n%s", out)
		}
	})

	t.Run("rejects invalid shard count and zero-test package", func(t *testing.T) {
		badShards := exec.Command("bash", "scripts/go-race-shards.sh", "./internal/ssrf", "0")
		badShards.Dir = root
		if out, err := badShards.CombinedOutput(); err == nil {
			t.Fatalf("expected error for shards=0, got success:\n%s", out)
		}

		// Red/Break check: a package with zero tests must fail instead of passing vacuously.
		emptyPkg := exec.Command("bash", "scripts/go-race-shards.sh", "./internal/version", "2")
		emptyPkg.Dir = root
		emptyPkg.Env = append(emptyPkg.Environ(), "METAPI_RACE_SHARD_NO_RACE=1")
		out, err := emptyPkg.CombinedOutput()
		if err == nil {
			t.Fatalf("expected vacuous-pass refusal on zero-test package, got success:\n%s", out)
		}
		if !strings.Contains(string(out), "zero tests discovered") {
			t.Fatalf("expected zero-tests diagnostic, got:\n%s", out)
		}
	})
}
