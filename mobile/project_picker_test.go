package main

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

type projectPickerHost struct {
	*engine.Engine
	root string
}

func (h projectPickerHost) ListDirectoryLocations(context.Context, contracts.DirectoryRequest) (contracts.DirectoryLocations, error) {
	return contracts.DirectoryLocations{Locations: []contracts.DirectoryLocation{{Name: "Workspaces", Path: h.root}}}, nil
}

func TestMobileNewProjectUsesHostFolders(t *testing.T) {
	for _, shape := range []struct {
		name          string
		width, height int
		dark          bool
	}{{"narrow-light", 320, 680, false}, {"wide-dark", 800, 360, true}} {
		t.Run(shape.name, func(t *testing.T) {
			workspace, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.ToSlash(workspace)
			// macOS temporary directories can sit beneath the /var symlink.
			home, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			store, err := storage.Open(storage.Options{Home: home})
			if err != nil {
				t.Fatal(err)
			}
			core, err := engine.Open(engine.Options{Storage: store})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = core.Close() })
			fixture := newRelayFixture(t)
			handler, err := (remote.Server{Core: projectPickerHost{Engine: core, root: root}, Devices: fixture.devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			host := httptest.NewServer(handler)
			t.Cleanup(host.Close)
			directory := t.TempDir()
			previousPath := appPath
			appPath = func(mygo.PathName) (string, error) { return directory, nil }
			t.Cleanup(func() { appPath = previousPath })
			if err := saveCredentials(credentials{Host: host.URL, Token: fixture.clientToken}); err != nil {
				t.Fatal(err)
			}
			a := newApp()
			a.language = "en"
			t.Cleanup(a.link.stop)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := a.link.connect(ctx, host.URL, "", "GCode test phone", ""); err != nil {
				t.Fatal(err)
			}
			a.projectQuery.Set("nothing matches")
			tt := ui.NewTesterWith(a.view, float32(shape.width), float32(shape.height), ui.TesterOptions{Dark: shape.dark})
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatalf("click %q: %v; visible: %v", label, err, tt.Texts())
				}
				tt.Advance(500 * time.Millisecond)
			}
			click("New")
			click("New project")
			click("Workspaces")
			click("New folder")
			if !tt.HasText("Folder name") {
				t.Fatalf("missing folder form: %v", tt.Texts())
			}
			a.newProject.Peek().folder.Set("Phone project")
			tt.Frame()
			click("Create folder")
			if got := a.newProject.Peek().listing.Path; got != root+"/Phone project" {
				t.Fatalf("folder = %q", got)
			}
			click("Add project")
			if a.newProject.Peek() != nil || a.projectQuery.Peek() != "" || a.screen != screenSessions {
				t.Fatal("the picker did not return to the unfiltered project list")
			}
			state, err := core.Snapshot(t.Context())
			if err != nil || len(state.Projects) != 1 || state.Projects[0].Name != "Phone project" ||
				!contracts.SameProjectPath(state.Projects[0].Path, root+"/Phone project") {
				t.Fatalf("host did not register the selected folder: %v, %v", state.Projects, err)
			}
			eventually(t, 5*time.Second, "new project in the phone projection", func() bool {
				projects := a.link.projects()
				return len(projects) == 1 && projects[0].Name == "Phone project"
			})
			a.hostProjectionChanged()
			tt.Frame()
			if !tt.HasText("Phone project") {
				t.Fatalf("project list did not display the host's project: %v", tt.Texts())
			}
			click("New")
			click("New project")
			click("Workspaces")
			click("Phone project")
			click("Add project")
			if a.newProject.Peek() == nil || a.newProject.Peek().problem == "" || a.newProject.Peek().listing.Path != root+"/Phone project" {
				t.Fatal("host refusal did not preserve the open picker and selection")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Advance(500 * time.Millisecond)
			if a.newProject.Peek() != nil {
				t.Fatal("Back did not dismiss the picker")
			}
		})
	}
}
