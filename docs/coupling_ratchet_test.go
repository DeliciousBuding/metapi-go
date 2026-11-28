package docs_test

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
	"testing"
)

// Scan repository Go sources across build tags, excluding tests, fixtures,
// build artifacts, local worktrees and vendored code.
//   - Direct github.com/jmoiron/sqlx imports are forbidden across every layer
//     outside store/, internal/pgtest/, and the few service packages that still
//     use sqlx.Rows for map scans.
//   - Raw *sqlx.DB type references are forbidden in all production Go files
//     outside store/ and internal/pgtest/ (including exported store/ functions,
//     which must take *store.DB).
//   - store.GetDB references are forbidden in all production Go files everywhere.

// noSQLXImportSubtrees enumerates top-level or subpackage subtrees whose
// production Go files must never import github.com/jmoiron/sqlx directly.
var noSQLXImportSubtrees = []string{
	"app",
	"auth",
	"cmd",
	"config",
	"handler",
	"platform",
	"proxy",
	"router",
	"routing",
	"scheduler",
	"transform",
	"service/alert",
	"service/balance",
	"service/catalogsync",
	"service/channelplugins",
	"service/checkin",
	"service/daily",
	"service/events",
	"service/oauth",
	"service/settingsmigration",
	"service/upstream",
}

func isForbiddenSQLXImportPkg(pkg string) bool {
	for _, prefix := range noSQLXImportSubtrees {
		if pkgInSubtree(pkg, prefix) {
			return true
		}
	}
	return false
}

type couplingScan struct {
	scannedByGroup  map[string]int
	forbiddenSQLX   map[string]bool
	rawSQLXDBRefs   map[string]int
	storeExportedDB map[string][]string
	storeGetDB      map[string]int
}

func scanCouplingRatchets(root string) (couplingScan, error) {
	res := couplingScan{
		scannedByGroup:  map[string]int{},
		forbiddenSQLX:   map[string]bool{},
		rawSQLXDBRefs:   map[string]int{},
		storeExportedDB: map[string][]string{},
		storeGetDB:      map[string]int{},
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "node_modules" || name == "dist" ||
				name == ".claude" || name == "worktrees" || name == ".worktrees" ||
				name == ".dev-local" || name == ".local" || name == "vendor" ||
				name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		relDirPath, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return err
		}
		pkg := filepath.ToSlash(relDirPath)
		fset := token.NewFileSet()
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return fmt.Errorf("parse %s: %w", path, perr)
		}
		topGroup := pkg
		if i := strings.IndexByte(pkg, '/'); i >= 0 {
			topGroup = pkg[:i]
		}
		res.scannedByGroup[topGroup]++
		relFilePath, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relFile := filepath.ToSlash(relFilePath)

		storeAliases := map[string]bool{}
		sqlxAliases := map[string]bool{}
		unqualifiedGetDB := pkg == "store"
		unqualifiedSQLX := false
		for _, imp := range file.Imports {
			ipath, uerr := strconv.Unquote(imp.Path.Value)
			if uerr != nil {
				return fmt.Errorf("unquote import in %s: %w", path, uerr)
			}
			if ipath == "github.com/jmoiron/sqlx" {
				if isForbiddenSQLXImportPkg(pkg) {
					res.forbiddenSQLX[relFile] = true
				}
				if imp.Name != nil {
					switch imp.Name.Name {
					case "_":
					case ".":
						unqualifiedSQLX = true
					default:
						sqlxAliases[imp.Name.Name] = true
					}
				} else {
					sqlxAliases["sqlx"] = true
				}
			}
			if ipath == modulePath+"/store" {
				if imp.Name != nil {
					switch imp.Name.Name {
					case "_":
						continue
					case ".":
						unqualifiedGetDB = true
					default:
						storeAliases[imp.Name.Name] = true
					}
				} else {
					storeAliases["store"] = true
				}
			}
		}

		if (len(sqlxAliases) > 0 || unqualifiedSQLX) && !pkgInSubtree(pkg, "store") && !pkgInSubtree(pkg, "internal/pgtest") {
			if count := countRawSQLXDBRefs(file, sqlxAliases, unqualifiedSQLX); count > 0 {
				res.rawSQLXDBRefs[relFile] = count
			}
		}
		if (len(sqlxAliases) > 0 || unqualifiedSQLX) && pkgInSubtree(pkg, "store") {
			if funcs := findStoreExportedSQLXDBParams(file, sqlxAliases, unqualifiedSQLX); len(funcs) > 0 {
				res.storeExportedDB[relFile] = funcs
			}
		}

		if len(storeAliases) > 0 || unqualifiedGetDB {
			if count := countStoreGetDBRefs(file, storeAliases, unqualifiedGetDB, pkg == "store"); count > 0 {
				res.storeGetDB[relFile] = count
			}
		}
		return nil
	})
	return res, err
}

