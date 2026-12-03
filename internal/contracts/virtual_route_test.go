package contracts

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestVirtualRouteDefinitionAndCatalog(t *testing.T) {
	route := VirtualRoute{ID: "coding", Name: "Daily", Strategy: RouteOrder, Members: []VirtualRouteMember{{ModelID: "p/org/model"}}}
	cmd := Command{Kind: "virtualRoute.save", VirtualRoute: &route}
	if err := cmd.Validate(); err != nil {
		t.Fatal(err)
	}
	frozen := cmd.Clone()
	route.Members[0].ModelID = "p/changed"
	if frozen.VirtualRoute.Members[0].ModelID != "p/org/model" {
		t.Fatal("queued command retained mutable member slice")
	}
	state := Snapshot{Models: []Model{{ID: "p/org/model", ProviderID: "p", Label: "org/model"}}, Providers: []Provider{{ID: "p", Name: "Provider"}}}
	if err := state.UpdateVirtualRoute(frozen); err != nil {
		t.Fatal(err)
	}
	state.ProjectVirtualRoutes()
	state.ProjectVirtualRoutes()
	before := CloneSnapshot(state)
	if len(state.Models) != 2 || len(state.Providers) != 2 || state.Models[1].ID != route.ModelKey() {
		t.Fatal("route was not projected exactly once")
	}
	route.Name = "Renamed"
	if err := state.UpdateVirtualRoute(cmd); err != nil {
		t.Fatal(err)
	}
	state.ProjectVirtualRoutes()
	if before.VirtualRoutes[0].Name != "Daily" || before.VirtualRoutes[0].Members[0].ModelID != "p/org/model" || state.Models[1].ID != before.Models[1].ID {
		t.Fatal("a route edit changed the original snapshot or ID")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var remote Snapshot
	if err := json.Unmarshal(encoded, &remote); err != nil {
		t.Fatal(err)
	}
	if remote.VirtualRoutes[0].Name != "Renamed" || !slices.Equal(remote.VirtualRoutes[0].Members, route.Members) {
		t.Fatal("route missing from remote snapshot")
	}
	if err := state.UpdateVirtualRoute(Command{Kind: "virtualRoute.delete", ID: route.ID}); err != nil {
		t.Fatal(err)
	}
	state.ProjectVirtualRoutes()
	if len(state.VirtualRoutes) != 0 || len(state.Providers) != 1 || len(state.Models) != 1 {
		t.Fatal("removed route remained in picker")
	}
	for _, s := range []RouteStrategy{"quota", "drain", "pace", "usage", "cheap", "free", "expiring", "free-cheap"} {
		route.Strategy = s
		if err := cmd.Validate(); err == nil {
			t.Errorf("accepted financial routing strategy %q", s)
		}
	}
	route.Strategy = RouteOrder
	route.Members = []VirtualRouteMember{{ModelID: "virtual:related"}}
	if err := cmd.Validate(); err == nil {
		t.Error("cyclic route admitted")
	}
	route.Members = []VirtualRouteMember{{ModelID: "p/m"}, {ModelID: "p/m"}}
	if err := cmd.Validate(); err == nil {
		t.Error("duplicate member admitted")
	}
	route.Strategy = RouteManual
	route.Members = route.Members[:1]
	route.ManualModelID = "missing"
	if err := cmd.Validate(); err == nil {
		t.Error("missing manual selection admitted")
	}
}
