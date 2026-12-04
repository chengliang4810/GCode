package engine

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestResolveRouteUsesOrderedMembersAndCommonEffort(t *testing.T) {
	providers := []model.Provider{{
		ID:       "p",
		Name:     "Provider",
		Protocol: model.Chat,
		BaseURL:  "http://localhost",
		Models: []model.Model{
			{ID: "first", ReasoningLevels: []string{"low", "medium"}},
			{ID: "second", ReasoningLevels: []string{"medium", "high"}},
		},
	}}
	route := contracts.VirtualRoute{
		ID:   "review",
		Name: "Review",
		Members: []contracts.VirtualRouteMember{
			{ModelID: "p/first"},
			{ModelID: "p/second"},
		},
	}
	plan, err := resolveRoute([]contracts.VirtualRoute{route}, providers, route.ModelKey(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{plan.targets[0].model.ID, plan.targets[1].model.ID}; !slices.Equal(got, []string{"first", "second"}) {
		t.Fatalf("member order = %v", got)
	}
	if plan.targets[0].effort != "medium" || plan.targets[1].effort != "medium" {
		t.Fatalf("common effort = %q/%q", plan.targets[0].effort, plan.targets[1].effort)
	}
	if plan.reason != "" {
		t.Fatalf("default effort unexpectedly reported an adjustment: %q", plan.reason)
	}

	for _, test := range []struct {
		name       string
		requested  string
		wantEffort string
		wantNotice bool
	}{
		{name: "exact common", requested: "medium", wantEffort: "medium"},
		{name: "up to common", requested: "low", wantEffort: "medium", wantNotice: true},
		{name: "down to common", requested: "high", wantEffort: "medium", wantNotice: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := resolveRoute([]contracts.VirtualRoute{route}, providers, route.ModelKey(), test.requested, nil)
			if err != nil {
				t.Fatal(err)
			}
			if plan.targets[0].effort != test.wantEffort || plan.targets[1].effort != test.wantEffort {
				t.Fatalf("effort = %q/%q, want %q", plan.targets[0].effort, plan.targets[1].effort, test.wantEffort)
			}
			if (plan.reason != "") != test.wantNotice {
				t.Fatalf("reason = %q, notice=%v want %v", plan.reason, plan.reason != "", test.wantNotice)
			}
		})
	}
}

func TestResolveRouteNoIntersectionOmitsEffortWhenUnspecified(t *testing.T) {
	providers := []model.Provider{{
		ID:       "p",
		Name:     "Provider",
		Protocol: model.Chat,
		BaseURL:  "http://localhost",
		Models: []model.Model{
			{ID: "low", ReasoningLevels: []string{"low"}},
			{ID: "high", ReasoningLevels: []string{"high"}},
		},
	}}
	route := contracts.VirtualRoute{ID: "mixed", Name: "Mixed", Members: []contracts.VirtualRouteMember{
		{ModelID: "p/low"}, {ModelID: "p/high"},
	}}
	plan, err := resolveRoute([]contracts.VirtualRoute{route}, providers, route.ModelKey(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.targets) != 2 || plan.targets[0].effort != "" || plan.targets[1].effort != "" {
		t.Fatalf("no-intersection route targets = %+v", plan.targets)
	}
	if plan.reason != "" {
		t.Fatalf("no-intersection route reported fallback: %q", plan.reason)
	}
}

func TestResolveRouteExplicitEffortFallsBackToParent(t *testing.T) {
	providers := []model.Provider{{
		ID:       "p",
		Name:     "Provider",
		Protocol: model.Chat,
		BaseURL:  "http://localhost",
		Models: []model.Model{
			{ID: "member", ReasoningLevels: []string{"low"}},
			{ID: "other", ReasoningLevels: []string{"high"}},
			{ID: "parent", ReasoningLevels: []string{"max"}},
		},
	}}
	route := contracts.VirtualRoute{ID: "strict", Name: "Strict", Members: []contracts.VirtualRouteMember{{ModelID: "p/member"}, {ModelID: "p/other"}}}
	parent := routeTarget{provider: providers[0], model: providers[0].Models[2], effort: "max"}
	plan, err := resolveRoute([]contracts.VirtualRoute{route}, providers, route.ModelKey(), "max", &parent)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.targets) != 0 || plan.current.key() != parent.key() || plan.current.effort != "max" {
		t.Fatalf("fallback plan = %+v", plan)
	}
	if plan.reason == "" {
		t.Fatal("explicit effort fallback did not report a reason")
	}
}

func TestResolveRouteEmptyOrMissingFallsBackOnlyForChild(t *testing.T) {
	provider := model.Provider{ID: "p", Name: "Provider", Protocol: model.Chat, BaseURL: "http://localhost", Models: []model.Model{{ID: "parent", ReasoningLevels: []string{"medium"}}}}
	parent := routeTarget{provider: provider, model: provider.Models[0], effort: "medium"}
	empty := contracts.VirtualRoute{ID: "empty", Name: "Empty", Members: []contracts.VirtualRouteMember{}}
	for _, test := range []struct {
		name   string
		route  string
		routes []contracts.VirtualRoute
	}{
		{name: "empty", route: empty.ModelKey(), routes: []contracts.VirtualRoute{empty}},
		{name: "missing", route: "virtual:gone", routes: nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			plan, err := resolveRoute(test.routes, []model.Provider{provider}, test.route, "medium", &parent)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.targets) != 0 || plan.current.key() != parent.key() || plan.current.effort != parent.effort || plan.reason == "" {
				t.Fatalf("child fallback = %+v", plan)
			}
			if _, err := resolveRoute(test.routes, []model.Provider{provider}, test.route, "medium", nil); err == nil {
				t.Fatal("main conversation accepted an empty or missing route")
			}
		})
	}
}

