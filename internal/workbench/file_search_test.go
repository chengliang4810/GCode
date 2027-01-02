package workbench

import (
	"context"
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func TestExplorerRestartsInterruptedSearchOnReturn(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	s.SwitchSession(snapshot.Sessions[0].ID)
	s.fileSearch = "layout"
	ctx, cancel := context.WithCancel(s.ctx)
	defer cancel()
	s.search.cancel, s.search.loading = cancel, true
	s.search.source = s.fileSearchSource()
	s.SwitchSession("")
	if ctx.Err() == nil || s.fileSearch != "" || s.search.loading {
		t.Fatal("search was not suspended with its conversation")
	}
	s.SwitchSession(snapshot.Sessions[0].ID)
	if s.search.loading || len(s.search.rows) != 2 || s.search.rows[1].ID != s.ProjectID+":internal/layout.go" {
		t.Fatalf("return did not resolve the pending search: %+v", s.search)
	}
	s.search.selection().Set(1)
	first := &s.search.rows[0]
	s.SwitchSession("")
	s.SwitchSession(snapshot.Sessions[0].ID)
	if len(s.search.rows) != 2 || &s.search.rows[0] != first || s.search.selection().Peek() != 1 {
		t.Fatal("return restarted a completed search or moved the selection")
	}
}

func TestExplorerVisibilityFollowsCommittedSettings(t *testing.T) {
	s, core, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	writeWorkspaceFile(t, snapshot.Projects[0].Path, "internal/.layout.go", []byte("package hidden"))
	if err := core.RefreshProjectFiles(t.Context(), contracts.RefreshProjectFiles{ID: s.ProjectID}); err != nil {
		t.Fatal(err)
	}
	s.Update(projectSnapshot(t, core))
	s.SwitchSession(snapshot.Sessions[0].ID)
	s.Dispatch = func(op contracts.Operation, _ func(error) bool) {
		if err := op.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(s.FilesView, 260, 420)
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("layout")
	tt.Key(0, ui.KeyDown)
	if len(s.search.rows) != 2 || tt.HasText(".layout.go") {
		t.Fatal("hidden file shown before enabling it")
	}
	if err := tt.Click("Show all files (even hidden)"); err != nil {
		t.Fatal(err)
	}
	if s.snapshot.Settings.Files.ShowHidden || tt.HasText(".layout.go") {
		t.Fatal("search switched before settings readback")
	}
	s.Update(projectSnapshot(t, core))
	tt.Frame()
	if !s.snapshot.Settings.Files.ShowHidden || !tt.HasText(".layout.go") || len(s.search.rows) != 3 || s.search.selection().Peek() != 2 {
		t.Fatalf("visibility or selection after readback: %v, selected %d", tt.Texts(), s.search.selection().Peek())
	}
	if err := tt.Click("Hide hidden and ignored files"); err != nil {
		t.Fatal(err)
	}
	s.Update(projectSnapshot(t, core))
	tt.Frame()
	if s.snapshot.Settings.Files.ShowHidden || tt.HasText(".layout.go") || len(s.search.rows) != 2 || s.search.selection().Peek() != 1 {
		t.Fatalf("clear visibility or selection: %v, selected %d", tt.Texts(), s.search.selection().Peek())
	}
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnter)
	if s.activeFile() != s.ProjectID+":internal/layout.go" {
		t.Fatalf("opened %q after visibility changes", s.activeFile())
	}
}

func TestExplorerSearchUsesServiceHierarchyKeyboardAndScope(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.SwitchSession("first")
	tt := ui.NewTester(s.FilesView, 286, 600)
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("layout")
	if len(s.search.rows) != 2 || s.search.rows[0].ID != s.ProjectID+":internal" || s.search.rows[1].ID != s.ProjectID+":internal/layout.go" {
		t.Fatalf("ancestor context missing: %+v", s.search.rows)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if s.activeFile() != s.ProjectID+":internal/layout.go" {
		t.Fatal("Enter did not open selected file")
	}
	s.SwitchSession("second")
	if s.fileSearch != "" || len(s.search.rows) > 0 {
		t.Fatal("search leaked into another conversation")
	}
	s.SwitchSession("first")
	tt.Frame()
	if s.fileSearch != "layout" || len(s.search.rows) != 2 {
		t.Fatal("conversation search state was discarded")
	}
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if s.fileSearch != "" || s.search.cancel != nil {
		t.Fatal("Escape retained query task")
	}
}
func TestOpenSearchLocationUsesUTF8ByteColumnAndRecentOrder(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.SwitchSession("one")
	for i := range snapshot.Files {
		if snapshot.Files[i].ID == s.ProjectID+":internal/layout.go" {
			snapshot.Files[i].Content = "package layout\n// 中文 example\n"
		}
	}
	s.Update(snapshot)
	s.OpenFileAt(s.ProjectID+":internal/layout.go", 2, 10)
	if got := s.documents[s.ProjectID+":internal/layout.go"].editor.CursorPos(); got != (editor.Pos{Line: 1, Col: 10}) {
		t.Fatalf("search caret: %+v", got)
	}
	s.OpenFile(s.ProjectID + ":README.md")
	s.OpenFile(s.ProjectID + ":internal/layout.go")
	recent := s.RecentFiles()
	if len(recent) != 2 || recent[0].FileID != s.ProjectID+":internal/layout.go" {
		t.Fatalf("recent access order: %+v", recent)
	}
	s.SwitchSession("two")
	if len(s.RecentFiles()) != 0 {
		t.Fatal("recent paths leaked across conversations")
	}
}
func TestRevealDirectoryClearsSearchAndExpandsAncestors(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.fileSearch = "layout"
	s.folders.Delete(s.ProjectID + ":cmd")
	s.RevealFile(s.ProjectID + ":cmd/app")
	if s.fileSearch != "" || !s.folders.Has(s.ProjectID+":cmd") || !s.folders.Has(s.ProjectID+":cmd/app") {
		t.Fatal("directory result was not revealed")
	}
}
func TestClosingSideSessionCallsOnlyItsLifecycleHook(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.RenderSession = func(string) {}
	called := ""
	s.OnCloseSession = func(id string) { called = id }
	s.OpenSession("agent")
	if called != "" {
		t.Fatal("opening a session called the close hook")
	}
	s.CloseActive()
	if called != "agent" {
		t.Fatal("session lifecycle hook missing")
	}
	s.OpenFile(snapshot.Files[0].ID)
	called = ""
	s.CloseActive()
	if called != "" {
		t.Fatal("file close called session hook")
	}
}
func TestSessionFileSearchDistinguishesExactLimitFromTruncation(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.fileSearch = "match"
	s.sessionFiles.active = true
	for i := range 201 {
		name := fmt.Sprintf("match-%03d.txt", i)
		file := contracts.File{ID: name, ProjectID: s.ProjectID, Path: name, Name: name, Kind: "file"}
		s.sessionFiles.files = append(s.sessionFiles.files, file)
		if i < 199 {
			continue
		}
		s.refreshFileSearch()
		if result := s.search.result; len(result.Files) != 200 || result.Truncated != (i == 200) {
			t.Fatalf("%d matches yielded %d results, truncated=%v", i+1, len(result.Files), result.Truncated)
		}
	}
}

func TestExplorerSearchNeverUsesContentAsFilename(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.fileSearch = "SidebarWidth"
	s.refreshFileSearch()
	if len(s.search.rows) != 0 {
		t.Fatal("file explorer rendered content matches as filename results")
	}
	s.search.result = contracts.WorkspaceSearchResult{}
}

func TestWorkspaceAndDockExplorerOwnTheirFocusListsAndDialogs(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	s.OpenSurface("files")
	showDock := ui.NewSignal(true)
	var workspaceInput, dockInput ui.Rect
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Column().Key("workspace-host").Style(style.Width(400), style.Height(style.Fill)).Children(func() { s.View() })
			ui.Show(showDock, func() {
				ui.Column().Key("dock-host").Style(style.Width(286), style.Height(style.Fill)).Children(func() { s.FilesDockView() })
			})
		})
	}, 686, 600)
	tt.Frame()
	for _, entry := range tt.AccessAll() {
		if entry.Role == ui.RoleTextField && entry.Name == "Search files" {
			if entry.Bounds.X < 400 {
				workspaceInput = entry.Bounds
			} else {
				dockInput = entry.Bounds
			}
		}
	}
	if workspaceInput.W == 0 || dockInput.W == 0 || workspaceInput == dockInput {
		t.Fatal("explorers do not have distinct search controls")
	}
	tt.ClickAt(ui.Point{X: dockInput.X + dockInput.W/2, Y: dockInput.Y + dockInput.H/2})
	tt.Type("layout")
	if len(s.search.rows) != 2 {
		t.Fatal("dock search did not update shared workspace results")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	var dockTreeFocused bool
	for _, entry := range tt.AccessAll() {
		if entry.Role == ui.RoleTree && entry.Focused && entry.Bounds.X >= 400 {
			dockTreeFocused = true
		}
	}
	if s.fileSearch != "" || !dockTreeFocused {
		t.Fatal("Escape from dock search did not focus only the dock tree")
	}
	tt.ClickAt(ui.Point{X: workspaceInput.X + workspaceInput.W/2, Y: workspaceInput.Y + workspaceInput.H/2})
	tt.Type("layout")
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if s.activeFile() != s.ProjectID+":internal/layout.go" {
		t.Fatal("workspace search could not open a file")
	}
	s.OpenSurface("files")
	for range 3 {
		showDock.Set(false)
		tt.Frame()
		showDock.Set(true)
		tt.Frame()
	}
	for _, host := range []string{"workspace", "dock"} {
		s.requestFileAction("create", "", host)
		tt.Frame()
		names := 0
		for _, label := range tt.Texts() {
			if label == "Name" {
				names++
			}
		}
		if names != 1 {
			t.Fatalf("%s opened %d file dialogs instead of one", host, names)
		}
		if err := tt.Click("Cancel"); err != nil {
			t.Fatal(err)
		}
	}
}
