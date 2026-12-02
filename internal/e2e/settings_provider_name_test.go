//go:build e2e

package e2e

import (
	"fmt"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/storage"
)

func TestDesktopLocalModelSettingsRevealsLongProviderNames(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "profile")
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	core, err := openExecutionFixture(t, engine.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	settings := contracts.DefaultSettings()
	settings.Appearance.FontSize = 20
	if err := core.Execute(t.Context(), contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	const longName = "OpenAI gateway managed by this workspace (Development)"
	for _, provider := range []model.Provider{
		{ID: "develop", Name: longName, Protocol: model.Chat},
		{ID: "production", Name: "OpenAI gateway managed by this workspace (Production)", Protocol: model.Chat},
	} {
		if err := core.Execute(t.Context(), contracts.Command{Kind: "provider.save", Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	app := startAppReady(t, binary, artifacts, "provider-names", data, "add-provider", "--local", "--route", "settings/Model settings",
		"--appearance", "dark", "--language", "en", "--width", "900", "--height", "700")
	var row accessNode
	app.await("configured provider is visible", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Label == "Select provider "+longName && node.Role == "button" {
				row = node
				return nil
			}
		}
		return fmt.Errorf("provider %q is absent", longName)
	})
	app.capture("provider-list")
	if err := app.client.call("input", map[string]any{"events": []map[string]any{
		{"type": "pointerMove", "x": row.Bounds.X + row.Bounds.Width/2, "y": row.Bounds.Y + row.Bounds.Height/2},
	}}, nil); err != nil {
		t.Fatal(err)
	}
	app.await("hover reveals the full provider name", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Role == "tooltip" && node.Label == longName {
				return nil
			}
		}
		return fmt.Errorf("full provider name is missing from the tooltip")
	})
	app.capture("provider-name-tooltip")
}