func TestRouteAttemptsAreOrderedAndAppendParentAfterMembers(t *testing.T) {
	provider := model.Provider{ID: "p", Name: "Provider", Protocol: model.Chat, BaseURL: "http://localhost", Models: []model.Model{{ID: "one"}, {ID: "two"}, {ID: "parent"}}}
	plan := &modelRoute{
		definition: contracts.VirtualRoute{ID: "ordered", Name: "Ordered"},
		targets:    []routeTarget{{provider: provider, model: provider.Models[0]}, {provider: provider, model: provider.Models[1]}},
		parent:     &routeTarget{provider: provider, model: provider.Models[2], effort: "high"},
	}
	e := &Engine{}
	got := e.routeAttemptsLocked(plan, model.Request{})
	if len(got) != 3 || got[0].model.ID != "one" || got[1].model.ID != "two" || got[2].model.ID != "parent" || !got[2].fallback {
		t.Fatalf("ordered attempts = %+v", got)
	}
	if got[2].fallbackReason == "" {
		t.Fatal("parent attempt has no failover reason")
	}
}

func TestCommonRouteEffortsUsesUsableMembersOnly(t *testing.T) {
	providers := []model.Provider{{
		ID:       "p",
		Name:     "Provider",
		Protocol: model.Chat,
		BaseURL:  "http://localhost",
		Models:   []model.Model{{ID: "one", ReasoningLevels: []string{"low", "medium"}}},
	}}
	route := contracts.VirtualRoute{ID: "catalog", Name: "Catalog", Members: []contracts.VirtualRouteMember{
		{ModelID: "p/one"}, {ModelID: "missing/model"},
	}}
	if got := commonRouteEfforts(route, providers); !slices.Equal(got, []string{"low", "medium"}) {
		t.Fatalf("common route efforts = %v", got)
	}
}

func TestParentTargetPrefersRecordedConcreteFallback(t *testing.T) {
	providers := []model.Provider{{
		ID:       "p",
		Name:     "Provider",
		Protocol: model.Chat,
		BaseURL:  "http://localhost",
		Models:   []model.Model{{ID: "member", ReasoningLevels: []string{"low"}}, {ID: "parent", ReasoningLevels: []string{"high"}}},
	}}
	route := contracts.VirtualRoute{ID: "lead", Name: "Lead", Members: []contracts.VirtualRouteMember{{ModelID: "p/member"}}}
	e := &Engine{
		providers: providers,
		state: contracts.Snapshot{
			Sessions:      []contracts.Session{{ID: "parent-session", ModelID: route.ModelKey(), ReasoningLevel: "high"}},
			Messages:      map[string][]contracts.Message{"parent-session": {{Role: "assistant", ModelID: "p/parent"}}},
			VirtualRoutes: []contracts.VirtualRoute{route},
		},
	}
	target := e.parentTargetLocked("parent-session")
	if target == nil || target.key() != "p/parent" || target.effort != "high" {
		t.Fatalf("recorded fallback target = %+v", target)
	}
}

func TestParentTargetKeepsAcceptedRouteTargetAfterRouteDeletion(t *testing.T) {
	provider := model.Provider{
		ID: "p", Name: "Provider", Protocol: model.Chat, BaseURL: "http://localhost",
		Models: []model.Model{{ID: "member", ReasoningLevels: []string{"medium"}}},
	}
	route := contracts.VirtualRoute{ID: "lead", Name: "Lead", Members: []contracts.VirtualRouteMember{{ModelID: "p/member"}}}
	acceptedRoute := &modelRoute{
		definition: route,
		targets:    []routeTarget{{provider: provider, model: provider.Models[0], effort: "medium"}},
		current:    routeTarget{provider: provider, model: provider.Models[0], effort: "medium"},
		chosen:     true,
	}
	e := &Engine{
		providers: []model.Provider{provider},
		state: contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "parent-session", ModelID: route.ModelKey(), ReasoningLevel: "medium"}},
			Messages: map[string][]contracts.Message{"parent-session": nil},
			// The route was deleted after the accepted task was persisted.
			VirtualRoutes: nil,
		},
		taskModels: map[string]taskModel{
			"parent-session": {providers: []model.Provider{provider}, route: acceptedRoute},
		},
	}
	target := e.parentTargetLocked("parent-session")
	if target == nil || target.key() != "p/member" || target.effort != "medium" {
		t.Fatalf("accepted route target = %+v", target)
	}
}

func TestParentTargetUsesRecordedModelWhenRouteIsMissing(t *testing.T) {
	provider := model.Provider{
		ID: "p", Name: "Provider", Protocol: model.Chat, BaseURL: "http://localhost",
		Models: []model.Model{{ID: "recorded", ReasoningLevels: []string{"low", "high"}}, {ID: "other", ReasoningLevels: []string{"medium"}}},
	}
	e := &Engine{
		providers: []model.Provider{provider},
		state: contracts.Snapshot{
			Sessions: []contracts.Session{{ID: "parent-session", ModelID: "virtual:deleted", ReasoningLevel: "low"}},
			Messages: map[string][]contracts.Message{"parent-session": {
				{Role: "assistant", ModelID: "p/recorded"},
			}},
		},
	}
	target := e.parentTargetLocked("parent-session")
	if target == nil || target.key() != "p/recorded" || target.effort != "low" {
		t.Fatalf("recorded model target = %+v", target)
	}
}
