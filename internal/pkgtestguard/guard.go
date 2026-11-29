// Package pkgtestguard provides reusable in-package architectural guard checks
// so high-churn packages enforce their own zero-sqlx / zero-store.GetDB()
// invariants whenever `go test ./<pkg>` runs locally, without waiting for
// `go test ./docs`.
package pkgtestguard

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const (
	sqlxImportPath  = "github.com/jmoiron/sqlx"
	storeImportPath = "github.com/deliciousbuding/metapi-go/store"
)

// CheckDir scans non-test Go files directly inside dir and returns violations
// for direct github.com/jmoiron/sqlx imports, raw *sqlx.DB references, or
// store.GetDB() calls. Returns an error if dir cannot be read, any file fails
// to parse, or zero production Go files are scanned (refusing vacuous pass).
func CheckDir(dir string) ([]string, int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, fmt.Errorf("read dir %s: %w", dir, err)
	}
	var violations []string
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		scanned++
		fullPath := filepath.Join(dir, name)
		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, fullPath, nil, 0)
		if perr != nil {
			return nil, scanned, fmt.Errorf("parse %s: %w", fullPath, perr)
		}
		storeAliases := map[string]bool{}
		for _, imp := range file.Imports {
			ipath, uerr := strconv.Unquote(imp.Path.Value)
			if uerr != nil {
				continue
			}
			if ipath == sqlxImportPath {
				violations = append(violations, fmt.Sprintf("%s: forbidden direct import %q", name, sqlxImportPath))
			}
			if ipath == storeImportPath {
				alias := "store"
				if imp.Name != nil && imp.Name.Name != "_" && imp.Name.Name != "." {
					alias = imp.Name.Name
				}
				storeAliases[alias] = true
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if sel.Sel.Name == "GetDB" && storeAliases[ident.Name] {
				pos := fset.Position(sel.Pos())
				violations = append(violations, fmt.Sprintf("%s:%d: forbidden store.GetDB() reference", name, pos.Line))
			}
			return true
		})
	}
	if scanned == 0 {
		return nil, 0, fmt.Errorf("vacuous scan: zero production Go files found in %s", dir)
	}
	sort.Strings(violations)
	return violations, scanned, nil
}
