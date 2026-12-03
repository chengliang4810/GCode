package engine

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestVirtualRouteOrdering(t *testing.T) {
	e := &Engine{}
	members := []contracts.VirtualRouteMember{{ModelID: "p/small", Weight: 3}, {ModelID: "p/large", Weight: 1}}
	providers := []model.Provider{{ID: "p", Name: "Local", Protocol: model.Chat, BaseURL: "http://localhost", Models: []model.Model{{ID: "small", ContextWindow: 1024, MaxOutput: 128}, {ID: "large", ContextWindow: 10000, MaxOutput: 128}}}}
	newPlan := func(strategy contracts.RouteStrategy) *modelRoute {
		r := contracts.VirtualRoute{ID: string(strategy), Name: "Development", Strategy: strategy, Members: members, ManualModelID: "p/large"}
		plan, err := resolveRoute([]contracts.VirtualRoute{r}, providers, r.ModelKey(), "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	for _, tc := range []struct {
		s     contracts.RouteStrategy
		turns []string
	}{
		{contracts.RouteOrder, []string{"small", "small"}},
		{contracts.RouteRotate, []string{"small", "large", "small"}},
		{contracts.RouteWeight, []string{"small", "small", "large", "small", "small", "small", "large", "small"}},
		{contracts.RouteManual, []string{"large"}},
	} {
		t.Run(string(tc.s), func(t *testing.T) {
			for _, want := range tc.turns {
				p := newPlan(tc.s)
				got := e.routeAttemptsLocked(p, model.Request{})
				if got[0].model.ID != want || tc.s == contracts.RouteManual && len(got) != 1 {
					t.Fatalf("first=%s, count=%d, want %s", got[0].model.ID, len(got), want)
				}
				p.current, p.chosen = got[0], true
				if next := e.routeAttemptsLocked(p, model.Request{})[0]; next.key() != got[0].key() {
					t.Fatal("tool round changed its assigned model")
				}
			}
		})
	}
	p := newPlan(contracts.RouteFit)
	for _, tc := range []struct {
		size int
		want string
	}{{40, "small"}, {4000, "large"}, {21000, ""}} {
		got := e.routeAttemptsLocked(p, model.Request{System: strings.Repeat("x", tc.size)})
		if tc.want == "" {
			if len(got) != 0 {
				t.Fatal("oversized request accepted")
			}
			continue
		}
		if len(got) == 0 || got[0].model.ID != tc.want {
			t.Fatalf("fit got %+v for %d bytes", got, tc.size)
		}
	}
	p = newPlan(contracts.RouteFast)
	e.recordRouteSpeedLocked(p.targets[0], model.Result{FirstTokenObserved: true, FirstTokenLatency: time.Second})
	e.recordRouteSpeedLocked(p.targets[1], model.Result{FirstTokenObserved: true, FirstTokenLatency: 10 * time.Millisecond})
	if got := e.routeAttemptsLocked(p, model.Request{})[0].model.ID; got != "large" {
		t.Fatalf("fast chose %s", got)
	}
}

func TestVirtualRouteSubagentFallback(t *testing.T) {
	for _, scenario := range []string{"unavailable", "deleted", "http-error", "interrupted-stream", "virtual-parent", "healthy"} {
		t.Run(scenario, func(t *testing.T) {
			var parentCalls, childCalls atomic.Int32
			parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body := subagentRequest(t, r)
				if body["model"] != "parent-model" || body["reasoning_effort"] != "high" {
					t.Errorf("parent target/effort: %v %v", body["model"], body["reasoning_effort"])
				}
				w.Header().Set("Content-Type", "text/event-stream")
				switch n := parentCalls.Add(1); {
				case n == 1:
					subagentCall(w, `{"description":"Inspect","prompt":"Inspect the example","subagent_type":"worker"}`)
				case n == 2 && scenario != "healthy":
					subagentText(w, model.Chat, "CHILD USED PARENT")
				default:
					subagentText(w, model.Chat, "Parent finished")
				}
			}))
			defer parent.Close()
			child := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				childCalls.Add(1)
				body := subagentRequest(t, r)
				if body["model"] != "child-model" {
					t.Errorf("sent route alias to provider: %v", body["model"])
				}
				switch scenario {
				case "healthy":
					w.Header().Set("Content-Type", "text/event-stream")
					subagentText(w, model.Chat, "CHILD USED ROUTE")
				case "interrupted-stream":
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"INCOMPLETE DRAFT\"}}]}\n\n")
				default:
					http.Error(w, "fixture model unavailable", http.StatusServiceUnavailable)
				}
			}))
			defer child.Close()
			core, _ := subagentCore(t, parent.URL, child.URL, model.Chat)
			execute := func(c contracts.Command) {
				t.Helper()
				if err := core.Execute(t.Context(), c); err != nil {
					t.Fatal(err)
				}
			}
			execute(contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: model.Provider{ID: "parent", Name: "Parent", Protocol: model.Chat, BaseURL: parent.URL, Models: []model.Model{{ID: "parent-model", ReasoningLevels: []string{"high", "low"}}}}}})
			route := contracts.VirtualRoute{ID: "worker", Name: "Reviewers", Strategy: contracts.RouteOrder, Members: []contracts.VirtualRouteMember{{ModelID: "child/child-model"}}}
			if scenario == "unavailable" {
				route.Members[0].ModelID = "disabled/missing"
			}
			execute(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &route})
			state, _ := core.Snapshot(t.Context())
			if !slices.ContainsFunc(state.Models, func(m contracts.Model) bool { return m.ID == route.ModelKey() && m.Label == route.Name }) {
				t.Fatal("route missing from picker")
			}
			state.Settings.Subagents = []contracts.SubagentProfile{{ID: "worker", Name: "Worker", Description: "Inspect", Model: &contracts.ModelSelection{ModelID: route.ModelKey()}}}
			execute(contracts.Command{Kind: "settings.update", Settings: &state.Settings})
			if scenario == "deleted" {
				execute(contracts.Command{Kind: "virtualRoute.delete", ID: route.ID})
			}
			parentID := "parent/parent-model"
			if scenario == "virtual-parent" {
				root := contracts.VirtualRoute{ID: "root", Name: "Lead", Strategy: contracts.RouteManual, Members: []contracts.VirtualRouteMember{{ModelID: parentID}}, ManualModelID: parentID}
				execute(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &root})
				parentID = root.ModelKey()
			}
			execute(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: state.Projects[0].ID, ModelID: parentID, Text: "Start"}})
			state = waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 2 && runsFinished(s) })
			wantParent, wantChild, wantText, wantModel := int32(3), int32(1), "CHILD USED PARENT", "parent/parent-model"
			switch scenario {
			case "unavailable", "deleted":
				wantChild = 0
			case "healthy":
				wantParent, wantText, wantModel = 2, "CHILD USED ROUTE", "child/child-model"
			}
			if parentCalls.Load() != wantParent || childCalls.Load() != wantChild {
				t.Fatalf("parent/child requests %d/%d, want %d/%d", parentCalls.Load(), childCalls.Load(), wantParent, wantChild)
			}
			for _, s := range state.Sessions {
				if s.SubagentType == "" {
					continue
				}
				snapshot, err := core.Snapshot(t.Context(), s.ID)
				if err != nil {
					t.Fatal(err)
				}
				messages := snapshot.Messages[s.ID]
				msg := messages[len(messages)-1]
				if s.ModelID != route.ModelKey() || msg.ModelID != wantModel || len(msg.Blocks) != 1 || msg.Blocks[0].Text != wantText {
					t.Fatalf("child selection %s, reply %+v", s.ModelID, msg)
				}
			}
		})
	}
}

