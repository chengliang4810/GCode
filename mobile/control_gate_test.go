package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Mobile buttons live in controls.go so screens cannot introduce a second
// touch target or pressed-state implementation.
func TestMobileButtonsUseSharedControls(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, filename := range files {
		if filename == "controls.go" || strings.HasSuffix(filename, "_test.go") {
			continue
		}
		violations, err := inspectMobileButtons(filename, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, violation := range violations {
			t.Error(violation)
		}
	}
}

func inspectMobileButtons(filename string, source any) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, source, 0)
	if err != nil {
		return nil, err
	}
	var violations []string
	packages := map[string]bool{}
	for _, imported := range file.Imports {
		path, err := strconv.Unquote(imported.Path.Value)
		if err != nil || path != "github.com/egoist/mygo/ui" {
			continue
		}
		name := "ui"
		if imported.Name != nil {
			name = imported.Name.Name
		}
		if name == "." {
			violations = append(violations, fmt.Sprintf("%s: dot-importing MyGo UI bypasses shared controls", fset.Position(imported.Pos())))
		}
		packages[name] = true
	}
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		name, ok := selector.X.(*ast.Ident)
		if ok && name.Obj == nil && packages[name.Name] &&
			(selector.Sel.Name == "ButtonBase" || selector.Sel.Name == "Button" || selector.Sel.Name == "PrimaryButton") {
			violations = append(violations, fmt.Sprintf("%s: mobile buttons must use shared controls", fset.Position(selector.Pos())))
		}
		return true
	})
	return violations, nil
}

func TestInspectMobileButtons(t *testing.T) {
	for _, test := range []struct {
		name, source string
		want         int
	}{
		{"direct", `import ui "github.com/egoist/mygo/ui"; func page() { ui.ButtonBase(c) }`, 1},
		{"import alias and constructor alias", `import native "github.com/egoist/mygo/ui"; func page() { makeButton := native.Button; makeButton(c) }`, 1},
		{"dot import", `import . "github.com/egoist/mygo/ui"; func page() { Button(c) }`, 1},
		{"shadowed name", `import ui "github.com/egoist/mygo/ui"; func page() { ui := factory; ui.ButtonBase(c) }`, 0},
		{"shared button", `func page() { composerFooterAction(c, k, "Context") }`, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			violations, err := inspectMobileButtons("example.go", "package example\n"+test.source)
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) != test.want {
				t.Fatalf("violations=%v, want %d", violations, test.want)
			}
		})
	}
}
