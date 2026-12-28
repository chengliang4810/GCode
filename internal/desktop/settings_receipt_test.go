package desktop

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"github.com/egoist/mygo/ui"
)

func TestSettingsRemoteReceiptSurvivesLostSnapshot(t *testing.T) {
	app, core := settingsTestApp(t)
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "settings editor")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	var failRead atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/snapshot" && failRead.Swap(false) {
			http.Error(w, "snapshot unavailable", http.StatusServiceUnavailable)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client, err := remote.NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	app.service = client
	defer func() { app.service = core }()

	project := t.TempDir()
	dir := filepath.Join(project, ".gcode", "agents")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "reviewer.md"), []byte("---\nname: reviewer\ndescription: Check\n---\nREVIEW"), 0600); err != nil {
		t.Fatal(err)
	}
	app.dispatch(contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}})
	app.projectID = app.state.Projects[0].ID
	app.requestFileSubagents()
	if len(app.state.UserResources.FileAgents) != 1 {
		t.Fatalf("expected project reviewer: %v", app.fileSubagentsUI.loadErr)
	}
	file := app.state.UserResources.FileAgents[0]
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.subagentSettings()
	}, 1200, 1000)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %s: %v", label, err)
		}
		tt.Frame()
		tt.Advance(300 * time.Millisecond)
	}
	click("Edit model " + file.Name)
	click("Subagent model")
	click("Choose Inherit conversation model")
	base := app.state.Settings.Revision
	failRead.Store(true)
	click("Save")
	saved := desktopSnapshot(t, core).Settings
	if failRead.Load() || app.fileSubagentsUI.visible.Peek() || saved.Revision != base+1 ||
		contracts.FileSubagentOverrideIndex(saved.Subagents, file) < 0 {
		t.Fatalf("expected successful write followed by snapshot 503: revision=%d error=%q", saved.Revision, app.fileSubagentsUI.error)
	}
	if app.state.Settings.Revision != saved.Revision || contracts.FileSubagentOverrideIndex(app.state.Settings.Subagents, file) < 0 {
		t.Error("the confirmed reviewer is missing from the next editable settings")
	}
	click("Edit model " + file.Name)
	if app.fileSubagentsUI.modelID != contracts.SubagentInheritModel {
		t.Error("reopening the editor read the obsolete file model instead of the confirmed override")
	}
	captureFrostEvidence(t, tt, "reviewer-after-503")
	click("Cancel")
	failRead.Store(true)
	click("Enable Explore")
	after := desktopSnapshot(t, core).Settings
	if failRead.Load() || after.Revision != base+2 || !slices.ContainsFunc(after.Subagents, func(p contracts.SubagentProfile) bool {
		return p.ID == "Explore" && p.Disabled
	}) {
		t.Fatalf("second save did not reach the host: %d, %s", after.Revision, app.errorText)
	}
	if i := contracts.FileSubagentOverrideIndex(after.Subagents, file); i < 0 || !after.Subagents[i].ModelSet ||
		after.Subagents[i].Source != file.Source || after.Subagents[i].Model != nil {
		t.Fatalf("the next save erased the committed reviewer, profiles %d -> %d", len(saved.Subagents), len(after.Subagents))
	}
	app.state.Settings.FilesWidth++
	app.saveSettings()
	final := desktopSnapshot(t, client).Settings
	if final.Revision != base+3 || !slices.ContainsFunc(final.Subagents, func(p contracts.SubagentProfile) bool {
		return p.ID == "Explore" && p.Disabled
	}) || contracts.FileSubagentOverrideIndex(final.Subagents, file) < 0 {
		t.Fatalf("new save lost a confirmed setting after recovery: revision=%d", final.Revision)
	}
	final.FilesWidth += 20
	desktopExecute(t, core, contracts.UpdateSettings{Settings: &final})
	failRead.Store(true)
	app.state.Settings.MenuBar = !final.MenuBar
	app.saveSettings()
	if failRead.Load() || app.errorText == "" || app.state.Settings.FilesWidth != final.FilesWidth ||
		app.state.Settings.MenuBar != final.MenuBar || app.state.Settings.Revision != final.Revision+1 {
		t.Error("remote conflict with failed readback did not adopt the host's current settings")
	}
}

