package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"github.com/egoist/mygo/ui"
)

func standaloneSession(t *testing.T, core *host.Host, name string) contracts.Session {
	t.Helper()
	if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: name}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, session := range snapshot.Sessions {
		if session.Title == name && session.ProjectID == "" && session.CWD != "" {
			return session
		}
	}
	t.Fatalf("missing workspace for %q", name)
	return contracts.Session{}
}

func writeWorkspaceFile(t *testing.T, root, name string, body []byte) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSessionExplorerCanRetryWithoutClosingTheFilesPane(t *testing.T) {
	s, core, _ := testWorkspace(t)
	current := standaloneSession(t, core, "focused")
	if err := os.Remove(current.CWD); err != nil {
		t.Fatal(err)
	}
	s.Update(projectSnapshot(t, core))
	s.SwitchSession(current.ID)
	tt := ui.NewTester(s.FilesView, 220, 600)
	detail := s.sessionFiles.error
	if _, ok := tt.AccessByRole(ui.RoleAlert, "File loading incomplete: "+detail); !ok || detail == "" {
		t.Fatalf("missing directory error %q in %v", detail, tt.Texts())
	}
	writeWorkspaceFile(t, current.CWD, "docs/current.txt", []byte("recovered"))
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.scopeID != current.ID || s.sessionFiles.error != "" || !tt.HasText("docs") || tt.HasText("File loading incomplete: "+detail) {
		t.Fatalf("retry did not recover the same directory: %v", tt.Texts())
	}
}

func TestSessionExplorerSeparatesRootsAndPreservesFolderState(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			s, core, _ := testWorkspace(t)
			one := standaloneSession(t, core, "one")
			two := standaloneSession(t, core, "two")
			writeWorkspaceFile(t, one.CWD, "docs/one.txt", []byte("document one"))
			writeWorkspaceFile(t, two.CWD, "docs/two.txt", []byte("document two"))
			snapshot := projectSnapshot(t, core)
			snapshot.Settings.Appearance.Mode = "light"
			if dark {
				snapshot.Settings.Appearance.Mode = "dark"
			}
			s.Update(snapshot)
			s.SwitchSession(one.ID)
			tt := ui.NewTester(s.FilesView, 320, 700)
			if roots := s.filesIn(""); len(roots) != 1 || s.explorerFiles()[roots[0].index].Path != "docs" {
				t.Fatalf("mixed project roots: %+v", roots)
			}
			if tt.HasText("one.txt") {
				t.Fatal("directory started expanded")
			}
			if err := tt.Click("docs"); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText("one.txt") {
				t.Fatal("click did not expand directory")
			}
			if err := tt.Click("one.txt"); err != nil {
				t.Fatal(err)
			}
			if s.active < 0 || s.active >= len(s.tabs) {
				t.Fatal("opening a file did not create a tab")
			}
			doc := s.documents[s.tabs[s.active].id]
			if doc == nil || doc.sourceSession != one.ID || doc.editor.Buffer.String() != "document one" {
				t.Fatal("opened the wrong session file")
			}
			writeWorkspaceFile(t, one.CWD, "docs/generated.txt", []byte("generated"))
			generation := s.sessionFiles.generation
			for i := range snapshot.Sessions {
				if snapshot.Sessions[i].ID != one.ID {
					continue
				}
				snapshot.Sessions[i].Status = contracts.Working
				snapshot.Sessions[i].UpdatedAt = time.Unix(10, 0)
				s.Update(snapshot)
				if s.sessionFiles.generation != generation {
					t.Fatal("streaming update rescanned the directory")
				}
				snapshot.Sessions[i].Status = contracts.Idle
				s.Update(snapshot)
			}
			tt.Frame()
			if s.sessionFiles.generation != generation+1 || !tt.HasText("generated.txt") {
				t.Fatalf("completed task did not refresh generated files: %v", tt.Texts())
			}
			s.SwitchSession(two.ID)
			tt.Frame()
			if tt.HasText("one.txt") || tt.HasText("two.txt") || len(s.filesIn("")) != 1 {
				t.Fatal("switch leaked files or expansion state")
			}
			s.fileSearch = "two.txt"
			s.refreshFileSearch()
			if len(s.search.result.Files) != 1 || s.search.result.Files[0].FileID != s.filesIn(s.filesIn("")[0].ID)[0].ID {
				t.Fatal("search did not use current session")
			}
			s.SwitchSession(one.ID)
			tt.Frame()
			if !tt.HasText("one.txt") || tt.HasText("two.txt") {
				t.Fatal("return did not restore only the first session's folder state")
			}
			s.ProjectID = ""
			s.SwitchSession("")
			if len(s.filesIn("")) != 0 {
				t.Fatal("empty canvas aggregated all projects")
			}
		})
	}
}