// countRawSQLXDBRefs counts references to sqlx.DB (typically *sqlx.DB) in a file
// that imports github.com/jmoiron/sqlx.
func countRawSQLXDBRefs(file *ast.File, sqlxAliases map[string]bool, unqualifiedSQLX bool) int {
	count := 0
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			if ident, ok := node.X.(*ast.Ident); ok && node.Sel.Name == "DB" && sqlxAliases[ident.Name] {
				count++
			}
		case *ast.StarExpr:
			if unqualifiedSQLX {
				if ident, ok := node.X.(*ast.Ident); ok && ident.Name == "DB" {
					count++
				}
			}
		}
		return true
	})
	return count
}

// findStoreExportedSQLXDBParams returns exported package-level functions in
// store/ whose parameter list accepts *sqlx.DB instead of *store.DB.
func findStoreExportedSQLXDBParams(file *ast.File, sqlxAliases map[string]bool, unqualifiedSQLX bool) []string {
	var hits []string
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name == nil || !ast.IsExported(fn.Name.Name) || fn.Type == nil || fn.Type.Params == nil {
			continue
		}
		found := false
		ast.Inspect(fn.Type.Params, func(n ast.Node) bool {
			if found {
				return false
			}
			switch node := n.(type) {
			case *ast.SelectorExpr:
				if ident, ok := node.X.(*ast.Ident); ok && node.Sel.Name == "DB" && sqlxAliases[ident.Name] {
					found = true
				}
			case *ast.StarExpr:
				if unqualifiedSQLX {
					if ident, ok := node.X.(*ast.Ident); ok && ident.Name == "DB" {
						found = true
					}
				}
			}
			return !found
		})
		if found {
			hits = append(hits, fn.Name.Name)
		}
	}
	sort.Strings(hits)
	return hits
}

