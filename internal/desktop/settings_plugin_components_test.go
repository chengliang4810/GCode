package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	localize "gcode/internal/i18n/view"
	"github.com/egoist/mygo/ui"
)

func TestPluginComponentsInSettingsSections(t *testing.T) {
	sections := []struct{ section, kind, searchLabel string }{
		{section: "Skills", kind: "skills", searchLabel: "Search Skills"},
		{section: "Commands", kind: "commands", searchLabel: "Search Commands"},
		{section: "MCP servers", kind: "mcp", searchLabel: "Search MCP servers"},
		{section: "Hooks", kind: "hooks", searchLabel: "Search Hooks"},
		{section: "Subagents", kind: "agents", searchLabel: "Search Subagents"},
		{section: "Personalization", kind: "instructions", searchLabel: "Search plugin instructions"},
	}
	for _, layout := range []struct {
		name, palette, language string
		width                   int
		dark                    bool
	}{
		{name: "narrow dark", palette: "gcode-dark", language: "zh-CN", width: 540, dark: true},
		{name: "wide light", palette: "gcode-light", language: "en", width: 960},
	} {
		t.Run(layout.name, func(t *testing.T) {
			app, service := pluginUIFixture(t)
			app.palette = design.Palette(layout.palette, layout.dark)
			plugin := &service.state.Installed[0]
			plugin.Name = "Source fixture"
			for _, section := range sections {
				plugin.ManagedComponents = append(plugin.ManagedComponents, contracts.PluginComponent{
					ID:   plugin.ID + "/" + section.kind + "/entry",
					Kind: section.kind, Name: "Component " + section.kind, Description: "Description " + section.kind,
				})
			}
			for i, section := range sections {
				t.Run(section.section, func(t *testing.T) {
					component := &plugin.ManagedComponents[i]
					app.section = section.section
					app.state.Plugins = service.state.Clone()
					tt := ui.NewTester(func() {
						c := ui.Current()
						localize.Set(layout.language)
						c.SetTheme(app.palette.UI())
						app.settingsView()
					}, layout.width, 1100)
					text := func(message string, args ...any) string { return i18n.In(layout.language, message, args...) }
					for _, label := range []string{component.Name, component.Description, text("From plugin: %s", plugin.Name)} {
						if _, ok := tt.Find(label); !ok {
							t.Fatalf("missing visible row text %q", label)
						}
					}
					for j, other := range plugin.ManagedComponents {
						if j != i && tt.HasText(other.Name) {
							t.Fatalf("unexpected component from another section: %q", other.Name)
						}
					}
					search := text(section.searchLabel)
					if err := tt.Click(search); err != nil {
						t.Fatal(err)
					}
					tt.Type("missing fixture")
					if tt.HasText(component.Name) {
						t.Fatal("component did not follow the section search")
					}
					queryKey := section.section
					if section.kind == "instructions" {
						queryKey = "Global instructions"
					}
					*app.capabilityQuery(queryKey) = "source fixture"
					tt.Frame()
					label := text("Enable %s from %s", component.Name, plugin.Name)
					checkSwitch := func(checked bool) {
						t.Helper()
						node, ok := tt.AccessByRole(ui.RoleSwitch, label)
						if !ok || node.Disabled || node.Checked != checked || node.Bounds.W <= 0 || node.Bounds.H <= 0 {
							t.Fatalf("switch %q got disabled=%t checked=%t bounds=%+v (found=%t)", label, node.Disabled, node.Checked, node.Bounds, ok)
						}
					}
					checkSwitch(true)
					before := len(service.commands)
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					if len(service.commands) != before+1 {
						t.Fatalf("expected one toggle, got %v", service.commands[before:])
					}
					if cmd := service.commands[before]; cmd.Kind != "plugins.component.toggle" || cmd.ID != component.ID || cmd.Enabled {
						t.Fatalf("wrong toggle command: %+v", cmd)
					}
					// Simulate host snapshots carrying the saved per-component preference.
					component.Disabled = true
					app.state.Plugins = service.state.Clone()
					tt.Frame()
					checkSwitch(false)
					plugin.Enabled = false
					app.state.Plugins = service.state.Clone()
					tt.Frame()
					if _, ok := tt.AccessByRole(ui.RoleSwitch, label); ok || tt.HasText(component.Name) ||
						tt.HasText(text("From plugin: %s", plugin.Name)) {
						t.Fatal("disabled plugin component is still visible")
					}
					if section.kind == "instructions" && tt.HasText(search) {
						t.Fatal("empty plugin instructions section is still visible")
					}
					plugin.Enabled = true
					app.state.Plugins = service.state.Clone()
					tt.Frame()
					checkSwitch(false)
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					if len(service.commands) != before+2 {
						t.Fatalf("expected one re-enable command, got %v", service.commands[before:])
					}
					if cmd := service.commands[before+1]; cmd.Kind != "plugins.component.toggle" || cmd.ID != component.ID || !cmd.Enabled {
						t.Fatalf("wrong re-enable command: %+v", cmd)
					}
				})
			}
		})
	}
}
