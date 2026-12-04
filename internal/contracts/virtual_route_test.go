package contracts

import (
	"slices"
	"testing"
)

func TestBuiltinVirtualRoutesHaveStableNamesAndAliases(t *testing.T) {
	routes := []VirtualRoute{{
		ID:      VirtualRouteFable,
		Name:    VirtualRouteFable,
		Builtin: true,
		Alias:   "deep",
		Members: []VirtualRouteMember{{ModelID: "p/expensive"}},
	}}
	if err := ValidateVirtualRoutes(routes); err != nil {
		t.Fatal(err)
	}
	if got := BuiltinVirtualRouteNames(); !slices.Equal(got, []string{"fable", "opus", "sonnet", "haiku"}) {
		t.Fatalf("built-in order = %v", got)
	}
	byName, ok := FindVirtualRoute(routes, " FABLE ", false)
	if !ok || byName.ModelKey() != "virtual:fable" || !byName.Builtin {
		t.Fatalf("canonical lookup = %+v, %v", byName, ok)
	}
	if _, ok := FindVirtualRoute(routes, "deep", false); ok {
		t.Fatal("alias resolved when aliases were disabled")
	}
	byAlias, ok := FindVirtualRoute(routes, "DEEP", true)
	if !ok || byAlias.ID != VirtualRouteFable || byAlias.Members[0].ModelID != "p/expensive" {
		t.Fatalf("alias lookup = %+v, %v", byAlias, ok)
	}
	byAlias.Members[0].ModelID = "p/mutated"
	again, _ := FindVirtualRoute(routes, "fable", false)
	if again.Members[0].ModelID != "p/expensive" {
		t.Fatal("route lookup returned an aliased member slice")
	}
}

func TestVirtualRouteNamesAreGloballyUniqueAndCustomAliasesAreRejected(t *testing.T) {
	base := []VirtualRoute{{ID: "mini", Name: "Mini", Members: []VirtualRouteMember{}}}
	if err := ValidateVirtualRoutes(base); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		routes []VirtualRoute
	}{
		{name: "builtin name", routes: append(slices.Clone(base), VirtualRoute{ID: "other", Name: " FABLE "})},
		{name: "reserved inherit", routes: append(slices.Clone(base), VirtualRoute{ID: "other", Name: "inherit"})},
		{name: "custom alias", routes: []VirtualRoute{{ID: "other", Name: "Other", Alias: "shortcut"}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateVirtualRoutes(test.routes); err == nil {
				t.Fatal("invalid route set was accepted")
			}
		})
	}
	builtinAlias := slices.Clone(base)
	builtinAlias = append(builtinAlias, VirtualRoute{ID: VirtualRouteOpus, Name: VirtualRouteOpus, Builtin: true, Alias: "Mini"})
	if err := ValidateVirtualRoutes(builtinAlias); err == nil {
		t.Fatal("built-in alias collided with a custom route name")
	}
	if err := (VirtualRoute{ID: VirtualRouteOpus, Name: VirtualRouteOpus, Alias: "inherit"}).Validate(); err == nil {
		t.Fatal("reserved inherit alias was accepted")
	}
}

func TestVirtualRoutePublicNamesFollowSubagentDeclarationRules(t *testing.T) {
	tests := []struct {
		name  string
		route VirtualRoute
	}{
		{name: "name path", route: VirtualRoute{ID: "custom", Name: "vendor/model"}},
		{name: "name backslash", route: VirtualRoute{ID: "custom", Name: `vendor\\model`}},
		{name: "name colon", route: VirtualRoute{ID: "custom", Name: "vendor:model"}},
		{name: "name control", route: VirtualRoute{ID: "custom", Name: "vendor\nmodel"}},
		{name: "alias path", route: VirtualRoute{ID: VirtualRouteFable, Name: VirtualRouteFable, Alias: "vendor/model"}},
		{name: "alias control", route: VirtualRoute{ID: VirtualRouteFable, Name: VirtualRouteFable, Alias: "shortcut\tname"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.route.Validate(); err == nil {
				t.Fatal("invalid public route identifier was accepted")
			}
		})
	}
}

