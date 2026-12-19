package desktop

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func pickerApp(t *testing.T) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, "notes", "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	return projectApp(t, filepath.Join(home, "notes"), completeChat)
}

func TestComposerProjectHoverClearKeepsDraftAndRemovesTarget(t *testing.T) {
	a := pickerApp(t)
	project := a.state.Projects[0]
	a.newProjectConversation(project.ID)
	a.draft = "Keep the draft while clearing its project"
	device := a.deviceID
	tt := ui.NewTester(a.View, 1320, 880)
	label := "Select project: " + project.Name
	picker, ok := tt.Find(label)
	if !ok {
		t.Fatal("project picker missing")
	}
	if _, ok := tt.Find("Don't work in a project"); ok {
		t.Fatal("clear action visible before hover")
	}
	tt.MoveTo(ui.Point{X: picker.X + picker.W/2, Y: picker.Y + picker.H/2})
	if _, ok := tt.Find("Don't work in a project"); !ok {
		t.Fatal("hover did not replace the folder with a clear action")
	}
	if after, _ := tt.Find(label); after.X != picker.X || after.Y != picker.Y {
		t.Fatal("hover replacement moved the project name")
	}
	a.branch, a.footerGit.Branch = "stale-project-branch", "stale-project-branch"
	if err := tt.Click("Don't work in a project"); err != nil {
		t.Fatal(err)
	}
	if a.projectID != "" || a.branch != "" || a.footerGit.Branch != "" || a.footerGit.Scope.Valid() ||
		a.workspace.ProjectID != "" || a.projectMenuSignal().Get() {
		t.Fatalf("clear retained a project target or opened its picker: project=%q branch=%q footer=%+v", a.projectID, a.branch, a.footerGit)
	}
	if a.draft != "Keep the draft while clearing its project" || a.deviceID != device {
		t.Fatal("clearing project changed the draft or its device")
	}
	if _, ok := tt.Find("Select project: Don't work in a project"); !ok {
		t.Fatal("cleared project label missing")
	}
	a.selectSession(a.state.Sessions[0].ID)
	a.selectSession("")
	if a.projectID != "" || a.draft != "Keep the draft while clearing its project" {
		t.Fatal("session browsing restored the removed project or lost the draft")
	}
	holdDesktopJobs(t, a)
	a.send(a.draft)
	command := nextSendJob(t, a)
	if command.ProjectID != "" || command.Send.ProjectID != "" || command.Send.Branch != "" || command.Send.Checkout != nil {
		t.Fatalf("project-free draft sent a stale target: project=%q request=%+v", command.ProjectID, command.Send)
	}
}

func TestCreatedProjectSelectsNewConversationWithoutChangingExistingSession(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			a := pickerApp(t)
			session := a.state.Sessions[0]
			a.selectSession(session.ID)
			a.draft = "Keep existing conversation draft"
			request := contracts.ProjectCreate{DeviceID: "local", Path: t.TempDir(), Name: "Created"}
			if fail {
				request.Path = filepath.Join(request.Path, "missing")
			}
			a.newProject.submission, a.newProject.submissionID = &request, "create"
			a.projectDialogSignal().Set(true)
			cmd := contracts.CreateProject{ID: "create", ProjectCreate: &request}
			err := cmd.Apply(t.Context(), a.service)
			if fail != (err != nil) {
				t.Fatalf("create: %v", err)
			}
			a.apply(desktopSnapshot(t, a.service, session.ID))
			a.projectCommandFinished(cmd, err)
			project := a.state.Projects[len(a.state.Projects)-1]
			if fail {
				if a.sessionID != session.ID || a.projectID != session.ProjectID || !a.projectDialogSignal().Peek() || a.newProject.created != nil {
					t.Fatal("failed creation changed the conversation target")
				}
				return
			}
			if a.sessionID != "" || a.route != "chat" || a.projectID != project.ID || a.deviceID != project.DeviceID || a.branch != project.Branch {
				t.Fatal("successful creation did not open a new conversation targeting the created project")
			}
			a.selectSession(session.ID)
			if a.draft != "Keep existing conversation draft" || a.currentSession().ProjectID != session.ProjectID {
				t.Fatal("project creation changed the existing conversation or lost its draft")
			}
			a.selectSession("")
			if a.projectID != project.ID {
				t.Fatal("returning to the new conversation lost the created project selection")
			}
		})
	}
}

