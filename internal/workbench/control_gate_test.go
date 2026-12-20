package workbench

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/testenv"
)

// Workbench surfaces may use ButtonBase for controls whose geometry is owned
// by the surface (for example browser toolbar icon buttons), but standard text
// buttons must go through designsystem.TextButton. The gate also prevents a
// surface from restyling shared buttons or the shared search input after construction.
func TestWorkbenchUsesSharedTextButtons(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no workbench source files found")
	}
	for _, filename := range files {
		if strings.HasSuffix(filename, "_test.go") {
			continue
		}
		source, err := os.ReadFile(filename)
		if err != nil {
			t.Fatal(err)
		}
		violations, err := inspectWorkbenchTextButtons(filename, source)
		if err != nil {
			t.Fatal(err)
		}
		for _, violation := range violations {
			t.Errorf("%s: %s", violation.position, violation.message)
		}
	}
}

type workbenchButtonViolation struct {
	position token.Position
	message  string
}

type workbenchButtonOrigin struct {
	nativeStandard bool
	sharedControl  bool
}

type workbenchButtonInspector struct {
	uiPackages     map[string]bool
	designPackages map[string]bool
	vars           testenv.Variables
	bindings       map[*types.Var]workbenchButtonOrigin
}

func inspectWorkbenchTextButtons(filename string, source []byte) ([]workbenchButtonViolation, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	inspector := workbenchButtonInspector{
		uiPackages:     map[string]bool{},
		designPackages: map[string]bool{},
		vars:           testenv.LocalVariables(fset, file),
		bindings:       map[*types.Var]workbenchButtonOrigin{},
	}
	for _, imported := range file.Imports {
		path, err := strconv.Unquote(imported.Path.Value)
		if err != nil {
			continue
		}
		name := "ui"
		switch path {
		case "github.com/egoist/mygo/ui":
			if imported.Name != nil {
				name = imported.Name.Name
			}
			if name == "." {
				return []workbenchButtonViolation{{
					position: fset.Position(imported.Pos()),
					message:  "dot-importing MyGo UI bypasses the shared text-button boundary",
				}}, nil
			}
			inspector.uiPackages[name] = true
		case "gcode/internal/designsystem":
			name = "designsystem"
			if imported.Name != nil {
				name = imported.Name.Name
			}
			if name == "." {
				return []workbenchButtonViolation{{
					position: fset.Position(imported.Pos()),
					message:  "dot-importing the design system prevents constructor auditing",
				}}, nil
			}
			inspector.designPackages[name] = true
		}
	}

	// Resolve local constructor and element aliases before checking calls. A
	// fixed point handles aliases captured by callbacks or declared before their
	// source variable is encountered by the AST walk.
	for changed := true; changed; {
		changed = false
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.AssignStmt:
				if len(node.Lhs) == len(node.Rhs) {
					for i, left := range node.Lhs {
						changed = inspector.bind(left, node.Rhs[i]) || changed
					}
				}
			case *ast.ValueSpec:
				if len(node.Names) == len(node.Values) {
					for i, name := range node.Names {
						changed = inspector.bind(name, node.Values[i]) || changed
					}
				}
			}
			return true
		})
	}

	var violations []workbenchButtonViolation
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if inspector.nativeButtonCall(call.Fun) {
			violations = append(violations, workbenchButtonViolation{
				position: fset.Position(call.Pos()),
				message:  "standard ui.Button/ui.PrimaryButton must use designsystem.TextButton",
			})
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if ok && inspector.origin(selector.X).sharedControl && workbenchButtonStyleMethod(selector.Sel.Name) {
			violations = append(violations, workbenchButtonViolation{
				position: fset.Position(selector.Sel.Pos()),
				message:  fmt.Sprintf("shared control appearance belongs to the design system; %s is not a page override", selector.Sel.Name),
			})
		}
		return true
	})
	return violations, nil
}

func (inspector *workbenchButtonInspector) bind(left, right ast.Expr) bool {
	ident, _ := left.(*ast.Ident)
	v := inspector.vars[ident]
	if v == nil {
		return false
	}
	before := inspector.bindings[v]
	after := inspector.origin(right)
	// Preserve provenance across conditional or repeated assignments; otherwise
	// a reassignment can both hide an override and make the fixed point oscillate.
	after.nativeStandard = after.nativeStandard || before.nativeStandard
	after.sharedControl = after.sharedControl || before.sharedControl
	if before == after {
		return false
	}
	inspector.bindings[v] = after
	return true
}