func TestFileSubagentManualRefreshKeepsScope(t *testing.T) {
	app, core := settingsTestApp(t)
	root := t.TempDir()
	dir := filepath.Join(root, ".gcode", "agents")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	write := func(detail string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "reviewer.md"), []byte("---\nname: reviewer\ndescription: "+detail+"\n---\nREVIEW"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("Before")
	app.dispatch(contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: root}})
	projectID := app.state.Projects[0].ID
	app.dispatch(contracts.CreateSession{ProjectID: projectID, Name: "Review"})
	sessionID := app.state.Sessions[0].ID
	app.projectID, app.sessionID = projectID, sessionID
	app.requestFileSubagents()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.subagentSettings()
	}, 1100, 950)
	if len(app.state.UserResources.FileAgents) != 1 || app.state.UserResources.FileAgents[0].Description != "Before" {
		t.Fatal("missing initial project file")
	}
	holdDesktopJobs(t, app)
	for _, scope := range []struct{ session, description string }{{sessionID, "From session"}, {"", "From project"}} {
		app.sessionID = scope.session
		write(scope.description)
		if err := tt.Click("Refresh"); err != nil {
			t.Fatal(err)
		}
		requests := queuedOperations[contracts.RefreshResources](app)
		if len(requests) != 1 || requests[0].ProjectID != projectID || requests[0].SessionID != scope.session ||
			requests[0].Action != contracts.ListFileAgents {
			t.Errorf("manual refresh lost the current scope: %+v", requests)
		}
		flushDesktopJobs(t, app)
		tt.Frame()
		files := desktopSnapshot(t, core).UserResources.FileAgents
		if len(files) != 1 || files[0].Description != scope.description || files[0].Source != contracts.SubagentProfileSourceProject ||
			len(app.state.UserResources.FileAgents) != 1 || app.state.UserResources.FileAgents[0].Description != scope.description {
			t.Errorf("manual refresh did not reread the project reviewer: %+v", files)
		}
		if _, present := tt.Find("Edit model reviewer"); !present {
			t.Error("project reviewer disappeared from the refreshed list")
		}
	}
	captureFrostEvidence(t, tt, "reviewer-after-refresh")
}

func TestSettingsReceiptsKeepQueuedChangesAndRejectStaleWrites(t *testing.T) {
	app, core := settingsTestApp(t)
	holdDesktopJobs(t, app)
	base := copySettings(app.state.Settings)
	app.state.Settings.FilesWidth++
	app.saveSettings()
	app.state.Settings.SidebarWidth++
	app.saveSettings()
	first, second := <-app.jobs, <-app.jobs
	older, err, _ := app.runJob(first)
	if err != nil {
		t.Fatal(err)
	}
	if _, err, _ := app.runJob(second); err != nil {
		t.Fatal(err)
	}
	app.finishDispatchedCommand(first, nil)
	app.finishDispatchedCommand(second, nil)
	app.apply(older)
	if got := app.state.Settings; got.Revision != base.Revision+2 || got.SidebarWidth != base.SidebarWidth+1 || got.FilesWidth != base.FilesWidth+1 {
		t.Errorf("older projection replaced newer receipts: revision %d, widths %v / %v", got.Revision, got.FilesWidth, got.SidebarWidth)
	}
	base.MenuBar = !base.MenuBar
	app.dispatch(contracts.UpdateSettings{Settings: &base})
	stale := <-app.jobs
	_, err, _ = app.runJob(stale)
	if !errors.Is(err, contracts.ErrSettingsChanged) {
		t.Errorf("an unrelated stale draft followed a completed save: %v", err)
	}
	app.finishDispatchedCommand(stale, err)
	if got := desktopSnapshot(t, core).Settings; got.Revision != base.Revision+2 || got.FilesWidth != base.FilesWidth+1 {
		t.Fatal("stale draft overwrote the confirmed host settings")
	}
}

