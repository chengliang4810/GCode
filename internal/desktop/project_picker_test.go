package desktop

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// fixtureSnapshotService keeps direct fixture edits authoritative for the
// scoped loads triggered by navigation. The production service remains the
// delegate for commands and shutdown.
type fixtureSnapshotService struct {
	contracts.Service
	snapshot contracts.Snapshot
}

func (s *fixtureSnapshotService) Snapshot(ctx context.Context, sessionIDs ...string) (contracts.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return contracts.Snapshot{}, err
	}
	return contracts.CloneSnapshot(contracts.SessionProjection(s.snapshot, sessionIDs)), nil
}

// Execute mirrors a completed settings save into the fixture snapshot, the
// read-back the real host would serve next, while the rest of the fixture
// stays static so direct edits remain authoritative for navigation loads.
func (s *fixtureSnapshotService) Execute(ctx context.Context, command contracts.Command) error {
	if err := s.Service.Execute(ctx, command); err != nil {
		return err
	}
	if command.Kind == "settings.update" && command.Settings != nil {
		s.snapshot.Settings = copySettings(*command.Settings)
		s.snapshot.Revision++
	}
	return nil
}

func stabilizeFixtureSnapshot(t *testing.T, app *App, sessionIDs ...string) {
	t.Helper()
	snapshot := contracts.CloneSnapshot(app.state)
	service := app.service
	if len(sessionIDs) > 0 {
		loaded, err := service.Snapshot(context.Background(), sessionIDs...)
		if err != nil {
			t.Fatal(err)
		}
		if snapshot.Messages == nil {
			snapshot.Messages = make(map[string][]contracts.Message)
		}
		for _, id := range sessionIDs {
			if _, present := snapshot.Messages[id]; present {
				continue
			}
			if messages, present := loaded.Messages[id]; present {
				snapshot.Messages[id] = messages
			}
		}
	}
	app.service = &fixtureSnapshotService{Service: service, snapshot: snapshot}
}

func TestComposerProjectHoverClearKeepsDraftAndRemovesTarget(t *testing.T) {
	a := testApp(t, "default")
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
	a.selectSession("chat-0")
	a.selectSession("")
	if a.projectID != "" || a.draft != "Keep the draft while clearing its project" {
		t.Fatal("session browsing restored the removed project or lost the draft")
	}
	recorder := &sideRecordingService{Service: a.service}
	a.service = recorder
	a.send(a.draft)
	for _, command := range recorder.commands {
		if command.Kind == "message.send" {
			if command.ProjectID != "" || command.Send.ProjectID != "" || command.Send.Branch != "" || command.Send.Checkout != nil {
				t.Fatalf("project-free draft sent a stale target: project=%q request=%+v", command.ProjectID, command.Send)
			}
			return
		}
	}
	t.Fatal("project-free draft did not send")
}