func (inspector *workbenchButtonInspector) nativeButtonCall(expression ast.Expr) bool {
	expression = unparenWorkbenchExpr(expression)
	if selector, ok := expression.(*ast.SelectorExpr); ok {
		if namespace, ok := selector.X.(*ast.Ident); ok && inspector.vars[namespace] == nil && inspector.uiPackages[namespace.Name] {
			return selector.Sel.Name == "Button" || selector.Sel.Name == "PrimaryButton"
		}
		return false
	}
	identifier, ok := expression.(*ast.Ident)
	return ok && inspector.origin(identifier).nativeStandard
}

func (inspector *workbenchButtonInspector) origin(expression ast.Expr) workbenchButtonOrigin {
	expression = unparenWorkbenchExpr(expression)
	switch expression := expression.(type) {
	case *ast.Ident:
		if v := inspector.vars[expression]; v != nil {
			return inspector.bindings[v]
		}
	case *ast.SelectorExpr:
		if namespace, ok := expression.X.(*ast.Ident); ok && inspector.vars[namespace] == nil {
			if inspector.uiPackages[namespace.Name] && (expression.Sel.Name == "Button" || expression.Sel.Name == "PrimaryButton") {
				return workbenchButtonOrigin{nativeStandard: true}
			}
			if inspector.designPackages[namespace.Name] && (expression.Sel.Name == "Button" || expression.Sel.Name == "TextButton" || expression.Sel.Name == "InlineIconButton" || expression.Sel.Name == "SearchInput") {
				return workbenchButtonOrigin{sharedControl: true}
			}
		}
		return inspector.origin(expression.X)
	case *ast.CallExpr:
		return inspector.origin(expression.Fun)
	}
	return workbenchButtonOrigin{}
}

func unparenWorkbenchExpr(expression ast.Expr) ast.Expr {
	for {
		parentheses, ok := expression.(*ast.ParenExpr)
		if !ok {
			return expression
		}
		expression = parentheses.X
	}
}

func workbenchButtonStyleMethod(name string) bool {
	for _, prefix := range []string{"Padding", "Border", "Font", "Gap", "Draw"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	switch name {
	case "Height", "HeightPercent", "MinHeight", "MaxHeight", "Size", "Radius", "Background", "TextColor", "Opacity", "Shadow", "Outline":
		return true
	default:
		return false
	}
}

func TestInspectWorkbenchTextButtons(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       int
	}{
		{name: "raw standard button", body: `native.Button(c, "Save")`, want: 1},
		{name: "raw primary button", body: `native.PrimaryButton(c, "Save")`, want: 1},
		{name: "raw standard button with behavior", body: `native.Button(c, "Save").OnClick(save)`, want: 1},
		{name: "shared text button appearance", body: `ds.TextButton(c, "Save", ds.ButtonPlain).Padding(4)`, want: 1},
		{name: "shared search input appearance", body: `ds.SearchInput(c, &query).FontSize(20)`, want: 1},
		{name: "shared icon button appearance", body: `ds.InlineIconButton(c, "Close").Size(30, 30)`, want: 1},
		{name: "shared text button alias appearance", body: `b := ds.TextButton(c, "Save", ds.ButtonPlain); b.Background(red)`, want: 1},
		{name: "conditional reassignment preserves shared provenance", body: `b := ds.TextButton(c, "Save", ds.ButtonPlain); if narrow { b = native.Box(c) }; b.Padding(4)`, want: 1},
		{name: "shared text button layout and behavior", body: `ds.TextButton(c, "Save", ds.ButtonPlain).FillWidth().Disabled(busy).OnClick(save)`, want: 0},
		{name: "specialized native button base", body: `native.ButtonBase(c).Size(24, 24)`, want: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := []byte("package workbench\nimport native \"github.com/egoist/mygo/ui\"\nimport ds \"gcode/internal/designsystem\"\nfunc page() {" + test.body + "}")
			violations, err := inspectWorkbenchTextButtons("workbench_example.go", source)
			if err != nil {
				t.Fatal(err)
			}
			if len(violations) != test.want {
				t.Fatalf("violations=%v want=%d", violations, test.want)
			}
		})
	}
}