// A host stores the absolute path it resolved itself. A Windows host answers
// with backslashes for the slashes the folder browser reported, and the reply
// can reach the picker before the snapshot carrying the new project's ID.
func TestCreatedProjectMatchesHostNormalizedPathSeparators(t *testing.T) {
	a := pickerApp(t)
	path := t.TempDir()
	request := contracts.ProjectCreate{DeviceID: "local", Name: "notes", Path: filepath.ToSlash(path)}
	desktopExecute(t, a.service, contracts.CreateProject{ID: "create", ProjectCreate: &request})
	a.apply(desktopSnapshot(t, a.service))
	var project contracts.Project
	for _, candidate := range a.state.Projects {
		if contracts.SameProjectPath(candidate.Path, path) {
			project = candidate
			break
		}
	}
	if project.ID == "" {
		t.Fatal("created project is absent from the host snapshot")
	}
	if request.Path == project.Path {
		request.Path = strings.ReplaceAll(request.Path, "/", "\\")
	}
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	a.projectCommandFinished(contracts.CreateProject{ID: "create", ProjectCreate: &request}, nil)
	if a.sessionID != "" || a.projectID != project.ID || a.deviceID != project.DeviceID || a.newProject.created != nil {
		t.Fatalf("host-normalized path did not select the created project: project %q device %q created %+v", a.projectID, a.deviceID, a.newProject.created)
	}
	rows := []sidebarRow{{Project: true, ProjectID: project.ID}}
	a.sidebarUI.revealProject = &request
	a.prepareSidebarList(rows)
	if a.sidebarUI.revealProject != nil {
		t.Fatal("sidebar did not reveal the project created from a host-normalized path")
	}
}