func TestCreatedProjectSelectsNewConversationWithoutChangingExistingSession(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			a := testApp(t, "default")
			session := a.state.Sessions[0]
			a.selectSession(session.ID)
			a.draft = "Keep existing conversation draft"
			request := contracts.ProjectCreate{DeviceID: "remote", Path: "/created", Name: "Created"}
			project := contracts.Project{ID: "created", DeviceID: request.DeviceID, Path: request.Path, Name: request.Name, Branch: "feature"}
			a.state.Projects = append(a.state.Projects, project)
			stabilizeFixtureSnapshot(t, a)
			a.newProject.submission, a.newProject.submissionID = &request, "create"
			a.projectDialogSignal().Set(true)
			var err error
			if fail {
				err = errors.New("creation failed")
			}
			a.projectCommandFinished(contracts.Command{Kind: "project.create", ID: "create", ProjectCreate: &request}, err)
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
	a := testApp(t, "default")
	request := contracts.ProjectCreate{DeviceID: "local", Name: "notes", Path: "C:/Users/uhgskdjr/notes"}
	project := contracts.Project{ID: "windows-host", DeviceID: request.DeviceID, Path: `C:\Users\uhgskdjr\notes`, Name: request.Name, Branch: "main"}
	a.state.Projects = append(a.state.Projects, project)
	stabilizeFixtureSnapshot(t, a)
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	a.projectCommandFinished(contracts.Command{Kind: "project.create", ID: "create", ProjectCreate: &request}, nil)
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
	a := testApp(t, "default")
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
	tt.Type("fieldnotes/")
	if !strings.HasSuffix(a.newProject.listing.Path, "/fieldnotes") {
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
	a := testApp(t, "default")
	a.openNewProject()
	tt := ui.NewTester(a.View, 900, 600)
	tt.Type("Build server")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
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
	tt.Type("/missing-virtual-folder")
	tt.Key(0, ui.KeyEnter)
	if a.newProject.error == "" || !a.projectDialogSignal().Peek() {
		t.Fatal("invalid typed path accepted")
	}
	a.projectBrowse("~/projects/fieldnotes")
	tt.Frame()
	if a.newProject.error != "" {
		t.Fatal(a.newProject.error)
	}
	if err := tt.Click("Add project"); err != nil {
		t.Fatal(err)
	}
	if !a.projectDialogSignal().Peek() || !strings.Contains(a.newProject.error, "already added") {
		t.Fatal("duplicate path did not stay in picker with error")
	}
}
func TestProjectPickerListsHostLocations(t *testing.T) {
	a := testApp(t, "default")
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
	// Every advertised location must be a row the picker can open, and the
	// backend must serve its listing.
	if len(rows) != len(a.newProject.locations.Locations) {
		t.Fatalf("row/location mismatch: %d rows, %d locations", len(rows), len(a.newProject.locations.Locations))
	}
	for _, row := range rows {
		if err := tt.Click("Project folder: " + row.title); err != nil {
			t.Fatalf("row %q: %v", row.key, err)
		}
		if a.newProject.step != 2 || a.newProject.error != "" || a.newProject.listing.Path == "" {
			t.Fatalf("opening %q: %+v", row.key, a.newProject)
		}
		a.projectPickerBack()
		if a.newProject.step != 1 {
			t.Fatalf("back from %q did not return to locations", row.key)
		}
	}
}
func TestProjectPickerLocationsComeFromTheService(t *testing.T) {
	a := testApp(t, "default")
	service := &locationRecordingService{Service: a.service, locations: contracts.DirectoryLocations{
		DeviceID: "local",
		Locations: []contracts.DirectoryLocation{
			{Name: "Home", Path: "~/projects", Kind: contracts.LocationHome},
			{Name: "E:", Path: "E:/", Kind: contracts.LocationVolume},
		},
	}}
	a.service = service
	a.openNewProject()
	tt := ui.NewTester(a.View, 900, 600)
	tt.Key(0, ui.KeyEnter)
	if service.requested != "local" {
		t.Fatalf("location query device: %q", service.requested)
	}
	if !tt.HasText("E:") {
		t.Fatal("offered drive is not drawn")
	}
	if err := tt.Click("Project folder: E:"); err != nil {
		t.Fatal(err)
	}
	if service.browsed != "E:/" {
		t.Fatalf("drive row did not browse its root: %q", service.browsed)
	}
}

// locationRecordingService answers the picker with fixed locations so the test
// proves the UI renders backend data instead of its own guess.
type locationRecordingService struct {
	contracts.Service
	locations contracts.DirectoryLocations
	requested string
	browsed   string
}

func (s *locationRecordingService) ListDirectoryLocations(_ context.Context, request contracts.DirectoryRequest) (contracts.DirectoryLocations, error) {
	s.requested = request.DeviceID
	return s.locations, nil
}

func (s *locationRecordingService) ListDirectories(_ context.Context, request contracts.DirectoryRequest) (contracts.DirectoryListing, error) {
	s.browsed = request.Path
	return contracts.DirectoryListing{DeviceID: request.DeviceID, Path: request.Path, Parent: "/", Home: "~/projects"}, nil
}

func TestNewProjectCreatesFolderInsideTheBrowsedFolder(t *testing.T) {
	a := testApp(t, "default")
	before := len(a.state.Projects)
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 2 || a.newProject.error != "" {
		t.Fatalf("folder step: %+v", a.newProject)
	}
	parent := a.newProject.listing.Path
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
	if project.Path != want || project.Name != "brand-new" || project.DeviceID != "local" {
		t.Fatalf("created project: %+v", project)
	}
}
func TestNewProjectFolderCreationKeepsThePickerOnRejection(t *testing.T) {
	a := testApp(t, "default")
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	if a.newProject.step != 2 || a.newProject.error != "" {
		t.Fatalf("folder step: %+v", a.newProject)
	}
	path := a.newProject.listing.Path
	a.newProject.folderForm = true
	a.newProject.folderName = "fieldnotes"
	a.createProjectFolder()
	tt.Frame()
	if a.newProject.error == "" || !a.projectDialogSignal().Peek() || a.newProject.listing.Path != path || a.newProject.folderName != "fieldnotes" {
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
func TestSidebarNewProjectAndOfflineProject(t *testing.T) {
	a := testApp(t, "default")
	tt := ui.NewTester(a.View, 1320, 1100)
	if !tt.HasText("Device offline") {
		t.Fatal("offline project state is missing")
	}
	if err := tt.Click("New project"); err != nil {
		t.Fatal(err)
	}
	if !a.projectDialogSignal().Peek() {
		t.Fatal("project section action did not open the project picker")
	}
}
func TestProjectPickerEvidence(t *testing.T) {
	a := testApp(t, "default")
	a.openNewProject()
	tt := ui.NewTester(a.View, 1320, 880)
	captureWorkbenchAudit(t, tt, "project-devices")
	tt.Key(0, ui.KeyEnter)
	captureWorkbenchAudit(t, tt, "project-locations")
	tt.Key(0, ui.KeyEnter)
	captureWorkbenchAudit(t, tt, "project-folders")
	tt.Type("fieldnotes/")
	captureWorkbenchAudit(t, tt, "project-nested-folders")
}

func TestExplorerAndOfflinePickerEvidence(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t, "default")
		a.selectSession("chat-0")
		a.files = true
		a.right = false
		a.state.Settings.Appearance.Mode = "light"
		if dark {
			a.state.Settings.Appearance.Mode = "dark"
		}
		a.refreshBackground()
		tt := ui.NewTester(a.View, 1320, 880)
		if err := tt.Click("Search files"); err != nil {
			t.Fatal(err)
		}
		tt.Type("layout")
		name := "light"
		if dark {
			name = "dark"
		}
		captureWorkbenchAudit(t, tt, "files-search-"+name)
		tt.Key(0, ui.KeyEscape)
		if err := tt.Click("New project"); err != nil {
			t.Fatal(err)
		}
		captureWorkbenchAudit(t, tt, "sidebar-add-project-"+name)
	}
	a := testApp(t, "default")
	a.openNewProject()
	tt := ui.NewTester(a.View, 900, 600)
	tt.Type("Build server")
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEnter)
	captureWorkbenchAudit(t, tt, "project-offline-error-900")
}

