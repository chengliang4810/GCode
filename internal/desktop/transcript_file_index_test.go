package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestTranscriptActivityBadgeOpensExactFile(t *testing.T) {
	for _, names := range [][2]string{{"K.txt", "K.txt"}, {"A.txt", "a.txt"}} {
		t.Run(names[0], func(t *testing.T) {
			probe := t.TempDir()
			if err := os.WriteFile(filepath.Join(probe, names[0]), nil, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(probe, names[1])); err == nil {
				t.Skipf("volume does not allow both names %q", names)
			} else if !os.IsNotExist(err) {
				t.Fatal(err)
			}
			a := openProjectFiles(t, map[string]string{names[0]: "body of " + names[0], names[1]: "body of " + names[1]})
			dir := a.state.Projects[0].Path
			a.selectSession(a.state.Sessions[0].ID)
			for order := range 2 {
				next := a.state
				next.Revision++
				next.Files = slices.Clone(next.Files)
				slices.Reverse(next.Files)
				a.apply(next)
				for _, name := range names {
					for _, path := range []string{name, filepath.Join(dir, name)} {
						m := contracts.Message{ID: "read-file", SessionID: a.sessionID, Role: "assistant", Blocks: []contracts.Block{
							{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolReadFile, Path: path, Status: "completed"}},
						}}
						a.rememberActivityFold(m.ID+":activity:read", true)
						tt := transcriptTester(t, a, &m, 540, 300, order == 1)
						if err := tt.Click("Open file: " + path); err != nil {
							t.Fatal(err)
						}
						tabs, selected := a.workspace.Tabs()
						if len(tabs) != 1 || selected != 0 || tabs[0].ID != a.projectID+":"+name {
							t.Fatalf("order %d, %q opened %+v", order, path, tabs)
						}
						view := ui.NewTester(a.workspace.View, 640, 400)
						view.Frame()
						field, ok := view.AccessByRole(ui.RoleTextField, name)
						if !ok {
							t.Fatalf("missing editor for %q", name)
						}
						view.ClickAt(field.Bounds.Center())
						view.Key(ui.Cmd, ui.KeyA)
						view.Key(ui.Cmd, ui.KeyC)
						if got := view.Clipboard(); got != "body of "+name {
							t.Fatalf("order %d, %q opened body %q", order, path, got)
						}
						view.Close()
						tt.Close()
						a.workspace.CloseActive()
					}
				}
			}
		})
	}
}

func TestTranscriptActivityFileIndexKeepsDistinctHostPaths(t *testing.T) {
	for _, root := range []string{"/project", "D:/project"} {
		a := &App{projectID: "project"}
		a.state.Projects = []contracts.Project{{ID: a.projectID, Path: root}}
		names := []string{"A", "a", "K", "K", "S", "ſ", "µ", "μ"}
		for _, name := range names {
			a.state.Files = append(a.state.Files, contracts.File{
				ID: name, ProjectID: a.projectID, Path: "src/" + name + ".txt", Kind: "file",
			})
		}
		for _, name := range names {
			for _, prefix := range []string{"./src/", root + "/src/", "src\\"} {
				path := prefix + name + ".txt"
				file, ok := a.indexedActivityFile("", path)
				if !ok || file.ID != name {
					t.Errorf("under %q, %q resolved to %q", root, path, file.ID)
				}
			}
		}
	}
}

func TestTranscriptFileLinksDoNotRescanFilesOnScroll(t *testing.T) {
	a := linkTestApp(t)
	for i := range 5000 {
		a.state.Files = append(a.state.Files, contracts.File{
			ID: fmt.Sprint(i), ProjectID: a.projectID, Path: fmt.Sprintf("src/package%d/file.go", i), Kind: "file",
		})
	}
	targets := []string{"src/package0/file.go", "src/package1/file.go", "src/package2/file.go", "unknown.go"}
	resolve := func() {
		for _, target := range targets {
			// Markdown creates a config per block on each rebuild.
			a.linkConfig(a.sessionID, "", nil).Resolve(target)
		}
	}
	resolve()
	if allocations := testing.AllocsPerRun(10, resolve); allocations > 256 {
		t.Fatalf("scrolling four file links allocated %.0f objects; project paths must be indexed once per snapshot", allocations)
	}
}

