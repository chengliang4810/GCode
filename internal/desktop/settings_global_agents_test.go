package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestGlobalAgentSettingsWithRealCore(t *testing.T) {
	app, core := runtimeSettingsTestApp(t)
	app.section = "Subagents"
	dir := filepath.Join(app.state.Runtime.ConfigDirectory, "agents")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "desktop-review.md")
	writeAgent := func(description string) {
		t.Helper()
		content := "---\nname: desktop-review\ndescription: " + description + "\n---\nReview the report."
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(app.palette.UI())
		app.settingsView()
	}, 900, 900)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	clickSwitch := func(label string) {
		t.Helper()
		node, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok || node.Disabled || node.Bounds.W <= 0 || node.Bounds.H <= 0 {
			t.Fatalf("switch %q is not available: %+v", label, node)
		}
		tt.ClickAt(ui.Point{X: node.Bounds.X + node.Bounds.W/2, Y: node.Bounds.Y + node.Bounds.H/2})
	}
	state := func() contracts.GlobalResourceState {
		t.Helper()
		snapshot, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return snapshot.UserResources.GlobalAgents
	}
	if got := state(); len(got.Items) != 0 {
		t.Fatalf("expected no global subagents, got %+v", got)
	}
	writeAgent("Desktop reviewer")
	click("Refresh")
	if !tt.HasText("Load global subagents") || !tt.HasText("Desktop reviewer") || !tt.HasText(path) || !tt.HasText("Edit model") {
		t.Fatal("refresh did not render global subagent metadata")
	}
	const itemLabel = "Enable global subagent desktop-review"
	const masterLabel = "Load global subagents"
	clickSwitch(itemLabel)
	if got := state(); len(got.Items) != 1 || !got.Items[0].Disabled {
		t.Fatalf("individual toggle did not reach the host: %+v", got)
	}
	clickSwitch(masterLabel)
	if got := state(); !got.Disabled {
		t.Fatal("master toggle did not reach the host")
	}
	if node, ok := tt.AccessByRole(ui.RoleSwitch, itemLabel); !ok || !node.Disabled || node.Checked {
		t.Fatalf("expected visible, disabled item switch after turning loading off: %+v", node)
	}
	writeAgent("Updated desktop reviewer")
	click("Refresh")
	if !tt.HasText("Updated desktop reviewer") {
		t.Fatal("refresh did not update metadata while global subagents were disabled")
	}
	clickSwitch(masterLabel)
	if got := state(); got.Disabled || len(got.Items) != 1 || !got.Items[0].Disabled {
		t.Fatalf("re-enabling the group lost the individual preference: %+v", got)
	}
	clickSwitch(itemLabel)
	if got := state(); len(got.Items) != 1 || got.Items[0].Disabled {
		t.Fatalf("individual toggle could not restore the agent: %+v", got)
	}
	click("Search Subagents")
	tt.Type("updated desktop reviewer")
	if !tt.HasText("Updated desktop reviewer") || tt.HasText("No matching subagents") {
		t.Fatal("shared search did not show the global match")
	}
	tt.Type(" no match")
	if tt.HasText("Updated desktop reviewer") || !tt.HasText("No matching subagents") {
		t.Fatal("shared search did not hide the nonmatching global subagent")
	}
}
