//go:build ignore

// ci-plan is shared by local pushes and CI. It selects packages, never test names.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const module = "github.com/deliciousbuding/metapi-go"

var packageDir = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$`)

type plan struct {
	Mode             string          `json:"mode"`
	Reason           []string        `json:"reason"`
	Packages         []string        `json:"packages"`
	BehaviorPackages []string        `json:"behaviorPackages"`
	PGFixture        bool            `json:"pgFixture"`
	Workflows        bool            `json:"workflows"`
	LintPackages     []string        `json:"lintPackages"`
	Modules          bool            `json:"modules"`
	Backend          bool            `json:"backend"`
	Frontend         bool            `json:"frontend"`
	AllPackages      bool            `json:"allPackages"`
	Jobs             map[string]bool `json:"jobs"`
}

func git(args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %v: %w: %s", args, err, stderr.String())
	}
	return out, nil
}

func names(data []byte) []string {
	return strings.Split(strings.TrimSuffix(string(data), "\x00"), "\x00")
}

func makePlan(base, head, mode string, working bool) (plan, error) {
	p := plan{Mode: mode, Packages: []string{}, Modules: mode == "full", Reason: []string{}}
	if mode != "change" && mode != "full" && mode != "release" {
		return p, fmt.Errorf("invalid mode %q", mode)
	}
	if mode == "release" {
		p.finish()
		return p, nil
	}
	files, err := git("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return p, err
	}
	// Parse all build variants and test imports: reverse consumers on another OS
	// or behind the integration tag must not disappear from the impact graph.
	imports := map[string]map[string]bool{}
	for _, file := range names(files) {
		if !strings.HasSuffix(file, ".go") {
			continue
		}
		if _, err := os.Stat(file); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return p, err
		}
		ast, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			return p, fmt.Errorf("parse %s: %w", file, err)
		}
		dir := path.Dir(file)
		if !packageDir.MatchString(dir) {
			return p, fmt.Errorf("unsupported Go package directory %q", dir)
		}
		if imports[dir] == nil {
			imports[dir] = map[string]bool{}
		}
		for _, imp := range ast.Imports {
			name, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				return p, err
			}
			if strings.HasPrefix(name, module+"/") {
				imports[dir][strings.TrimPrefix(name, module+"/")] = true
			}
		}
	}
	if len(imports) == 0 {
		return p, fmt.Errorf("no Go packages; refusing empty scan")
	}
	changes := []string{}
	if mode == "change" {
		if base == "" || head == "" {
			return p, fmt.Errorf("change mode requires base and head")
		}
		// Keep both owners of a move in scope before and after commit.
		diffs := [][]string{{"diff", "--name-only", "--no-renames", "-z", base, head}}
		if working {
			diffs = append(diffs,
				[]string{"diff", "--name-only", "--no-renames", "-z", "HEAD"},
				[]string{"ls-files", "-z", "--others", "--exclude-standard"})
		}
		for _, args := range diffs {
			data, err := git(args...)
			if err != nil {
				return p, err
			}
			if len(data) > 0 {
				changes = append(changes, names(data)...)
			}
		}
	}
	selected := map[string]bool{}
	behavior := map[string]bool{}
	p.AllPackages = mode == "full" || len(changes) == 0
	if p.AllPackages {
		p.Reason = append(p.Reason, "full request or no attributable change")
	}
	for _, file := range changes {
		if strings.ContainsAny(file, "\r\n") {
			return p, fmt.Errorf("unsupported newline in changed path")
		}
		if strings.HasSuffix(file, ".md") && !strings.HasPrefix(file, "web/") {
			continue
		}
		dir := path.Dir(file)
		if dir == ".github/workflows" && (path.Ext(file) == ".yml" || path.Ext(file) == ".yaml") {
			p.Workflows = true
		}
		switch file {
		case "scripts/check-workflows.sh", "scripts/ci-plan.go", "scripts/ci_plan_test.go",
			"scripts/maintenance_image.py", "scripts/maintenance_image_test.py",
			"scripts/verify-change.sh", "scripts/verify_change_test.go", ".githooks/pre-push-project":
			p.Workflows = true
		}
		// Select directly changed owners, including their data fixtures. Reverse
		// importers are already covered by vet and the nightly integration suite.
		for pkg := dir; pkg != "."; pkg = path.Dir(pkg) {
			if imports[pkg] == nil {
				continue
			}
			// store and scheduler carry PostgreSQL-gated tests of their own
			// (PG_TEST_DSN), so a change to them runs the test-pg job too.
			if pkg == "internal/pgtest" || pkg == "store" || pkg == "scheduler" {
				p.PGFixture = true
			}
			for _, owner := range []string{"auth", "scheduler", "store", "config", "internal/ssrf"} {
				if pkg == owner || strings.HasPrefix(pkg, owner+"/") {
					behavior[pkg] = true
				}
			}
			break
		}
		if file == "go.mod" || file == "go.sum" {
			p.Modules = true
		}
		switch {
		case strings.HasPrefix(file, "docs/") && strings.HasSuffix(file, ".go"):
			p.AllPackages = true
			p.Reason = append(p.Reason, "contract gate: "+file)
		case strings.HasPrefix(file, "web/") && !strings.HasSuffix(file, ".go"):
			p.Frontend = true
			selected["web"] = true
			if !strings.HasPrefix(file, "web/src/") && !strings.HasPrefix(file, "web/public/") && !strings.HasSuffix(file, ".md") {
				p.AllPackages = true
				p.Reason = append(p.Reason, "frontend toolchain/config: "+file)
			}
		case strings.HasSuffix(file, ".go") && !strings.HasPrefix(file, "scripts/"):
			dir := path.Dir(file)
			if imports[dir] == nil {
				p.AllPackages = true
				p.Reason = append(p.Reason, "removed/unresolved Go package: "+file)
			} else {
				selected[dir] = true
			}
		case strings.HasPrefix(file, "docs/") && !strings.HasSuffix(file, ".go"):
			// Documentation always runs the complete docs contract suite below.
		default:
			p.AllPackages = true
			p.Reason = append(p.Reason, "shared build/config/fixture or unknown path: "+file)
		}
	}
	// Include transitive reverse dependencies, including external test packages.
	for changed := true; changed; {
		changed = false
		for pkg, deps := range imports {
			if selected[pkg] {
				continue
			}
			for dep := range deps {
				if selected[dep] {
					selected[pkg] = true
					changed = true
					break
				}
			}
		}
	}
	for pkg := range imports {
		if p.AllPackages || selected[pkg] {
			p.Packages = append(p.Packages, module+"/"+pkg)
		}
	}
	for pkg := range behavior {
		p.BehaviorPackages = append(p.BehaviorPackages, "./"+pkg)
	}
	sort.Strings(p.BehaviorPackages)
	sort.Strings(p.Packages)
	p.Backend = len(p.Packages) > 0
	if len(selected) > 0 && !p.Backend {
		return p, fmt.Errorf("changed code selected no packages")
	}
	if !p.AllPackages {
		p.Reason = append(p.Reason, "changed owners plus transitive production/test importers; docs contracts always run")
	}
	if p.AllPackages {
		p.Frontend, p.Backend = true, true
	}
	p.finish()
	return p, nil
}

func (p *plan) finish() {
	// golangci-lint takes local directory patterns, unlike go test/vet's
	// import paths. Keep the selected package set identical for both consumers.
	p.LintPackages = make([]string, 0, len(p.Packages))
	for _, pkg := range p.Packages {
		p.LintPackages = append(p.LintPackages, "./"+strings.TrimPrefix(pkg, module+"/"))
	}
	p.Jobs = map[string]bool{
		"lint": p.Backend, "vet": p.Backend, "vulncheck": p.Modules,
		"mod-verify": p.Modules, "secret-scan": p.Mode != "release", "docs-hygiene": p.Mode != "release",
		"frontend": p.Frontend, "web-dist": p.Backend || p.Frontend,
		"a11y": false, "test-sqlite": len(p.BehaviorPackages) > 0, "test-pg": p.PGFixture,
		"build": p.Backend, "test-e2e": false, "runtime-smoke-matrix": false,
	}
}

func verify(p plan, input string) error {
	var needs map[string]struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal([]byte(input), &needs); err != nil {
		return err
	}
	// Scope itself must have succeeded; skipped dependencies are accepted only
	// when the actual plan explicitly marked that check out of scope.
	if needs["scope"].Result != "success" {
		return fmt.Errorf("scope did not succeed")
	}
	if len(p.Jobs) != 14 || len(needs) != 15 {
		return fmt.Errorf("missing or unexpected prerequisites")
	}
	for job, required := range p.Jobs {
		want := "skipped"
		if required {
			want = "success"
		}
		if needs[job].Result != want {
			return fmt.Errorf("%s: got %q, require %s", job, needs[job].Result, want)
		}
	}
	return nil
}

func run() error {
	base := flag.String("base", "", "exact diff base (resolve merge-base before invocation)")
	head := flag.String("head", "HEAD", "diff head")
	mode := flag.String("mode", "change", "change, full or release")
	working := flag.Bool("worktree", false, "include staged, unstaged and untracked changes")
	check := flag.Bool("verify-needs", false, "verify PLAN_JSON and NEEDS_JSON instead of planning")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected arguments")
	}
	if *check {
		var p plan
		if err := json.Unmarshal([]byte(os.Getenv("PLAN_JSON")), &p); err != nil {
			return err
		}
		// Rebuild expected jobs; do not trust a caller-supplied jobs map.
		if !slices.Contains([]string{"change", "full", "release"}, p.Mode) {
			return fmt.Errorf("invalid plan mode")
		}
		if p.Mode == "full" && !p.AllPackages || p.AllPackages && (!p.Backend || !p.Frontend) || p.Backend != (len(p.Packages) > 0) || p.Frontend && !p.Backend || p.Mode == "release" && (p.AllPackages || p.Backend || p.Frontend || p.Modules) {
			return fmt.Errorf("inconsistent plan scope")
		}
		for _, pkg := range p.Packages {
			if !strings.HasPrefix(pkg, module+"/") || !packageDir.MatchString(strings.TrimPrefix(pkg, module+"/")) {
				return fmt.Errorf("invalid selected package %q", pkg)
			}
		}
		p.finish()
		return verify(p, os.Getenv("NEEDS_JSON"))
	}
	p, err := makePlan(*base, *head, *mode, *working)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(p)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "ci-plan:", err)
		os.Exit(1)
	}
}