func TestVirtualRouteConversationMemberFailover(t *testing.T) {
	var first, second atomic.Int32
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		first.Add(1)
		http.Error(w, "temporarily unavailable", 503)
	}))
	defer failing.Close()
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		second.Add(1)
		body := subagentRequest(t, r)
		if body["model"] != "child-model" || body["reasoning"].(map[string]any)["effort"] != "low" {
			t.Error("wire used the wrong concrete model or effort")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		subagentText(w, model.Responses, "Routed across protocols")
	}))
	defer healthy.Close()
	core, _ := subagentCore(t, failing.URL, healthy.URL, model.Responses)
	route := contracts.VirtualRoute{ID: "main", Name: "Cross-provider", Strategy: contracts.RouteOrder, Members: []contracts.VirtualRouteMember{{ModelID: "parent/parent-model"}, {ModelID: "child/child-model"}}}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &route}); err != nil {
		t.Fatal(err)
	}
	state, _ := core.Snapshot(t.Context())
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: state.Projects[0].ID, ModelID: route.ModelKey(), Text: "Send"}}); err != nil {
		t.Fatal(err)
	}
	state = waitSubagentState(t, core, runsFinished)
	s := state.Sessions[0]
	state, _ = core.Snapshot(t.Context(), s.ID)
	last := state.Messages[s.ID][len(state.Messages[s.ID])-1]
	if first.Load() != 1 || second.Load() != 1 || s.ModelID != route.ModelKey() || last.ModelID != "child/child-model" || last.Blocks[0].Text != "Routed across protocols" {
		t.Fatalf("attempts %d/%d, logical model %s, reply %+v", first.Load(), second.Load(), s.ModelID, last)
	}

	core.mu.Lock()
	defer core.mu.Unlock()
	p, m, err := resolveConfiguredModel(core.providers, "child/child-model")
	if err != nil {
		t.Fatal(err)
	}
	want := model.ContextKey(p, m, "low", core.state.Settings.Privacy)
	if err := core.ensureSessionDataLocked(s.ID); err != nil {
		t.Fatal(err)
	}
	var anchor *model.ContextUsage
	for _, msg := range core.history[s.ID] {
		if msg.Role == "assistant" {
			anchor = msg.ContextUsage
		}
	}
	if anchor == nil || anchor.ModelKey != want {
		t.Fatal("reported context usage was attributed to an unselected target")
	}
}