// splitFieldnotesForProjectCreate opens two conversation leaves in fieldnotes
// and focuses the first one again, so the live active leaf and the saved
// active leaf disagree the way a user's focus change leaves them.
func splitFieldnotesForProjectCreate(t *testing.T) (*App, *ui.Tester, []worklayout.Leaf) {
	t.Helper()
	a := testApp(t, "default")
	tt := ui.NewTester(a.View, 1600, 880)
	a.sidebar = false
	tt.Frame()
	a.selectSession("chat-0")
	tt.Frame()
	a.openSessionBeside("chat-1")
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	if len(leaves) != 2 {
		t.Fatalf("fixture opened %d leaves, want 2", len(leaves))
	}
	// The split focused its new leaf; focus the first leaf again so its
	// conversation is what the live layout shows while the store still holds
	// the tree the split saved.
	a.selectSession("chat-0")
	if a.paneRegion().active != leaves[0].ID {
		t.Fatalf("focus stayed on %q, want %q", a.paneRegion().active, leaves[0].ID)
	}
	return a, tt, leaves
}

// Creating a project leaves the project being left the tree it showed: the
// active leaf keeps its conversation instead of the canvas the new-project
// navigation put there (section 9).
func TestCreatedProjectKeepsLeftProjectsActiveConversation(t *testing.T) {
	a, tt, leaves := splitFieldnotesForProjectCreate(t)
	if before := a.state.Settings.WorkspaceLayouts["fieldnotes"]; before.Active != string(leaves[1].ID) {
		t.Fatalf("fixture saved Active=%q, want the split's %q", before.Active, leaves[1].ID)
	}
	request := contracts.ProjectCreate{DeviceID: "remote", Path: "/created-left-layout", Name: "Created"}
	project := contracts.Project{ID: "created-left", DeviceID: request.DeviceID, Path: request.Path, Name: request.Name, Branch: "feature"}
	a.state.Projects = append(a.state.Projects, project)
	stabilizeFixtureSnapshot(t, a)
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	a.projectCommandFinished(contracts.Command{Kind: "project.create", ID: "create", ProjectCreate: &request}, nil)
	tt.Frame()
	if a.projectID != project.ID || a.sessionID != "" || a.route != "chat" {
		t.Fatalf("the created project did not open its canvas: project=%q session=%q route=%q", a.projectID, a.sessionID, a.route)
	}
	saved := a.state.Settings.WorkspaceLayouts["fieldnotes"]
	if saved.Active != string(leaves[0].ID) {
		t.Fatalf("the left project saved Active=%q, the live active leaf was %q", saved.Active, leaves[0].ID)
	}
	tree, layout, ok := decodePaneLayout(saved.Root)
	if !ok || len(worklayout.Leaves(tree)) != 2 {
		t.Fatalf("the left project saved tree %v, want its two leaves", tree)
	}
	if layout.sessions[leaves[0].ID] != "chat-0" || layout.sessions[leaves[1].ID] != "chat-1" {
		t.Fatalf("the left project saved conversations %v, want chat-0 and chat-1", layout.sessions)
	}
}

