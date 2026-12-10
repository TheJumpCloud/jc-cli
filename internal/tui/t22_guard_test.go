package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScreenNoRawTeaExec(t *testing.T) {
	entries, err := os.ReadDir("screen")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join("screen", entry.Name())
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		teaAliases, tuiAliases := map[string]bool{}, map[string]bool{}
		for _, imp := range f.Imports {
			var target map[string]bool
			var name string
			switch imp.Path.Value {
			case `"github.com/charmbracelet/bubbletea"`:
				target, name = teaAliases, "tea"
			case `"github.com/TheJumpCloud/jc-cli/internal/tui"`:
				target, name = tuiAliases, "tui"
			default:
				continue
			}
			if imp.Name != nil {
				name = imp.Name.Name
			}
			target[name] = true
		}
		var allowed []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := lit.Type.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if ok && tuiAliases[id.Name] && sel.Sel.Name == "ScopedEngineMsg" {
				allowed = append(allowed, lit)
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || !teaAliases[id.Name] || (sel.Sel.Name != "Exec" && sel.Sel.Name != "ExecProcess") {
				return true
			}
			for _, node := range allowed {
				if node.Pos() < call.Pos() && call.End() < node.End() {
					return true
				}
			}
			t.Errorf("%s: raw tea.%s bypasses ScopedEngineMsg", path, sel.Sel.Name)
			return true
		})
	}
}