func TestVirtualRouteStopsOnFilteredResponse(t *testing.T) {
	var second atomic.Int32
	filter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"content_filter"}]}

data: [DONE]

`)
	}))
	defer filter.Close()
	spare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { second.Add(1); subagentText(w, model.Chat, "Unexpected") }))
	defer spare.Close()
	core, _ := subagentCore(t, filter.URL, spare.URL, model.Chat)
	r := contracts.VirtualRoute{ID: "route", Name: "Route", Strategy: contracts.RouteOrder, Members: []contracts.VirtualRouteMember{{ModelID: "parent/parent-model"}, {ModelID: "child/child-model"}}}
	if err := core.Execute(t.Context(), contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &r}); err != nil {
		t.Fatal(err)
	}
	s, _ := core.Snapshot(t.Context())
	if err := core.Execute(t.Context(), contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: s.Projects[0].ID, ModelID: r.ModelKey(), Text: "Run"}}); err != nil {
		t.Fatal(err)
	}
	s = waitSubagentState(t, core, runsFinished)
	if second.Load() != 0 || s.Runs[0].Status == contracts.RunStatusCompleted {
		t.Fatalf("filtered response was re-routed: %+v", s.Runs)
	}
}

func TestVirtualRouteAutomaticResultKeepsAcceptedMember(t *testing.T) {
	var parentCalls, otherCalls atomic.Int32
	parent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parentCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		subagentText(w, model.Chat, "Completed")
	}))
	defer parent.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherCalls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		subagentText(w, model.Chat, "Other")
	}))
	defer other.Close()
	core, _ := subagentCore(t, parent.URL, other.URL, model.Chat)
	route := contracts.VirtualRoute{ID: "cycle", Name: "Cycle", Strategy: contracts.RouteRotate, Members: []contracts.VirtualRouteMember{{ModelID: "parent/parent-model"}, {ModelID: "child/child-model"}}}
	execute := func(c contracts.Command) {
		t.Helper()
		if err := core.Execute(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	execute(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &route})
	s, _ := core.Snapshot(t.Context())
	execute(contracts.Command{Kind: "message.send", Send: &contracts.SendRequest{ProjectID: s.Projects[0].ID, ModelID: route.ModelKey(), Text: "Start"}})
	s = waitSubagentState(t, core, runsFinished)
	parentSession := s.Sessions[0]
	execute(contracts.Command{Kind: "virtualRoute.delete", ID: route.ID})
	core.mu.Lock()
	fallback := core.parentTargetLocked(parentSession.ID)
	err := core.startAutomaticLocked(parentSession, "background-result")
	core.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if fallback == nil || fallback.key() != "parent/parent-model" {
		t.Fatal("idle leader lost its actual model when its route was removed")
	}
	waitSubagentState(t, core, func(s contracts.Snapshot) bool { return len(s.Runs) == 2 && runsFinished(s) })
	if parentCalls.Load() != 2 || otherCalls.Load() != 0 {
		t.Fatalf("background result rotated: %d / %d", parentCalls.Load(), otherCalls.Load())
	}
}
