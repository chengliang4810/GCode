package main

import (
	"context"
	"gcode/internal/testenv/relaytest"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func TestMobileNewProjectUsesHostFolders(t *testing.T) {
	for _, shape := range []struct {
		name          string
		width, height int
		dark, relay   bool
	}{{"narrow-light", 320, 680, false, false}, {"wide-dark", 800, 360, true, true}} {
		t.Run(shape.name, func(t *testing.T) {
			workspace, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			root := filepath.ToSlash(workspace)
			t.Setenv("HOME", workspace)
			t.Setenv("USERPROFILE", workspace)
			core := openMobileHost(t)
			fixture := relaytest.New(t)
			handler, err := (remote.Server{Core: core, Devices: fixture.Devices}).Handler()
			if err != nil {
				t.Fatal(err)
			}
			var address string
			if shape.relay {
				certificate, _ := relaytest.Certificate(t, "127.0.0.1")
				fixture.Serve(t, handler, certificate, nil)
				address = fixture.Address(t, certificate)
			} else {
				host := httptest.NewServer(handler)
				t.Cleanup(host.Close)
				address = host.URL
			}
			directory := t.TempDir()
			previousPath := appPath
			appPath = func(mygo.PathName) (string, error) { return directory, nil }
			t.Cleanup(func() { appPath = previousPath })
			if err := saveCredentials(credentials{Host: address, Token: fixture.Token}); err != nil {
				t.Fatal(err)
			}
			a := newApp()
			a.language = "en"
			t.Cleanup(a.link.stop)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := a.link.connect(ctx, address, "", "GCode test phone", ""); err != nil {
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
			click("Home")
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
			click("Home")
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