func TestTranscriptFileLinksRefreshOnAcceptedSnapshot(t *testing.T) {
	a := linkTestApp(t)
	config := a.linkConfig(a.sessionID, "", nil)
	initial, ok := config.Resolve("guide.MARKDOWN")
	if !ok || !initial.KnownFile || initial.Label != "guide.MARKDOWN" {
		t.Fatalf("initial file link: %+v, %v", initial, ok)
	}
	next := a.state
	next.Revision++
	next.Files = append(slices.Clone(next.Files), contracts.File{
		ID: "duplicate", ProjectID: a.projectID, Path: "docs/guide.MARKDOWN", Kind: "file",
	})
	a.apply(next)
	duplicate, ok := config.Resolve("guide.MARKDOWN")
	if !ok || !duplicate.KnownFile || duplicate.Label != filepath.Base(a.state.Projects[0].Path)+"/guide.MARKDOWN" {
		t.Fatalf("new duplicate did not update the label: %+v, %v", duplicate, ok)
	}
	next = a.state
	next.Revision++
	next.Files = slices.DeleteFunc(slices.Clone(next.Files), func(file contracts.File) bool { return file.ProjectID == a.projectID && file.Path == "guide.MARKDOWN" })
	a.apply(next)
	deleted, ok := config.Resolve("guide.MARKDOWN")
	if !ok || deleted.KnownFile {
		t.Fatalf("deleted file remained indexed: %+v, %v", deleted, ok)
	}
	next = a.state
	next.Revision++
	next.Projects = slices.Clone(next.Projects)
	next.Projects[0].Path = "/relocated"
	next.Sessions = slices.Clone(next.Sessions)
	next.Sessions[0].CWD = "/relocated"
	a.apply(next)
	moved, ok := config.Resolve("docs/guide.MARKDOWN")
	if !ok || !moved.KnownFile || moved.Tooltip != "/relocated/docs/guide.MARKDOWN" {
		t.Fatalf("project relocation retained old paths: %+v, %v", moved, ok)
	}
}

func TestTranscriptFileIndexPreservesPathSemantics(t *testing.T) {
	for _, tc := range []struct {
		root, file, target string
		known              bool
	}{
		{"/workspace", "Guide.md", "/workspace/Guide.md", true},
		{"/workspace", "Guide.md", "/workspace/guide.md", false},
		{`C:\workspace`, `docs\Guide.md`, "c:/WORKSPACE/docs/guide.md", true},
		{"/workspace", "Σ.md", "/workspace/ς.md", false},
	} {
		t.Run(tc.root+"/"+tc.target, func(t *testing.T) {
			a := &App{}
			project := contracts.Project{ID: "project", Path: tc.root}
			a.state.Files = []contracts.File{{ID: "file", ProjectID: project.ID, Path: tc.file, Kind: "file"}}
			known, label := a.transcriptFiles(project).lookup(tc.target)
			if known != tc.known || label == "" {
				t.Fatalf("known=%v label=%q, want known=%v", known, label, tc.known)
			}
		})
	}
	for _, pair := range [][2]string{{"Σ", "ς"}, {"K", "K"}, {"S", "ſ"}, {"i", "ı"}} {
		if got := foldLinkName(pair[0]) == foldLinkName(pair[1]); got != strings.EqualFold(pair[0], pair[1]) {
			t.Fatalf("changed Unicode case semantics for %q", pair)
		}
	}
}

func TestTranscriptFileIndexSurvivesUnrelatedSnapshotAndSameCountRename(t *testing.T) {
	a := linkTestApp(t)
	project := a.state.Projects[0]
	cached := a.transcriptFiles(project)
	next := a.state
	next.Revision++
	a.apply(next)
	if a.transcriptFiles(project) != cached {
		t.Fatal("unrelated snapshot rebuilt file index")
	}
	next = a.state
	next.Revision++
	next.Files = slices.Clone(next.Files)
	next.Files[0].Path = "renamed-file.md"
	a.apply(next)
	if a.transcriptFiles(project) == cached {
		t.Fatal("same-count rename left stale file index")
	}
}