// countStoreGetDBRefs counts references to store.GetDB (calls or function
// values, including dot imports and same-package calls inside package store)
// while skipping declarations (struct/interface fields, labels, type names,
// parameter/variable declarations) and identifiers shadowed by local or
// file-level value/type declarations.
func countStoreGetDBRefs(file *ast.File, storeAliases map[string]bool, unqualifiedGetDB, isStorePkg bool) int {
	// Collect top-level package declarations that shadow an import alias or GetDB.
	// Inside package store itself, `func GetDB()` is the target symbol, not a shadow.
	topDeclared := map[string]bool{}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name != nil {
				if !(isStorePkg && d.Name.Name == "GetDB") {
					topDeclared[d.Name.Name] = true
				}
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, name := range s.Names {
						topDeclared[name.Name] = true
					}
				case *ast.TypeSpec:
					topDeclared[s.Name.Name] = true
				}
			}
		}
	}

	// Track identifiers that are NOT value references to an unqualified GetDB:
	// selector RHS (`x.GetDB`), composite-literal keys (`T{GetDB: v}`), struct
	// fields, interface methods, and labels.
	nonValueIdent := map[*ast.Ident]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			nonValueIdent[node.Sel] = true
		case *ast.KeyValueExpr:
			if k, ok := node.Key.(*ast.Ident); ok {
				nonValueIdent[k] = true
			}
		case *ast.Field:
			for _, name := range node.Names {
				nonValueIdent[name] = true
			}
		case *ast.LabeledStmt:
			if node.Label != nil {
				nonValueIdent[node.Label] = true
			}
		case *ast.BranchStmt:
			if node.Label != nil {
				nonValueIdent[node.Label] = true
			}
		case *ast.FuncDecl:
			if node.Name != nil {
				nonValueIdent[node.Name] = true
			}
		case *ast.TypeSpec:
			if node.Name != nil {
				nonValueIdent[node.Name] = true
			}
		case *ast.ValueSpec:
			for _, name := range node.Names {
				nonValueIdent[name] = true
			}
		}
		return true
	})

	count := 0
	var walk func(n ast.Node, scopes []map[string]bool)
	isShadowed := func(name string, scopes []map[string]bool) bool {
		if topDeclared[name] {
			return true
		}
		for i := len(scopes) - 1; i >= 0; i-- {
			if scopes[i][name] {
				return true
			}
		}
		return false
	}
	addFieldNames := func(scope map[string]bool, list *ast.FieldList) {
		if list == nil {
			return
		}
		for _, f := range list.List {
			for _, name := range f.Names {
				if name != nil && name.Name != "_" {
					scope[name.Name] = true
				}
			}
		}
	}
	// addRecvTypeParams registers generic receiver type parameters (e.g.
	// `func (r *Reader[store, T]) ...`) in the method scope so type parameter
	// identifiers shadowing an import alias are not mistaken for the store package.
	addRecvTypeParams := func(scope map[string]bool, list *ast.FieldList) {
		if list == nil {
			return
		}
		for _, f := range list.List {
			typ := f.Type
			if star, ok := typ.(*ast.StarExpr); ok {
				typ = star.X
			}
			switch idx := typ.(type) {
			case *ast.IndexExpr:
				if id, ok := idx.Index.(*ast.Ident); ok && id.Name != "_" {
					scope[id.Name] = true
				}
			case *ast.IndexListExpr:
				for _, elem := range idx.Indices {
					if id, ok := elem.(*ast.Ident); ok && id.Name != "_" {
						scope[id.Name] = true
					}
				}
			}
		}
	}

	walk = func(n ast.Node, scopes []map[string]bool) {
		if n == nil {
			return
		}
		switch node := n.(type) {
		case *ast.FuncDecl:
			scope := map[string]bool{}
			addFieldNames(scope, node.Recv)
			addRecvTypeParams(scope, node.Recv)
			if node.Type != nil {
				addFieldNames(scope, node.Type.TypeParams)
				addFieldNames(scope, node.Type.Params)
				addFieldNames(scope, node.Type.Results)
			}
			next := append(scopes, scope)
			if node.Type != nil {
				walk(node.Type, next)
			}
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.FuncLit:
			scope := map[string]bool{}
			if node.Type != nil {
				addFieldNames(scope, node.Type.Params)
				addFieldNames(scope, node.Type.Results)
			}
			next := append(scopes, scope)
			if node.Type != nil {
				walk(node.Type, next)
			}
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.BlockStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			for _, stmt := range node.List {
				walk(stmt, next)
			}
			return
		case *ast.IfStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.Init, next)
			walk(node.Cond, next)
			if node.Body != nil {
				walk(node.Body, next)
			}
			walk(node.Else, next)
			return
		case *ast.ForStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.Init, next)
			walk(node.Cond, next)
			walk(node.Post, next)
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.RangeStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.X, scopes)
			if node.Tok == token.DEFINE {
				if id, ok := node.Key.(*ast.Ident); ok && id.Name != "_" {
					scope[id.Name] = true
				}
				if id, ok := node.Value.(*ast.Ident); ok && id.Name != "_" {
					scope[id.Name] = true
				}
			} else {
				// Non-defining range targets (e.g. `for m[store.GetDB()] = range xs`)
				// are arbitrary LHS expressions and must still be walked.
				walk(node.Key, scopes)
				walk(node.Value, scopes)
			}
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.SwitchStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.Init, next)
			walk(node.Tag, next)
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.TypeSwitchStmt:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.Init, next)
			if assign, ok := node.Assign.(*ast.AssignStmt); ok && assign.Tok == token.DEFINE {
				for _, rhs := range assign.Rhs {
					walk(rhs, next)
				}
				for _, lhs := range assign.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
						scope[id.Name] = true
					}
				}
			} else {
				walk(node.Assign, next)
			}
			if node.Body != nil {
				walk(node.Body, next)
			}
			return
		case *ast.CaseClause:
			for _, expr := range node.List {
				walk(expr, scopes)
			}
			scope := map[string]bool{}
			next := append(scopes, scope)
			for _, stmt := range node.Body {
				walk(stmt, next)
			}
			return
		case *ast.CommClause:
			scope := map[string]bool{}
			next := append(scopes, scope)
			walk(node.Comm, next)
			for _, stmt := range node.Body {
				walk(stmt, next)
			}
			return
		case *ast.AssignStmt:
			for _, rhs := range node.Rhs {
				walk(rhs, scopes)
			}
			if node.Tok == token.DEFINE && len(scopes) > 0 {
				top := scopes[len(scopes)-1]
				for _, lhs := range node.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name != "_" {
						top[id.Name] = true
					}
				}
			} else {
				for _, lhs := range node.Lhs {
					walk(lhs, scopes)
				}
			}
			return
		case *ast.ValueSpec:
			if node.Type != nil {
				walk(node.Type, scopes)
			}
			for _, val := range node.Values {
				walk(val, scopes)
			}
			if len(scopes) > 0 {
				top := scopes[len(scopes)-1]
				for _, name := range node.Names {
					if name != nil && name.Name != "_" {
						top[name.Name] = true
					}
				}
			}
			return
		case *ast.TypeSpec:
			// Local `type store = ...` or `type GetDB ...` shadows the import
			// alias or dot-imported symbol in the enclosing block scope. Still
			// walk TypeParams and Type expressions (e.g. array length
			// expressions like `type T [len([1]func() *store.DB{store.GetDB})]int`).
			if len(scopes) > 0 && node.Name != nil && node.Name.Name != "_" {
				scopes[len(scopes)-1][node.Name.Name] = true
			}
			typeScope := map[string]bool{}
			addFieldNames(typeScope, node.TypeParams)
			next := append(scopes, typeScope)
			if node.TypeParams != nil {
				walk(node.TypeParams, next)
			}
			walk(node.Type, next)
			return
		case *ast.StructType:
			// Field names are excluded via nonValueIdent; still walk field types
			// because array-length expressions inside a field type may reference store.GetDB.
			if node.Fields != nil {
				for _, f := range node.Fields.List {
					walk(f.Type, scopes)
				}
			}
			return
		case *ast.InterfaceType:
			if node.Methods != nil {
				for _, m := range node.Methods.List {
					walk(m.Type, scopes)
				}
			}
			return
		case *ast.SelectorExpr:
			if ident, ok := node.X.(*ast.Ident); ok {
				if node.Sel.Name == "GetDB" && storeAliases[ident.Name] && !isShadowed(ident.Name, scopes) {
					count++
					return
				}
			}
			walk(node.X, scopes)
			return
		case *ast.Ident:
			if unqualifiedGetDB && node.Name == "GetDB" && !nonValueIdent[node] && !isShadowed("GetDB", scopes) {
				count++
			}
			return
		}

		ast.Inspect(n, func(child ast.Node) bool {
			if child == nil || child == n {
				return true
			}
			walk(child, scopes)
			return false
		})
	}

	for _, decl := range file.Decls {
		walk(decl, nil)
	}
	return count
}