func TestNewProjectDeviceFolderKeyboardAndSubmit(t *testing.T) {
	a := pickerApp(t)
	before := len(a.state.Projects)
	a.sidebarUI.projectsClosed = true
	a.draft = "Keep project draft"
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 1 || a.newProject.deviceID != "local" {
		t.Fatal("device choice failed")
	}
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 2 || a.newProject.listing.Path == "" {
		t.Fatalf("Home choice: %+v", a.newProject)
	}
	tt.Type("notes/")
	if !strings.HasSuffix(a.newProject.listing.Path, "/notes") {
		t.Fatal("slash did not descend into named folder")
	}
	tt.Type("internal")
	tt.Key(0, ui.KeyEnter)
	if !strings.HasSuffix(a.newProject.listing.Path, "/internal") {
		t.Fatal("folder keyboard activation failed")
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if a.projectDialogSignal().Peek() || len(a.state.Projects) != before+1 {
		t.Fatalf("project submit: open %t, error %s, count %d", a.projectDialogSignal().Peek(), a.newProject.error, len(a.state.Projects))
	}
	project := a.state.Projects[len(a.state.Projects)-1]
	if project.DeviceID != "local" || project.Name != "internal" {
		t.Fatalf("create discarded selection: %+v", project)
	}
	if a.projectID != project.ID || a.deviceID != project.DeviceID || a.branch != project.Branch || a.workspace.ProjectID != project.ID {
		t.Fatal("created project was not selected as the conversation target")
	}
	if a.sidebarUI.projectsClosed || a.draft != "Keep project draft" {
		t.Fatal("creating a project left it hidden or changed the draft")
	}
}
func TestNewProjectOfflineAndTypedPathRecoverWithoutInventingFolders(t *testing.T) {
	a := pickerApp(t)
	a.openNewProject()
	tt := ui.NewTester(a.View, 900, 600)
	a.chooseProjectDevice("unknown-device")
	tt.Frame()
	if a.newProject.error == "" || a.newProject.loading {
		t.Fatal("offline device did not produce recoverable error")
	}
	a.openNewProject()
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	if err := tt.Click("Edit path"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(filepath.ToSlash(filepath.Join(t.TempDir(), "missing")))
	tt.Key(0, ui.KeyEnter)
	if a.newProject.error == "" || !a.projectDialogSignal().Peek() {
		t.Fatal("invalid typed path accepted")
	}
	a.projectBrowse(filepath.ToSlash(a.state.Projects[0].Path))
	tt.Frame()
	if a.newProject.error != "" {
		t.Fatal(a.newProject.error)
	}
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	if !a.projectDialogSignal().Peek() || a.newProject.error == "" {
		t.Fatal("duplicate path did not stay in picker with error")
	}
}
func TestProjectPickerListsHostLocations(t *testing.T) {
	a := pickerApp(t)
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 1 || a.newProject.loading {
		t.Fatalf("device choice: %+v", a.newProject)
	}
	rows := a.projectPickerRows()
	if len(rows) == 0 || rows[0].key != "home" || rows[0].glyph != "home" {
		t.Fatalf("home row missing: %+v", rows)
	}
	locations, err := a.service.(contracts.ProjectDirectoryService).ListDirectoryLocations(t.Context(), contracts.DirectoryRequest{DeviceID: "local"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != len(locations.Locations) {
		t.Fatalf("locations=%v rows=%v", locations, rows)
	}
	for i, row := range rows {
		if row.location == nil || *row.location != locations.Locations[i] {
			t.Fatalf("location %d not from host: %+v", i, row)
		}
	}
	if err := tt.Click("Project folder: " + rows[0].title); err != nil {
		t.Fatal(err)
	}
	if a.newProject.step != 2 || a.newProject.error != "" || a.newProject.listing.Path != rows[0].location.Path {
		t.Fatalf("home: %+v", a.newProject)
	}
	a.projectPickerBack()
	tt.Frame()
	if a.newProject.step != 1 {
		t.Fatal("back from home did not return to locations")
	}
}

func TestNewProjectCreatesFolderInsideTheBrowsedFolder(t *testing.T) {
	a := pickerApp(t)
	before := len(a.state.Projects)
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 2 || a.newProject.error != "" {
		t.Fatalf("folder step: %+v", a.newProject)
	}
	parent := a.newProject.listing.Path
	if parent != filepath.ToSlash(os.Getenv("HOME")) {
		t.Fatalf("unexpected folder %q", parent)
	}
	if _, ok := a.service.(contracts.ProjectDirectoryCreator); !ok {
		t.Fatal("picker backend cannot create folders")
	}
	if err := tt.Click("New folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.newProject.folderForm {
		t.Fatal("new folder form did not open")
	}
	tt.Type("brand-new")
	if a.newProject.folderName != "brand-new" || a.newProject.query != "" {
		t.Fatalf("folder name draft: %+v", a.newProject)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	want := parent + "/brand-new"
	if a.newProject.folderForm || a.newProject.error != "" || a.newProject.folderName != "" {
		t.Fatalf("folder creation: %+v", a.newProject)
	}
	if a.newProject.listing.Path != want || len(a.newProject.listing.Entries) != 0 {
		t.Fatalf("new folder listing: %+v", a.newProject.listing)
	}
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	if a.projectDialogSignal().Peek() || len(a.state.Projects) != before+1 {
		t.Fatalf("project created from the new folder: open %t, error %s, count %d", a.projectDialogSignal().Peek(), a.newProject.error, len(a.state.Projects))
	}
	project := a.state.Projects[len(a.state.Projects)-1]
	if filepath.ToSlash(project.Path) != want || project.Name != "brand-new" || project.DeviceID != "local" {
		t.Fatalf("created project: %+v", project)
	}
}
func TestNewProjectFolderCreationKeepsThePickerOnRejection(t *testing.T) {
	a := pickerApp(t)
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 2 || a.newProject.error != "" {
		t.Fatalf("folder step: %+v", a.newProject)
	}
	path := a.newProject.listing.Path
	if path != filepath.ToSlash(os.Getenv("HOME")) {
		t.Fatalf("unexpected folder %q", path)
	}
	a.newProject.folderForm = true
	a.newProject.folderName = "notes"
	a.createProjectFolder()
	tt.Frame()
	if a.newProject.error == "" || !a.projectDialogSignal().Peek() || a.newProject.listing.Path != path || a.newProject.folderName != "notes" {
		t.Fatalf("rejected folder creation: %+v", a.newProject)
	}
	// The draft stays editable so the user can pick another name.
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.newProject.folderForm || a.newProject.folderName != "" {
		t.Fatalf("cancel kept the form: %+v", a.newProject)
	}
}
func TestSidebarNewProject(t *testing.T) {
	a := pickerApp(t)
	tt := ui.NewTester(a.View, 1320, 1100)

	if err := tt.Click("New project"); err != nil {
		t.Fatal(err)
	}
	if !a.projectDialogSignal().Peek() {
		t.Fatal("project section action did not open the project picker")
	}
}
func splitForProjectCreate(t *testing.T) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	a := pickerApp(t)
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession(firstID)
	tt.Frame()
	a.openSessionBeside(secondID)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves, want 2", len(leaves))
	}
	// The split focused its new leaf; focus the first leaf again so its
	// conversation is what the live layout shows while the store still holds
	// the tree the split saved.
	a.selectSession(firstID)
	if a.paneRegion().active != leaves[0].ID {
		t.Fatalf("focus stayed on %q, want %q", a.paneRegion().active, leaves[0].ID)
	}
	return a, tt, leaves
}

// Creating a project leaves the project being left the tree it showed: the
// active leaf keeps its conversation instead of the canvas the new-project
// navigation put there (section 9).
func TestCreatedProjectKeepsLeftProjectsActiveConversation(t *testing.T) {
	a, tt, leaves := splitForProjectCreate(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	if before := a.state.Settings.WorkspaceLayouts[projectID]; before.Active != string(leaves[1].ID) {
		t.Fatalf("fixture saved Active=%q, want the split's %q", before.Active, leaves[1].ID)
	}
	request := contracts.ProjectCreate{DeviceID: "local", Path: t.TempDir(), Name: "Created"}
	desktopExecute(t, a.service, contracts.CreateProject{ID: "create", ProjectCreate: &request})
	a.apply(desktopSnapshot(t, a.service, firstID, secondID))
	project := a.state.Projects[len(a.state.Projects)-1]
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	a.projectCommandFinished(contracts.CreateProject{ID: "create", ProjectCreate: &request}, nil)
	tt.Frame()
	if a.projectID != project.ID || a.sessionID != "" || a.route != "chat" {
		t.Fatalf("the created project did not open its canvas: project=%q session=%q route=%q", a.projectID, a.sessionID, a.route)
	}
	saved := a.state.Settings.WorkspaceLayouts[projectID]
	if saved.Active != string(leaves[0].ID) {
		t.Fatalf("the left project saved Active=%q, the live active leaf was %q", saved.Active, leaves[0].ID)
	}
	tree, layout, ok := decodePaneLayout(saved.Root)
	if !ok || len(worklayout.Leaves(tree)) != 2 {
		t.Fatalf("the left project saved tree %v, want its two leaves", tree)
	}
	if layout.sessions[leaves[0].ID] != firstID || layout.sessions[leaves[1].ID] != secondID {
		t.Fatalf("the left project saved conversations %v, want chat-0 and chat-1", layout.sessions)
	}
}

// Creating a project whose snapshot arrives inside an apply still saves the
// layout being left: the settings store cannot be written in the middle of the
// read-back, so the entry is held in paneSavePending and flushed once the
// apply returns, and the saved tree is the one the window left.
func TestCreatedProjectInsideApplyFlushesTheLeftLayout(t *testing.T) {
	a, tt, leaves := splitForProjectCreate(t)
	projectID := a.projectID
	firstID := a.state.Sessions[0].ID
	secondID := a.state.Sessions[1].ID
	liveRoot := encodePaneLayout(a.paneRegion().tree, a.paneLayout())
	liveActive := string(a.paneRegion().active)
	request := contracts.ProjectCreate{DeviceID: "local", Path: t.TempDir(), Name: "Created Apply"}
	desktopExecute(t, a.service, contracts.CreateProject{ID: "create", ProjectCreate: &request})
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	// The reply reaches the picker before the snapshot carrying the project's
	// ID: the request is remembered and nothing is selected yet.
	a.projectCommandFinished(contracts.CreateProject{ID: "create", ProjectCreate: &request}, nil)
	if a.newProject.created == nil || a.projectID != projectID {
		t.Fatalf("a reply without the project selected something early: created=%+v project=%q", a.newProject.created, a.projectID)
	}
	// The snapshot that carries the project arrives through apply.
	next := desktopSnapshot(t, a.service, firstID, secondID)
	project := next.Projects[len(next.Projects)-1]
	a.apply(next)
	tt.Frame()
	if a.projectID != project.ID || a.sessionID != "" {
		t.Fatalf("the applied snapshot did not open the created project's canvas: project=%q session=%q", a.projectID, a.sessionID)
	}
	if len(a.paneSavePending) != 0 {
		t.Fatalf("the apply left %d layout saves pending", len(a.paneSavePending))
	}
	saved, ok := a.state.Settings.WorkspaceLayouts[projectID]
	if !ok {
		t.Fatal("the apply dropped the left project's layout")
	}
	if saved.Active != liveActive {
		t.Fatalf("saved Active=%q, the live active leaf when leaving was %q", saved.Active, liveActive)
	}
	if !reflect.DeepEqual(saved.Root, liveRoot) {
		t.Fatalf("saved tree %+v differs from the live tree the window left %+v", saved.Root, liveRoot)
	}
	tree, layout, ok := decodePaneLayout(saved.Root)
	if !ok || len(worklayout.Leaves(tree)) != 2 {
		t.Fatalf("the apply saved tree %v, want the two leaves the window left", tree)
	}
	if layout.sessions[leaves[0].ID] != firstID || layout.sessions[leaves[1].ID] != secondID {
		t.Fatalf("the apply saved conversations %v, want chat-0 and chat-1", layout.sessions)
	}
}