func TestSettingsReceiptsRespectNewerSubscription(t *testing.T) {
	app, core := settingsTestApp(t)
	holdDesktopJobs(t, app)
	app.state.Settings.MenuBar = !app.state.Settings.MenuBar
	app.saveSettings()
	first := <-app.jobs
	saved, err, readErr := app.runJob(first)
	if err != nil || readErr != nil {
		t.Fatalf("save: %v, readback: %v", err, readErr)
	}
	external := saved.Settings
	external.FilesWidth += 15
	desktopExecute(t, core, contracts.UpdateSettings{Settings: &external})
	newer := desktopSnapshot(t, core)
	app.applyEvent(contracts.Event{Kind: contracts.EventSettingsChanged, Snapshot: &newer})
	app.finishDispatchedCommand(first, nil)
	if got := app.state.Settings; got.Revision != newer.Settings.Revision || got.FilesWidth != external.FilesWidth || got.MenuBar != external.MenuBar {
		t.Fatalf("late receipt superseded a newer subscription: %d, %v", got.Revision, got.FilesWidth)
	}
}

func TestSettingsReceiptsRejectUnconfirmedPredecessor(t *testing.T) {
	app, core := settingsTestApp(t)
	holdDesktopJobs(t, app)
	initial := app.state.Settings
	app.state.Settings.MenuBar = !initial.MenuBar
	app.state.Settings.General.SubagentConcurrency = -1
	app.saveSettings()
	app.state.Settings.General.SubagentConcurrency = initial.General.SubagentConcurrency
	app.state.Settings.FilesWidth++
	app.saveSettings()
	first, next := <-app.jobs, <-app.jobs
	if _, err, _ := app.runJob(first); err == nil {
		t.Fatal("invalid settings unexpectedly accepted")
	} else {
		app.finishDispatchedCommand(first, err)
	}
	_, err, _ := app.runJob(next)
	app.finishDispatchedCommand(next, err)
	if !errors.Is(err, contracts.ErrSettingsChanged) || desktopSnapshot(t, core).Settings.Revision != initial.Revision ||
		app.pendingSettings != nil || app.state.Settings.MenuBar != initial.MenuBar {
		t.Fatalf("a dependent edit resubmitted a rejected change: %v", err)
	}
}

func TestSettingsReceiptsQueueFullRestoresPreviousRedactedDraft(t *testing.T) {
	app, core := settingsTestApp(t)
	app.jobs = make(chan appJob, 1)
	defer func() { app.jobs = nil }()
	initial := app.state.Settings
	app.state.Settings.Hooks = []contracts.HookRule{{
		ID: "review", Type: "http", Event: contracts.HookPreToolUse, URL: "https://example.test",
		Headers: map[string]string{"Authorization": "sensitive"},
	}}
	app.saveSettings()
	app.state.Settings.FilesWidth++
	app.saveSettings()
	if app.errorText == "" || app.pendingSettings == nil || app.state.Settings.FilesWidth != initial.FilesWidth {
		t.Fatal("queue rejection discarded the previous draft or kept the rejected edit")
	}
	job := <-app.jobs
	if _, err, _ := app.runJob(job); err != nil {
		t.Fatal(err)
	}
	app.finishDispatchedCommand(job, nil)
	for _, settings := range []contracts.Settings{app.state.Settings, app.authoritativeSettings, desktopSnapshot(t, core).Settings} {
		if settings.Revision != initial.Revision+1 || len(settings.Hooks) != 1 || !settings.Hooks[0].HasHeaders ||
			len(settings.Hooks[0].Headers) != 0 || settings.FilesWidth != initial.FilesWidth {
			t.Fatal("confirmed settings lost a hook, exposed headers or retained the rejected edit")
		}
	}
}
