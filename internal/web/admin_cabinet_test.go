package web

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Каждый провайдер, который берут обработчики кабинета, входит в AdminCabinet:
// иначе проверка *App на этапе компиляции его бы не покрывала.
func TestAdminCabinetListsEveryProvider(t *testing.T) {
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	used := map[string]string{}
	listed := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.IndexExpr: // adminProvider[T](s, w), adminAccess[T](s, w, r, mutate)
				if fn, ok := x.X.(*ast.Ident); ok && (fn.Name == "adminProvider" || fn.Name == "adminAccess") {
					if id, ok := x.Index.(*ast.Ident); ok && id.Name != "T" {
						used[id.Name] = name
					}
				}
			case *ast.TypeAssertExpr: // s.handlers.(T)
				if sel, ok := x.X.(*ast.SelectorExpr); ok && sel.Sel.Name == "handlers" {
					switch typ := x.Type.(type) {
					case *ast.Ident:
						if typ.Name != "T" && typ.Name != "WorkTracker" {
							used[typ.Name] = name
						}
					case *ast.InterfaceType:
						t.Errorf("%s: anonymous provider interface; name it and add it to AdminCabinet", name)
					}
				}
			case *ast.TypeSpec:
				if x.Name.Name == "AdminCabinet" {
					for _, f := range x.Type.(*ast.InterfaceType).Methods.List {
						if id, ok := f.Type.(*ast.Ident); ok {
							listed[id.Name] = true
						}
					}
				}
			}
			return true
		})
	}
	if len(used) < 90 {
		t.Fatalf("found only %d providers; the parser misses handler code", len(used))
	}
	for name, file := range used {
		if !listed[name] {
			t.Errorf("%s: provider %s is missing from AdminCabinet", file, name)
		}
	}
}
