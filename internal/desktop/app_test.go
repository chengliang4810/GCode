package desktop

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/modelcatalog"
	"gcode/internal/storage"
	"gcode/internal/workspace"
	"github.com/egoist/mygo/ui"
)

func desktopCore(t testing.TB) *host.Host {
	t.Helper()
	return desktopCoreWithCatalog(t, nil)
}

func desktopCoreWithCatalog(t testing.TB, catalog *modelcatalog.Cache) *host.Host {
	t.Helper()
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := host.Open(host.Options{Storage: store, Catalog: catalog})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core
}

func desktopSnapshot(t testing.TB, core contracts.Service, sessions ...string) contracts.Snapshot {
	t.Helper()
	snapshot, err := core.Snapshot(t.Context(), sessions...)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func desktopExecute(t testing.TB, core contracts.Service, command contracts.Operation) {
	t.Helper()
	if err := command.Apply(t.Context(), core); err != nil {
		t.Fatalf("%T: %v", command, err)
	}
}

func awaitDesktopSnapshot(t testing.TB, core contracts.Service, sessionID string, ready func(contracts.Snapshot) bool) contracts.Snapshot {
	t.Helper()
	return awaitDesktopSnapshotWithin(t, core, sessionID, 10*time.Second, ready)
}

func awaitDesktopSnapshotWithin(t testing.TB, core contracts.Service, sessionID string, timeout time.Duration, ready func(contracts.Snapshot) bool) contracts.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	events, err := core.Subscribe(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	for {
		snapshot := desktopSnapshot(t, core, sessionID)
		if ready(snapshot) {
			return snapshot
		}
		select {
		case <-ctx.Done():
			t.Fatalf("did not receive the expected state, sessions=%+v: %v", snapshot.Sessions, ctx.Err())
		case _, ok := <-events:
			if !ok {
				t.Fatal("subscription closed before the expected state")
			}
		}
	}
}

func completeChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Received.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
}

func testApp(t testing.TB) *App {
	t.Helper()
	return projectApp(t, t.TempDir(), completeChat)
}

func createDesktopProject(t testing.TB, core contracts.Service, dir, name string) string {
	t.Helper()
	path, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: path, Name: name}})
	var id string
	awaitDesktopSnapshotWithin(t, core, "", workspace.ProjectScanTimeout, func(s contracts.Snapshot) bool {
		for _, project := range s.Projects {
			if project.Path != path {
				continue
			}
			if project.FilesState == contracts.LoadError {
				t.Fatalf("initial scan of %q failed: %s", path, project.FilesError)
			}
			id = project.ID
			return project.FilesState == contracts.LoadReady
		}
		return false
	})
	return id
}

func projectCore(t testing.TB, path string, respond http.HandlerFunc) *host.Host {
	t.Helper()
	server := httptest.NewServer(respond)
	t.Cleanup(server.Close)
	core := desktopCore(t)
	settings := desktopSnapshot(t, core).Settings
	settings.General.Language = "en"
	settings.General.ThreadNamingModel = "first-message"
	settings.Appearance.Mode = "dark"
	desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
	config := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: server.URL, Models: []model.Model{{ID: "assistant", ReasoningLevels: []string{"low", "medium", "high", "max"}}}}
	desktopExecute(t, core, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}})
	projectID := createDesktopProject(t, core, path, "Project")
	for _, title := range []string{"Second conversation", "First conversation"} {
		desktopExecute(t, core, contracts.CreateSession{ProjectID: projectID, Name: title})
	}
	return core
}

func projectApp(t testing.TB, path string, respond http.HandlerFunc) *App {
	t.Helper()
	app, err := New(projectCore(t, path, respond))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	app.ensureComposerFooterRefs(false)
	return app
}

func openTestWindow(t *testing.T, core *host.Host) *App {
	t.Helper()
	app, err := NewWithOptions(core, Options{KeepServiceOpen: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	return app
}

func openProjectFiles(t *testing.T, files map[string]string) *App {
	t.Helper()
	dir := t.TempDir()
	for name, contents := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := projectApp(t, dir, completeChat)
	for _, file := range a.state.Files {
		if file.Kind == "file" {
			desktopExecute(t, a.service, contracts.ChangeFile{Action: contracts.FileOpen, ID: file.ID})
		}
	}
	a.apply(desktopSnapshot(t, a.service))
	return a
}

func fileProjectApp(t *testing.T) *App {
	t.Helper()
	return openProjectFiles(t, map[string]string{
		"go.mod":             "module project\\n",
		"README.md":          "# Project\\n",
		"internal/layout.go": "package layout\\nconst SidebarWidth = 240\\n",
		"internal/theme.go":  "package theme\\n",
		"resources/icon.txt": "content",
		"cmd/app/main.go":    "package main\\nfunc main() {}\\n",
	})
}

func addDesktopTerminal(t *testing.T, a *App) string {
	t.Helper()
	desktopExecute(t, a.service, contracts.CreateTerminal{ProjectID: a.projectID, SessionID: a.state.Sessions[0].ID})
	next := desktopSnapshot(t, a.service, a.state.Sessions[0].ID)
	if len(next.Terminals) != 1 {
		t.Fatalf("terminals = %+v", next.Terminals)
	}
	a.apply(next)
	return next.Terminals[0].ID
}

func sendDesktopMessage(t *testing.T, a *App, id, text string) contracts.Snapshot {
	t.Helper()
	desktopExecute(t, a.service, contracts.SendMessage{SessionID: id, Text: text})
	snapshot := awaitDesktopSnapshot(t, a.service, id, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == id {
				return session.Status == contracts.Idle || session.Status == contracts.Errored
			}
		}
		return false
	})
	for _, session := range snapshot.Sessions {
		if session.ID == id && session.LastOutcome != "completed" {
			t.Fatalf("message failed: %s", session.LastOutcome)
		}
	}
	a.apply(snapshot)
	return snapshot
}

func historyApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t)
	first, second := a.state.Sessions[0].ID, a.state.Sessions[1].ID
	for _, id := range []string{second, first} {
		// Three turns exceed the settled split viewport even with collapsed prompts.
		for n := range 3 {
			sendDesktopMessage(t, a, id, fmt.Sprintf("Message %d %s", n, strings.Repeat("A line in the conversation.\n", 22)))
		}
	}
	a.apply(desktopSnapshot(t, a.service, first, second))
	return a
}

func addDesktopProject(t *testing.T, a *App) string {
	t.Helper()
	projectID := createDesktopProject(t, a.service, t.TempDir(), "Second project")
	a.apply(desktopSnapshot(t, a.service, a.sessionScopeIDs()...))
	return projectID
}

func addDesktopSession(t *testing.T, a *App, projectID, name string) string {
	t.Helper()
	desktopExecute(t, a.service, contracts.CreateSession{ProjectID: projectID, Name: name})
	snapshot := desktopSnapshot(t, a.service, a.sessionScopeIDs()...)
	a.apply(snapshot)
	return snapshot.Sessions[0].ID
}

func TestHomeAndNewSession(t *testing.T) {
	a := testApp(t)
	initialSessions := len(a.state.Sessions)
	tt := ui.NewTester(a.View, 1320, 880)
	if _, ok := tt.Find("Message"); !ok {
		t.Fatal("composer missing")
	}
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	tt.Compose("你好", 2)
	tt.Key(0, ui.KeyEnter)
	if len(a.state.Sessions) != initialSessions {
		t.Fatal("IME composition changed session")
	}
	tt.Compose("", 0)
	tt.Type("Build a settings page")
	tt.Key(0, ui.KeyEnter)
	if a.sessionID == "" {
		t.Fatalf("send did not select new session: %s", a.errorText)
	}
	messages := a.state.Messages[a.sessionID]
	found := false
	for _, m := range messages {
		if m.Role == "user" {
			for _, b := range m.Blocks {
				if strings.Contains(b.Text, "Build a settings page") {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("typed message did not reach backend")
	}
}
func TestNavigationPreservesDraftAndStaleSnapshots(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.draft = "first draft"
	a.selectSession(a.state.Sessions[1].ID)
	a.draft = "second draft"
	a.selectSession(firstID)
	if a.draft != "first draft" {
		t.Fatal("draft lost")
	}
	old := a.state
	pin := true
	a.dispatch(contracts.UpdateSession{ID: firstID, Pinned: &pin})
	revision := a.state.Revision
	a.apply(old)
	if a.state.Revision != revision {
		t.Fatal("stale snapshot replaced current state")
	}
	a.navigate("settings/Appearance")
	if a.route != "settings" || a.section != "Appearance" {
		t.Fatal("route failed")
	}
	a.back(-1)
	if a.route != "chat" {
		t.Fatal("back failed")
	}
}
func TestComposerAndPanelAtSizes(t *testing.T) {
	for _, size := range [][2]int{{900, 600}, {1320, 880}, {1600, 1000}} {
		a := testApp(t)
		a.selectSession(a.state.Sessions[0].ID)
		a.right = true
		a.workspace.OpenSurface("changes")
		tt := ui.NewTester(a.View, float32(size[0]), float32(size[1]))
		box, ok := tt.Find("Message")
		if !ok {
			t.Fatal("composer missing")
		}
		if box.X < 0 || box.Y < 0 || box.X+box.W > float32(size[0])+1 || box.Y+box.H > float32(size[1])+1 {
			t.Fatalf("composer outside %v: %+v", size, box)
		}
	}
}

// nearRect allows subpixel floating point rounding while catching pixel shifts.
func nearRect(a, b ui.Rect) bool {
	return math.Abs(float64(a.X-b.X)) <= .001 && math.Abs(float64(a.Y-b.Y)) <= .001 &&
		math.Abs(float64(a.W-b.W)) <= .001 && math.Abs(float64(a.H-b.H)) <= .001
}

func queuedOperations[T contracts.Operation](app *App) []T {
	var operations []T
	for range len(app.jobs) {
		job := <-app.jobs
		if op, ok := job.Operation.(T); ok {
			operations = append(operations, op)
		}
		app.jobs <- job
	}
	return operations
}
func finishQueued[T contracts.Operation](t *testing.T, app *App, err error) T {
	t.Helper()
	for range len(app.jobs) {
		job := <-app.jobs
		if op, ok := job.Operation.(T); ok {
			app.finishDispatchedCommand(job, err)
			return op
		}
		app.jobs <- job
	}
	var empty T
	t.Fatalf("missing queued operation %T", empty)
	return empty
}

func flushDesktopJobs(t *testing.T, a *App) {
	t.Helper()
	for range len(a.jobs) {
		job := <-a.jobs
		state, err, readErr := a.runJob(job)
		a.finishDispatchedCommand(job, err)
		if err != nil || readErr != nil {
			t.Fatalf("%T: %v, snapshot: %v", job.Operation, err, readErr)
		}
		if a.sessionGenerationCurrent(job.generation, job.scope) {
			a.apply(state)
			a.creationCommandApplied(job.Operation, err)
		}
	}
}
