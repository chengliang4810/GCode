package main

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// Faceted navigation: the device facet and the search field narrow the same
// list together. Choosing a device keeps the query, clearing the device
// widens the result again, and neither facet silently resets the other.
func TestHomeFacetsNarrowTogetherAndKeepEachOther(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.home.devices = map[string]homeDevice{
		"laptop": {projects: []projectRow{
			{ID: "roslyn", Name: "Roslyn"},
			{ID: "books", Name: "Books"},
		}},
		"server": {projects: []projectRow{
			{ID: "roslyn-server", Name: "Roslyn server"},
		}},
	}
	devices := []pairedDevice{{ID: "laptop", Name: "Laptop"}, {ID: "server", Name: "Server"}}

	all, _ := a.homeRows(devices)
	if len(all) != 3 {
		t.Fatalf("unfiltered list has %d projects, want 3", len(all))
	}

	a.home.filter = "laptop"
	a.projectQuery.Set("ros")
	both, _ := a.homeRows(devices)
	if len(both) != 1 || both[0].ID != "roslyn" {
		t.Fatalf("device plus query matched %v, want only Roslyn on the laptop", projectIDs(both))
	}

	a.projectQuery.Set("server")
	none, _ := a.homeRows(devices)
	if len(none) != 0 {
		t.Fatalf("the query leaked past the device facet: %v", projectIDs(none))
	}

	a.home.filter = ""
	a.projectQuery.Set("ros")
	widened, _ := a.homeRows(devices)
	if len(widened) != 2 {
		t.Fatalf("clearing the device kept %v, want both Roslyn rows", projectIDs(widened))
	}
	if a.projectQuery.Peek() != "ros" {
		t.Fatalf("clearing the device reset the query to %q", a.projectQuery)
	}
}

func projectIDs(rows []homeProject) []string {
	var ids []string
	for _, row := range rows {
		ids = append(ids, row.ID+"@"+row.device.ID)
	}
	return ids
}

// Progressive disclosure: the activity fold keeps a summary on screen and
// builds the steps only when asked, then puts the summary back unchanged when
// they are folded away again.
func TestActivityFoldDisclosesStepsOnDemand(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "reply", TurnID: "turn", Role: "assistant",
			Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: &contracts.ToolCall{
				ID: "call", Kind: contracts.ToolExec, Command: "go build ./...", Status: "running",
			}}},
		}}},
	}
	tt := build(t, a)
	header := spokenHeader(tt)
	if header == "" || tt.HasText("go build ./...") {
		t.Fatalf("collapsed activity leaks its steps: header=%q texts=%v", header, tt.Texts())
	}
	if err := tt.Click(header); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("go build ./...") {
		t.Fatalf("expanded activity shows no steps: %v", tt.Texts())
	}
	if err := tt.Click(header); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("go build ./...") || spokenHeader(tt) != header {
		t.Fatalf("folding back kept the steps or changed the summary: header=%q texts=%v", spokenHeader(tt), tt.Texts())
	}
}
