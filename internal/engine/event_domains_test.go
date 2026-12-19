package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestEventDomainCoverage(t *testing.T) {
	fset := token.NewFileSet()
	defs, err := parser.ParseFile(fset, filepath.Join("..", "contracts", "events.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[contracts.EventKind]string{}
	ast.Inspect(defs, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		typ, ok := spec.Type.(*ast.Ident)
		if !ok || typ.Name != "EventKind" {
			return true
		}
		value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
		if err != nil {
			t.Fatal(err)
		}
		kind := contracts.EventKind(value)
		if previous := kinds[kind]; previous != "" {
			t.Errorf("duplicate event %q: %s", kind, previous)
		}
		kinds[kind] = spec.Names[0].Name
		switch kind {
		case contracts.EventCommandApplied, contracts.EventConnectionConnected, contracts.EventConnectionDisconnected, contracts.EventSnapshot, contracts.EventError:
			return false
		}
		domains, registered := eventDomains[kind]
		if registered == (patchSnapshotOnly[kind] != "") {
			t.Errorf("%s must declare either a set of domains or a full snapshot", kind)
		}
		if registered && ((len(domains) == 0) != (patchEmptyDomains[kind] != "")) {
			t.Errorf("unexpected empty domain classification for %q", kind)
		}
		for i, d := range domains {
			if !slices.Contains(contracts.AllDomains, d) || slices.Contains(domains[:i], d) {
				t.Errorf("unknown or duplicate domain %q in %s", d, kind)
			}
		}
		return false
	})
	for kind := range eventDomains {
		if _, ok := kinds[kind]; !ok {
			t.Errorf("undeclared event %q", kind)
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			literal, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			selector, ok := literal.Type.(*ast.SelectorExpr)
			if !ok || selector.Sel.Name != "Event" {
				return true
			}
			for _, field := range literal.Elts {
				kv, ok := field.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != "Kind" {
					continue
				}
				if _, raw := kv.Value.(*ast.BasicLit); raw {
					t.Errorf("%v: use a declared event kind", fset.Position(kv.Pos()))
				}
			}
			return true
		})
	}
}
