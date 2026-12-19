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
	"gcode/internal/engine"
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
			core, err := openExecutionCore(t, engine.Options{Storage: store})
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
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+snapshot.Sessions[0].ID, "press", "")
			app.act("titlebar-right-pane", "press", "")
			app.act("titlebar-files", "press", "")
			pointer := func(kind string, x float64) {
				t.Helper()
				if err := app.client.call("input", map[string]any{"events": []map[string]any{{
					"type": kind, "x": x, "y": 440,
				}}}, nil); err != nil {
					t.Fatal(err)
				}
			}
			const width = 1800
			files := width - settings.FilesWidth
			for _, panel := range []struct {
				name, label, openKey, seamKey string
				initial, target, direction    float64
			}{
				{"sidebar", "Session sidebar", "titlebar-sidebar", "seam:chat", settings.SidebarWidth, float64(design.SidebarMin), -1},
				{"workspace", "Tools workspace", "titlebar-right-pane", "seam:right", files - settings.RightPaneWidth, files - float64(design.RightMin), 1},
				{"files", "Files explorer", "titlebar-files", "seam:files", files, width - float64(design.FilesMin), 1},
			} {
				// During a drag the content keeps its previous size while the divider moves.
				waitSeam := func(description string, expected float64) {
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
						return nil
					})
				}
				app.waitKey("seam:files")
				waitSeam("before drag", panel.initial)
				target, direction := panel.target, panel.direction
				if err := app.client.call("input", map[string]any{"events": []map[string]any{
					{"type": "pointerMove", "x": panel.initial, "y": 440},
					{"type": "pointerDown", "x": panel.initial, "y": 440},
					{"type": "pointerMove", "x": target, "y": 440},
				}}, nil); err != nil {
					t.Fatal(err)
				}
				waitSeam("stays open at minimum", target)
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
				waitSeam("reopens at minimum", target)
				app.capture(panel.name + "-reopened-at-minimum")
			}
		})
	}
}