func TestCouplingRatchets(t *testing.T) {
	root := repoRoot(t)
	scan, err := scanCouplingRatchets(root)
	if err != nil {
		t.Fatal(err)
	}
	var missing []string
	for _, group := range append([]string{"cmd"}, boundaryGroups...) {
		if scan.scannedByGroup[group] == 0 {
			missing = append(missing, group)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("gate would pass vacuously: no production Go files scanned for %v", missing)
	}

	if len(scan.forbiddenSQLX) > 0 {
		var files []string
		for f := range scan.forbiddenSQLX {
			files = append(files, f)
		}
		sort.Strings(files)
		t.Errorf("direct sqlx import forbidden in non-tx layers (%d file(s)):\n  %s\nUse *store.DB methods instead of importing github.com/jmoiron/sqlx directly.",
			len(files), strings.Join(files, "\n  "))
	}

	if len(scan.rawSQLXDBRefs) > 0 {
		var files []string
		for f := range scan.rawSQLXDBRefs {
			files = append(files, f)
		}
		sort.Strings(files)
		for _, f := range files {
			t.Errorf("%s: found %d production reference(s) to sqlx.DB outside store/; accept *store.DB instead", f, scan.rawSQLXDBRefs[f])
		}
	}

	if len(scan.storeExportedDB) > 0 {
		var files []string
		for f := range scan.storeExportedDB {
			files = append(files, f)
		}
		sort.Strings(files)
		for _, f := range files {
			t.Errorf("%s: exported store helper(s) accept *sqlx.DB (%s); accept *store.DB instead", f, strings.Join(scan.storeExportedDB[f], ", "))
		}
	}

	for path, count := range scan.storeGetDB {
		t.Errorf("%s: found %d production reference(s) to store.GetDB; pass *store.DB explicitly", path, count)
	}
}

func TestCouplingRatchetScannerDetectsEdgeCases(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"cmd/server/main.go": `package main
import "github.com/deliciousbuding/metapi-go/store"
func main() { _ = store.GetDB() }
`,
		"handler/admin/bad_sqlx.go": `package admin
import "github.com/jmoiron/sqlx"
var _ *sqlx.DB
`,
		"handler/proxy/raw_sqlx.go": "package proxyhandler\nimport _ `github.com/jmoiron/sqlx`\n",
		"handler/admin/clean.go": `package admin
func ok() {}
`,
		"scheduler/bad_sqlx.go": `package scheduler
import "github.com/jmoiron/sqlx"
var _ *sqlx.Tx
`,
		"service/checkin/bad_sqlx.go": `package checkin
import "github.com/jmoiron/sqlx"
var _ *sqlx.Tx
`,
		"service/backup/raw_db.go": `package backup
import sq "github.com/jmoiron/sqlx"
func Bad(db *sq.DB) {}
func Good(rows *sq.Rows) {}
`,
		"service/oauth/bad_sqlx.go": `package oauth
import "github.com/jmoiron/sqlx"
var _ *sqlx.Tx
`,
		"service/upstream/bad_sqlx.go": `package upstream
import "github.com/jmoiron/sqlx"
var _ *sqlx.Tx
`,
		"service/alias_and_funcval.go": `package service
import dbstore "github.com/deliciousbuding/metapi-go/store"
var getter = dbstore.GetDB
func f(xs []int) {
	m := map[*dbstore.DB]int{}
	for m[dbstore.GetDB()] = range xs {}
	_ = dbstore.GetDB()
	_ = getter()
}
`,
		"service/dot_import.go": `package service
import . "github.com/deliciousbuding/metapi-go/store"
type Holder struct { GetDB int }
type Getter interface { GetDB() int }
func f() {
	h := Holder{GetDB: 1}
	_ = h.GetDB
	_ = GetDB()
	fn := GetDB
	_ = fn()
}
`,
		"service/shadowed.go": `package service
import "github.com/deliciousbuding/metapi-go/store"
type fakeStore struct{}
func (fakeStore) GetDB() int { return 0 }
type Reader[T interface{ GetDB() int }] struct{ value T }
func (r *Reader[store]) Read() int { return store.GetDB(r.value) }
func shadowedParam(store fakeStore) int { return store.GetDB() }
func shadowedLocal(s fakeStore) int {
	store := s
	return store.GetDB()
}
func shadowedTypeAlias() any {
	type store = fakeStore
	return store.GetDB
}
func realCall() { _ = store.GetDB() }
`,
		"service/type_expr_ref.go": `package service
import "github.com/deliciousbuding/metapi-go/store"
type Table [len([1]func() *store.DB{store.GetDB})]int
`,
		"store/internal_caller.go": `package store
func LoadSomething() { _ = GetDB() }
`,
		"store/bootstrap_def.go": `package store
func GetDB() *DB { return nil }
`,
		"store/exported_sqlx.go": `package store
import "github.com/jmoiron/sqlx"
func BadHelper(db *sqlx.DB) {}
func internalHelper(db *sqlx.DB) {}
func GoodHelper(db *DB) {}
`,
		"internal/pgtest/fixture.go": `package pgtest
import "github.com/jmoiron/sqlx"
func Open() *sqlx.DB { return nil }
`,
		"service/testdata/ignored.go": `package testdata
import "github.com/deliciousbuding/metapi-go/store"
func f() { _ = store.GetDB() }
`,
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	scan, err := scanCouplingRatchets(root)
	if err != nil {
		t.Fatal(err)
	}
	if scan.scannedByGroup["handler"] != 3 || scan.scannedByGroup["service"] != 8 || scan.scannedByGroup["store"] != 3 || scan.scannedByGroup["scheduler"] != 1 {
		t.Fatalf("unexpected scannedByGroup: %v", scan.scannedByGroup)
	}
	for _, bad := range []string{"handler/admin/bad_sqlx.go", "handler/proxy/raw_sqlx.go", "scheduler/bad_sqlx.go", "service/checkin/bad_sqlx.go", "service/oauth/bad_sqlx.go", "service/upstream/bad_sqlx.go"} {
		if !scan.forbiddenSQLX[bad] {
			t.Fatalf("expected forbiddenSQLX to flag %s, got: %v", bad, scan.forbiddenSQLX)
		}
	}
	if scan.forbiddenSQLX["handler/admin/clean.go"] || scan.forbiddenSQLX["service/backup/raw_db.go"] {
		t.Fatalf("unexpected false positive in forbiddenSQLX: %v", scan.forbiddenSQLX)
	}
	if got := scan.rawSQLXDBRefs["service/backup/raw_db.go"]; got != 1 {
		t.Fatalf("rawSQLXDBRefs[service/backup/raw_db.go] = %d, want 1", got)
	}
	if got := scan.rawSQLXDBRefs["handler/admin/bad_sqlx.go"]; got != 1 {
		t.Fatalf("rawSQLXDBRefs[handler/admin/bad_sqlx.go] = %d, want 1", got)
	}
	if _, ok := scan.rawSQLXDBRefs["internal/pgtest/fixture.go"]; ok {
		t.Fatalf("internal/pgtest must be excluded from rawSQLXDBRefs: %v", scan.rawSQLXDBRefs)
	}
	if got := scan.storeExportedDB["store/exported_sqlx.go"]; len(got) != 1 || got[0] != "BadHelper" {
		t.Fatalf("storeExportedDB[store/exported_sqlx.go] = %v, want [BadHelper]", got)
	}
	if got := scan.storeGetDB["service/alias_and_funcval.go"]; got != 3 {
		t.Fatalf("alias_and_funcval count = %d, want 3 (var + range LHS + direct call)", got)
	}
	if got := scan.storeGetDB["service/dot_import.go"]; got != 2 {
		t.Fatalf("dot_import count = %d, want 2 (struct/interface field/key ignored)", got)
	}
	if got := scan.storeGetDB["service/shadowed.go"]; got != 1 {
		t.Fatalf("shadowed count = %d, want 1 (param/local/type-alias/generic-recv shadows ignored)", got)
	}
	if got := scan.storeGetDB["service/type_expr_ref.go"]; got != 1 {
		t.Fatalf("type_expr_ref count = %d, want 1 (array-len type expr detected)", got)
	}
	if got := scan.storeGetDB["store/internal_caller.go"]; got != 1 {
		t.Fatalf("store/internal_caller count = %d, want 1", got)
	}
	if got := scan.storeGetDB["store/bootstrap_def.go"]; got != 0 {
		t.Fatalf("store/bootstrap_def count = %d, want 0 (definition is not a call)", got)
	}
	if _, ok := scan.storeGetDB["service/testdata/ignored.go"]; ok {
		t.Fatalf("testdata file must be ignored: %v", scan.storeGetDB)
	}

	if got := scan.storeGetDB["cmd/server/main.go"]; got != 1 {
		t.Fatalf("cmd/server reference count = %d, want 1", got)
	}

	badRoot := t.TempDir()
	badFile := filepath.Join(badRoot, "service", "broken.go")
	if err := os.MkdirAll(filepath.Dir(badFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badFile, []byte("package service\nfunc broken(\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := scanCouplingRatchets(badRoot); err == nil {
		t.Fatal("expected parse error for malformed Go source, got nil")
	}
}
