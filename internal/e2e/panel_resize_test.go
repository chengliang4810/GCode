//go:build e2e

package e2e

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/host"
	"gcode/internal/storage"
)

func TestDesktopLocalPanelDragToClose(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data := filepath.Join(artifacts, "data")
			workspace := filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionCore(t, host.Options{Storage: store})
			if err != nil {
				_ = store.Close()
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = core.Close() })
			settings := executionSettings(t, core)
			settings.Appearance.MotionPreference = "off"
			settings.Appearance.ReduceMotion = false
			settings.Appearance.PauseInBackground = false
			for _, command := range []contracts.Operation{
				contracts.UpdateSettings{Settings: &settings},
				contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: workspace}},
				contracts.CreateSession{Name: "Drag to close"},
			} {
				if err := command.Apply(t.Context(), core); err != nil {
					t.Fatal(err)
				}
			}
			snapshot, err := core.Snapshot(t.Context())
			if err != nil || len(snapshot.Sessions) != 1 {
				t.Fatalf("fixture sessions=%d: %v", len(snapshot.Sessions), err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}
			app := startApp(t, binary, artifacts, "panels", data, "--local",
				"--appearance", appearance, "--width", "1800", "--height", "880")
			app.openSessionPanels(snapshot.Sessions[0].ID)
			pointer := func(kind string, x float64) {
				t.Helper()
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{
					"type": kind, "x": x, "y": 440,
				}}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			const width = 1800 - float64(design.WorkspaceInset)
			files := width - settings.FilesWidth
			type divider struct {
				name, label, openKey, seamKey string
				initial, target, direction    float64
			}
			panels := []divider{
				{"sidebar", "Session sidebar", "titlebar-sidebar", "seam:chat", settings.SidebarWidth, float64(design.SidebarMin), -1},
				{"workspace", "Tools workspace", "titlebar-right-pane", "seam:right", files - settings.RightPaneWidth - float64(design.WorkspaceGap)/2, files - float64(design.RightMin+design.WorkspaceGap/2), 1},
				{"files", "Files explorer", "titlebar-files", "seam:files", files, width - float64(design.FilesMin), 1},
			}
			waitSeam := func(panel divider, description string, expected float64, pressed bool) {
				t.Helper()
				app.await(panel.name+" "+description, func() error {
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					grip, err := tree.findKey(panel.seamKey)
					if err != nil {
						return err
					}
					if _, present := panelMotionNode(tree, panel.label); !present {
						return fmt.Errorf("%s missing", panel.label)
					}
					center := grip.Bounds.X + grip.Bounds.Width/2
					if math.Abs(center-expected) > 0.5 || grip.Bounds.Width == 0 {
						return fmt.Errorf("%s center %g, want %g", panel.seamKey, center, expected)
					}
					chat, ok := panelMotionNode(tree, "Conversation pane")
					if !ok {
						return fmt.Errorf("missing conversation pane")
					}
					transcript, err := tree.findKey("transcript-scope:" + snapshot.Sessions[0].ID)
					if err != nil {
						return err
					}
					if math.Abs(transcript.Bounds.X-chat.Bounds.X) > 1 || math.Abs(transcript.Bounds.Width-chat.Bounds.Width) > 1 {
						return fmt.Errorf("transcript %+v lags conversation pane %+v", transcript.Bounds, chat.Bounds)
					}
					tools, ok := panelMotionNode(tree, "Tools workspace")
					surface, present := panelMotionNode(tree, "Workspace surface")
					if !ok || !present || math.Abs(surface.Bounds.X-tools.Bounds.X) > 1 || math.Abs(surface.Bounds.Width-tools.Bounds.Width) > 1 {
						return fmt.Errorf("workspace surface %+v lags tools pane %+v", surface.Bounds, tools.Bounds)
					}
					if pressed && tree.Focus != grip.ID {
						return fmt.Errorf("%s lost focus while pressed: %q, want %q", panel.seamKey, tree.Focus, grip.ID)
					}
					return nil
				})
			}
			for _, panel := range panels {
				waitSeam(panel, "fully open", panel.initial, false)
			}
			for _, panel := range panels {
				waitSeam(panel, "before drag", panel.initial, false)
				target, direction := panel.target, panel.direction
				pointer("pointerMove", panel.initial)
				pointer("pointerDown", panel.initial)
				waitSeam(panel, "pressed", panel.initial, true)
				middle := (panel.initial + target) / 2
				pointer("pointerMove", middle)
				waitSeam(panel, "content follows pointer", middle, true)
				app.capture(panel.name + "-drag-held")
				pointer("pointerMove", target)
				waitSeam(panel, "stays open at minimum", target, true)
				pointer("pointerMove", target+direction*12)
				// Complete the collapse before releasing: the close must
				// be triggered by the continued drag, not pointerUp.
				app.await(panel.name+" closed while dragging", func() error {
					pointer("pointerMove", target+direction*13)
					tree, err := app.client.tree()
					if err != nil {
						return err
					}
					if _, present := panelMotionNode(tree, panel.label); present {
						return fmt.Errorf("%s remains visible", panel.name)
					}
					for _, label := range []string{"Session sidebar", "Tools workspace", "Files explorer"} {
						if label != panel.label {
							if _, present := panelMotionNode(tree, label); !present {
								return fmt.Errorf("neighbor %s closed", label)
							}
						}
					}
					return nil
				})
				pointer("pointerUp", target+direction*13)
				app.capture(panel.name + "-drag-closed")
				app.act(panel.openKey, "press", "")
				waitSeam(panel, "reopens at minimum", target, false)
				app.capture(panel.name + "-reopened-at-minimum")
			}
		})
	}
}
