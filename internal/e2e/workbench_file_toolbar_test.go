//go:build e2e

package e2e

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/storage"
)

func TestDesktopLocalWorkbenchFileToolbar(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			binary, artifacts := testPaths(t)
			data, workspace := filepath.Join(artifacts, "data"), filepath.Join(artifacts, "workspace")
			if err := os.MkdirAll(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			const source = "# Release notes\n\nSearch target appears twice.\n\nAnother target.\n"
			if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte(source), 0600); err != nil {
				t.Fatal(err)
			}
			imageFile, err := os.Create(filepath.Join(workspace, "diagram.png"))
			if err != nil {
				t.Fatal(err)
			}
			bitmap := image.NewNRGBA(image.Rect(0, 0, 96, 64))
			for y := range 64 {
				for x := range 96 {
					bitmap.SetNRGBA(x, y, color.NRGBA{R: 44, G: 117, B: 179, A: 255})
				}
			}
			if err := png.Encode(imageFile, bitmap); err != nil {
				_ = imageFile.Close()
				t.Fatal(err)
			}
			if err := imageFile.Close(); err != nil {
				t.Fatal(err)
			}

			store, err := storage.Open(storage.Options{Directory: data})
			if err != nil {
				t.Fatal(err)
			}
			core, err := openExecutionFixture(t, engine.Options{Storage: store})
			if err != nil {
				_ = store.Close()
				t.Fatal(err)
			}
			defer core.Close()
			ctx := t.Context()
			settings := contracts.DefaultSettings()
			settings.Appearance.ReduceMotion = true
			if err := core.Execute(ctx, contracts.Command{Kind: "settings.update", Settings: &settings}); err != nil {
				t.Fatal(err)
			}
			if err := core.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &contracts.ProjectCreate{Path: workspace}}); err != nil {
				t.Fatal(err)
			}
			state, err := core.Snapshot(ctx)
			if err != nil || len(state.Projects) != 1 {
				t.Fatalf("fixture project missing: %v", err)
			}
			project := state.Projects[0].ID
			if err := core.Execute(ctx, contracts.Command{Kind: "session.create", ProjectID: project, Name: "Release notes review"}); err != nil {
				t.Fatal(err)
			}
			state, err = core.Snapshot(ctx)
			if err != nil || len(state.Sessions) != 1 {
				t.Fatalf("fixture conversation missing: %v", err)
			}
			if err := core.Close(); err != nil {
				t.Fatal(err)
			}

			app := startApp(t, binary, artifacts, "file-toolbar", data, "--local", "--appearance", appearance,
				"--language", "en", "--width", "1180", "--height", "720")
			app.act("back-to-conversations", "press", "")
			app.act("sidebar-session:"+state.Sessions[0].ID, "press", "")
			app.act("titlebar-files", "press", "")
			app.act(project+":diagram.png", "press", "")
			app.await("image preview is visible", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				if !activityTreeContains(tree, "Image preview") {
					return fmt.Errorf("image preview is missing")
				}
				return nil
			})
			app.capture("image-preview-toolbar")
			tree, err := app.client.tree()
			if err != nil {
				t.Fatal(err)
			}
			for _, node := range tree.Nodes {
				if node.Role == "button" && slices.Contains([]string{"Find in file", "Find in source", "Save file"}, node.Label) {
					t.Errorf("image preview offers the text editor action %q", node.Label)
				}
			}

			app.act(project+":README.md", "press", "")
			app.await("Markdown preview is visible", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Role == "heading" && node.Label == "Release notes" {
						return nil
					}
				}
				return fmt.Errorf("Markdown preview heading is missing")
			})
			app.capture("markdown-before-find")
			app.pressLinkLabel("button", "Find in source")
			app.await("find query is focused in the Markdown source editor", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				var editorVisible, queryFocused bool
				for _, node := range tree.Nodes {
					editorVisible = editorVisible || node.Role == "textField" && node.Label == "README.md" && node.Value == source
					queryFocused = queryFocused || node.Role == "textField" && node.Label == "Find" && tree.Focus == node.ID
				}
				if !editorVisible || !queryFocused {
					return fmt.Errorf("Markdown editor visible=%t, find query focused=%t", editorVisible, queryFocused)
				}
				return nil
			})
			app.capture("markdown-after-find")
			const query = "target"
			if err := app.client.call("input", map[string]any{"events": []map[string]any{{"type": "text", "text": query}}}, nil); err != nil {
				t.Fatal(err)
			}
			first := strings.Index(source, query)
			app.await("typing selects the first find match in the source", func() error {
				tree, err := app.linkTree()
				if err != nil {
					return err
				}
				for _, node := range tree.Nodes {
					if node.Role == "textField" && node.Label == "README.md" && node.Selection != nil && *node.Selection == [2]int{first, first + len(query)} {
						return nil
					}
				}
				return fmt.Errorf("the expected source text was not selected")
			})
			app.capture("markdown-find-match")
		})
	}
}
