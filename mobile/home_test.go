package main

import (
	"testing"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestHomeSectionsAcrossThemes(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		a := newApp()
		a.bindings.Hosts = []credentials{{Host: "https://office.example", Name: "Office"}}
		a.home.devices = map[string]homeDevice{"https://office.example": {
			projects: []projectRow{{ID: "p", Name: "Work", Sessions: []sessionRow{{ID: "q", Title: "Question", StatusLabel: "Awaiting input"}}}},
		}}
		tt := ui.NewTester(func() {
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			a.homeList(phoneTokens(), false)
		}, 320, 800)
		tt.Frame()
		for _, text := range []string{a.t("All devices"), "Office", a.t("Needs attention"), "Question", "Work (1)"} {
			if !tt.HasText(text) {
				t.Fatalf("missing %q in %v", text, tt.Texts())
			}
		}
		delete(a.home.devices, "https://office.example")
		tt.Frame()
		if tt.HasText(a.t("Needs attention")) || tt.HasText(a.t("Projects")) {
			t.Fatalf("empty sections: %v", tt.Texts())
		}
	}
}

func TestHomeAggregatesAndFiltersCachedDevices(t *testing.T) {
	a := newApp()
	a.home.devices = map[string]homeDevice{
		"one": {projects: projectRows(contracts.Snapshot{
			Projects: []contracts.Project{{ID: "shared", Name: "Same project"}},
			Sessions: []contracts.Session{
				{ID: "failed", ProjectID: "shared", Status: contracts.Errored},
				{ID: "running", ProjectID: "shared", Status: contracts.Working},
				{ID: "archived", ProjectID: "shared", Status: contracts.Errored, Archived: true},
			},
		})},
		"two": {projects: projectRows(contracts.Snapshot{
			Projects: []contracts.Project{{ID: "shared", Name: "Same project"}},
			Sessions: []contracts.Session{{ID: "question", ProjectID: "shared", Status: contracts.AwaitingInput}},
		})},
	}
	devices := []pairedDevice{{ID: "one", Name: "Office", Phase: phaseLive}, {ID: "two", Name: "Home", Phase: phaseLost}}
	projects, pending := a.homeRows(devices)
	if len(projects) != 2 || projects[0].device.ID != "one" || projects[1].device.ID != "two" {
		t.Fatalf("same project IDs were not isolated by host: %+v", projects)
	}
	if len(pending) != 2 || pending[0].ID != "failed" || pending[1].ID != "question" {
		t.Fatalf("pending rows = %+v", pending)
	}
	if homeProjectStatus(projects[0].projectRow) != "Running" || a.homeDeviceTag(projects[0].device) != "Office" {
		t.Fatalf("unexpected running project presentation: %+v", projects[0])
	}
	a.home.filter = "two"
	projects, pending = a.homeRows(devices)
	if len(projects) != 1 || len(pending) != 1 || pending[0].device.Phase != phaseLost || a.homeDeviceTag(projects[0].device) != "" {
		t.Fatalf("offline host filter projects=%+v pending=%+v", projects, pending)
	}
}