func TestVirtualRouteUpdateAllowsEmptyChildGroupAndKeepsIDOnRename(t *testing.T) {
	state := Snapshot{}
	route := VirtualRoute{ID: "custom-route", Name: "Daily", Members: []VirtualRouteMember{}}
	if err := state.UpdateVirtualRoute(Command{Kind: "virtualRoute.save", VirtualRoute: &route}); err != nil {
		t.Fatal(err)
	}
	if len(state.VirtualRoutes) != 5 {
		t.Fatalf("routes = %d, want four built-ins plus custom", len(state.VirtualRoutes))
	}
	state.ProjectVirtualRoutes()
	if len(state.Models) != 0 || len(state.Providers) != 0 || len(state.VirtualRoutes) != 5 {
		t.Fatalf("empty routes leaked into picker: models=%v providers=%v routes=%d", state.Models, state.Providers, len(state.VirtualRoutes))
	}
	if err := state.UpdateVirtualRoute(Command{Kind: "virtualRoute.save", VirtualRoute: &VirtualRoute{
		ID: route.ID, Name: "Renamed", Members: []VirtualRouteMember{{ModelID: "provider/model"}},
	}}); err != nil {
		t.Fatal(err)
	}
	updated, ok := FindVirtualRoute(state.VirtualRoutes, "renamed", false)
	if !ok || updated.ID != route.ID || updated.ModelKey() != "virtual:custom-route" {
		t.Fatalf("renamed route = %+v, %v", updated, ok)
	}
	state.ProjectVirtualRoutes()
	if len(state.Models) != 1 || len(state.Providers) != 1 || state.Models[0].ID != updated.ModelKey() {
		t.Fatalf("runnable route projection = models=%v providers=%v", state.Models, state.Providers)
	}
	if _, ok := FindVirtualRoute(state.VirtualRoutes, "daily", false); ok {
		t.Fatal("old custom name still resolved after rename")
	}
	if err := state.UpdateVirtualRoute(Command{Kind: "virtualRoute.save", VirtualRoute: &VirtualRoute{
		ID: VirtualRouteFable, Name: VirtualRouteFable, Builtin: true, Alias: "hard",
	}}); err != nil {
		t.Fatal(err)
	}
	if got, ok := FindVirtualRoute(state.VirtualRoutes, "hard", true); !ok || got.ID != VirtualRouteFable {
		t.Fatalf("updated built-in alias = %+v, %v", got, ok)
	}
	if err := state.UpdateVirtualRoute(Command{Kind: "virtualRoute.delete", ID: VirtualRouteFable}); err == nil {
		t.Fatal("built-in route was deleted")
	}
}

func TestFindVirtualRouteSeparatesPublicNamesFromPrivateIDsAfterRename(t *testing.T) {
	routes := []VirtualRoute{
		{ID: "stable-id", Name: "Renamed", Members: []VirtualRouteMember{}},
		{ID: "new-id", Name: "OldName", Members: []VirtualRouteMember{}},
	}
	public, ok := FindVirtualRoute(routes, "oldname", false)
	if !ok || public.ID != "new-id" {
		t.Fatalf("public old name resolved to %+v, %v", public, ok)
	}
	private, ok := FindVirtualRoute(routes, "virtual:stable-id", false)
	if !ok || private.ID != "stable-id" {
		t.Fatalf("private stable ID resolved to %+v, %v", private, ok)
	}
	if _, ok := FindVirtualRoute(routes, "stable-id", false); ok {
		t.Fatal("bare private ID unexpectedly resolved")
	}
}

func TestMatchReasoningLevel(t *testing.T) {
	tests := []struct {
		name      string
		levels    []string
		requested string
		want      string
		ok        bool
	}{
		{name: "exact", levels: []string{"low", "medium"}, requested: "medium", want: "medium", ok: true},
		{name: "up before down", levels: []string{"low", "max"}, requested: "medium", want: "max", ok: true},
		{name: "down when no up", levels: []string{"minimal", "low"}, requested: "medium", want: "low", ok: true},
		{name: "default minimum positive", levels: []string{"max", "none", "low"}, want: "low", ok: true},
		{name: "none exact only", levels: []string{"low", "none"}, requested: "none", want: "none", ok: true},
		{name: "none does not upgrade", levels: []string{"low"}, requested: "none", ok: false},
		{name: "no positive default", levels: []string{"none"}, ok: false},
		{name: "unknown request", levels: []string{"low", "high"}, requested: "ultra", ok: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := MatchReasoningLevel(test.levels, test.requested)
			if got != test.want || ok != test.ok {
				t.Fatalf("MatchReasoningLevel(%v, %q) = %q, %v; want %q, %v", test.levels, test.requested, got, ok, test.want, test.ok)
			}
		})
	}
}

func TestValidateVirtualRoutesRejectsCascade(t *testing.T) {
	routes := []VirtualRoute{
		{ID: "one", Name: "One", Members: []VirtualRouteMember{{ModelID: "virtual:two"}}},
		{ID: "two", Name: "Two", Members: []VirtualRouteMember{{ModelID: "p/model"}}},
	}
	if err := ValidateVirtualRoutes(routes); err == nil {
		t.Fatal("route cascade was accepted")
	}
}