// Creating a project whose snapshot arrives inside an apply still saves the
// layout being left: the settings store cannot be written in the middle of the
// read-back, so the entry is held in paneSavePending and flushed once the
// apply returns, and the saved tree is the one the window left.
func TestCreatedProjectInsideApplyFlushesTheLeftLayout(t *testing.T) {
	a, tt, leaves := splitFieldnotesForProjectCreate(t)
	liveRoot := encodePaneLayout(a.paneRegion().tree, a.paneLayout())
	liveActive := string(a.paneRegion().active)
	request := contracts.ProjectCreate{DeviceID: "remote", Path: "/created-apply-layout", Name: "Created Apply"}
	project := contracts.Project{ID: "created-apply", DeviceID: request.DeviceID, Path: request.Path, Name: request.Name, Branch: "feature"}
	a.newProject.submission, a.newProject.submissionID = &request, "create"
	a.projectDialogSignal().Set(true)
	// The reply reaches the picker before the snapshot carrying the project's
	// ID: the request is remembered and nothing is selected yet.
	a.projectCommandFinished(contracts.Command{Kind: "project.create", ID: "create", ProjectCreate: &request}, nil)
	if a.newProject.created == nil || a.projectID != "fieldnotes" {
		t.Fatalf("a reply without the project selected something early: created=%+v project=%q", a.newProject.created, a.projectID)
	}
	// The snapshot that carries the project arrives through apply.
	next := contracts.CloneSnapshot(a.state)
	next.Projects = append(next.Projects, project)
	next.Revision++
	a.apply(next)
	tt.Frame()
	if a.projectID != project.ID || a.sessionID != "" {
		t.Fatalf("the applied snapshot did not open the created project's canvas: project=%q session=%q", a.projectID, a.sessionID)
	}
	if len(a.paneSavePending) != 0 {
		t.Fatalf("the apply left %d layout saves pending", len(a.paneSavePending))
	}
	saved, ok := a.state.Settings.WorkspaceLayouts["fieldnotes"]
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
	if layout.sessions[leaves[0].ID] != "chat-0" || layout.sessions[leaves[1].ID] != "chat-1" {
		t.Fatalf("the apply saved conversations %v, want chat-0 and chat-1", layout.sessions)
	}
}
