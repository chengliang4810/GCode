package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func projectSnapshot(t *testing.T, backend *host.Host) contracts.Snapshot {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	events, err := backend.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for {
		snapshot, err := backend.Snapshot(ctx)
		if err != nil {
			t.Fatal(err)
		}
		project := snapshot.Projects[0]
		switch project.FilesState {
		case contracts.LoadReady:
			return snapshot
		case contracts.LoadError:
			t.Fatal(project.FilesError)
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case _, ok := <-events:
			if !ok {
				t.Fatal("project subscription closed before scan completed")
			}
		}
	}
}

func testWorkspace(t *testing.T) (*State, *host.Host, contracts.Snapshot) {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	project := t.TempDir()
	for name, contents := range map[string]string{
		"README.md":          "# Notes\n",
		"internal/layout.go": "package layout\nconst SidebarWidth = 240\n",
		"internal/theme.go":  "package theme\n",
		"cmd/app/main.go":    "package main\nfunc main() {}\n",
	} {
		path := filepath.Join(project, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	execute := func(cmd contracts.Operation) {
		t.Helper()
		if err := cmd.Apply(t.Context(), core); err != nil {
			t.Fatal(err)
		}
	}
	execute(contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: project}})
	snapshot := projectSnapshot(t, core)
	projectID := snapshot.Projects[0].ID
	snapshot.Settings.General.Language = "en"
	snapshot.Settings.Appearance.Mode = "dark"
	execute(contracts.UpdateSettings{Settings: &snapshot.Settings})
	execute(contracts.CreateSession{ProjectID: projectID, Name: "Open files"})
	for _, f := range snapshot.Files {
		if f.Kind == "file" {
			execute(contracts.ChangeFile{Action: contracts.FileOpen, ID: f.ID})
		}
	}
	snapshot = projectSnapshot(t, core)
	slices.SortStableFunc(snapshot.Files, func(a, b contracts.File) int {
		return strings.Compare(strings.ToLower(a.Path), strings.ToLower(b.Path))
	})
	snapshot.Projects[0].GitDetected = true
	snapshot.Changes = []contracts.Change{
		{ID: "change-layout", ProjectID: projectID, Path: "internal/layout.go", OldContent: "width = 240", NewContent: "width = 260"},
		{ID: "change-readme", ProjectID: projectID, Path: "README.md", OldContent: "# Notes", NewContent: "# Project"},
		{ID: "change-theme", ProjectID: projectID, Path: "internal/theme.go", NewContent: "package theme"},
	}
	state := New(nil, core)
	state.Update(snapshot)
	t.Cleanup(func() { _ = state.Close() })
	return state, core, snapshot
}

func TestFileSaveAndUnsavedClose(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	f := snapshot.Files[0]
	for _, candidate := range snapshot.Files {
		if candidate.Kind != "directory" && candidate.Kind != "image" && !candidate.ReadOnly {
			f = candidate
			break
		}
	}
	s.OpenFile(f.ID)
	s.OpenFile(f.ID)
	if s.TabCount() != 1 {
		t.Fatalf("duplicate document tabs: %d", s.TabCount())
	}
	d := s.documents[f.ID]
	if d == nil {
		t.Fatal("file did not open")
	}
	d.editor.Buffer.Set("package main\n\n// saved edit\n")
	s.CloseActive()
	if s.pendingClose.Peek() != f.ID || s.TabCount() != 1 {
		t.Fatal("unsaved document closed without confirmation")
	}
	s.pendingClose.Set("")
	d.closeAfterSave = true
	s.save(f.ID)
	if s.TabCount() != 0 {
		t.Fatal("saved document was not closed after acknowledgement")
	}
	current, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range current.Files {
		if candidate.ID == f.ID && candidate.Content != "package main\n\n// saved edit\n" {
			t.Fatalf("save lost edit: %q", candidate.Content)
		}
	}
}

func TestUnsavedCloseKeepsKeyboardControlsReachableInNarrowWindow(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := contracts.File{
		ID: "notes", Path: "notes.go", Name: strings.Repeat("long-file-name-", 5) + "notes.go",
		Kind: "file", Loaded: true, Content: "// Original\n",
	}
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	s.OpenFile(file.ID)
	d := s.documents[file.ID]
	d.editor.Buffer.Set("// Unsaved draft\n")
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme := s.palette().UI()
		theme.FontSize = 20
		c.SetTheme(theme)
		s.View()
	}, 300, 600)
	for _, key := range []ui.Key{ui.KeyEscape, ui.KeyEnter} {
		s.CloseActive()
		tt.Frame()
		for _, label := range []string{"Cancel", "Don't save", "Save"} {
			button, ok := tt.AccessByRole(ui.RoleButton, label)
			if !ok || button.Bounds.W <= 0 || button.Bounds.X < 0 || button.Bounds.X+button.Bounds.W > 300 {
				t.Fatalf("%q is not reachable within the confirmation: %+v", label, button)
			}
		}
		if !tt.Focused("Cancel") {
			t.Fatal("closing an unsaved file did not focus Cancel")
		}
		tt.Key(0, key)
		if s.pendingClose.Peek() != "" || s.TabCount() != 1 || d.editor.Buffer.String() != "// Unsaved draft\n" {
			t.Fatalf("%v did not return to the original draft", key)
		}
	}
}

func TestConflictPreservesLocalBuffer(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	var file contracts.File
	for _, f := range snapshot.Files {
		if f.Kind != "directory" && f.Kind != "image" && !f.ReadOnly {
			file = f
			break
		}
	}
	s.OpenFile(file.ID)
	d := s.documents[file.ID]
	d.editor.Buffer.Set("local edit")
	if err := backend.ChangeFile(context.Background(), contracts.ChangeFile{Action: contracts.FileSave, ID: file.ID, Text: "remote edit", Version: file.Version}); err != nil {
		t.Fatal(err)
	}
	current, err := backend.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s.Update(current)
	if d.conflict == nil || d.editor.Buffer.String() != "local edit" {
		t.Fatal("server update destroyed unsaved local content")
	}
	s.save(file.ID)
	if d.saveError == "" || s.Error != "" {
		t.Fatal("stale version was accepted")
	}
}

func TestConflictReloadRequiresConfirmationAndUsesLatestVersion(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := contracts.File{
		ID: "incident", Kind: "file", Path: "incident.go", Name: "incident.go",
		Content: "// Baseline version\n", Version: 1, Loaded: true,
	}
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	s.OpenFile(file.ID)
	d := s.documents[file.ID]
	draft := "// Work in progress: investigate reconnects\n"
	d.editor.Buffer.Set(draft)
	file.Content, file.Version = "// Another editor updated this file\n", 2
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme := s.palette().UI()
		theme.FontSize = 20
		c.SetTheme(theme)
		s.View()
	}, 360, 600)
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	assertDraft := func() {
		t.Helper()
		if !d.editor.Buffer.Modified() || d.editor.Buffer.String() != draft {
			t.Fatal("reload confirmation discarded the draft")
		}
	}
	click("Reload…")
	assertDraft()
	if !tt.HasText("Reload file?") {
		t.Fatal("the reload confirmation did not open")
	}
	for _, key := range []ui.Key{ui.KeyEnter, ui.KeyEscape} {
		tt.Key(0, key)
		assertDraft()
		if tt.HasText("Reload file?") {
			t.Fatalf("the reload confirmation stayed open after %v", key)
		}
		click("Reload…")
	}
	file.Content, file.Version = "// A newer version arrived\n", 3
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	tt.Frame()
	click("Discard and reload")
	if d.conflict != nil || d.editor.Buffer.Modified() || d.file.Version != file.Version || d.editor.Buffer.String() != file.Content {
		t.Fatalf("reloaded version %d with content %q", d.file.Version, d.editor.Buffer.String())
	}
}

func TestFileSaveFailureCanReadTheCurrentVersionWithoutLosingDraft(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	file := contracts.File{ID: "notes", Path: "notes.txt", Name: "notes.txt", Content: "original", Kind: "file", Loaded: true, Version: 1}
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	s.OpenFile(file.ID)
	d := s.documents[file.ID]
	d.editor.Buffer.Set("unsaved changes")
	var finishRead func(error) bool
	s.Dispatch = func(operation contracts.Operation, finished func(error) bool) {
		cmd := operation.(contracts.ChangeFile)
		if cmd.ID != file.ID {
			t.Fatalf("command targeted a different file: %+v", cmd)
		}
		switch cmd.Action {
		case contracts.FileSave:
			finished(errors.New("version changed on disk"))
		case contracts.FileOpen:
			finishRead = finished
		default:
			t.Fatalf("unexpected file action: %d", cmd.Action)
		}
	}
	tt := ui.NewTester(s.View, 360, 600)
	s.save(file.ID)
	tt.Frame()
	if d.saveError != "version changed on disk" || s.Error != "" {
		t.Fatal("save failure was not kept in the editor")
	}
	if err := tt.Click("Read current file"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Reading file…") || !d.checkingFile || finishRead == nil {
		t.Fatal("the read request was not shown in the editor")
	}
	finishRead(errors.New("the file is temporarily unavailable"))
	tt.Frame()
	if d.checkingFile || !tt.HasText("the file is temporarily unavailable") {
		t.Fatal("read failure did not restore the retry action")
	}
	if err := tt.Click("Read current file"); err != nil {
		t.Fatal(err)
	}
	finishRead(nil)
	file.Content, file.Version = "latest version on disk", 2
	snapshot.Files = []contracts.File{file}
	s.Update(snapshot)
	tt.Frame()
	if d.editor.Buffer.String() != "unsaved changes" || !d.editor.Buffer.Modified() || !tt.HasText("Reload…") || d.saveError != "" {
		t.Fatal("reading the current file did not preserve the draft and expose reload")
	}
}

func TestNativeSurfacesRenderHeadlessly(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	for _, kind := range []string{"files", "changes", "history"} {
		t.Run(kind, func(t *testing.T) {
			s.OpenSurface(kind)
			tt := ui.NewTester(s.View, 720, 560)
			tt.Frame()
			if len(tt.Texts()) == 0 {
				t.Fatal("empty native surface")
			}
			s.CloseActive()
			tt.Frame()
		})
	}
	if len(snapshot.Changes) > 0 {
		change := snapshot.Changes[0]
		s.OpenChange(change.ID)
		tt := ui.NewTester(s.View, 720, 560)
		tt.Frame()
		s.CloseActive()
	}
}

func TestNormalizeURL(t *testing.T) {
	for _, tt := range []struct {
		input, want string
		valid       bool
	}{
		{"go.dev", "https://go.dev", true},
		{"example.test/a?next=https://other.test/", "https://example.test/a?next=https://other.test/", true},
		{"example.test#https://other.test/a%20b", "https://example.test#https://other.test/a%20b", true},
		{"localhost:3333?return=https://example.test/#http://a/", "http://localhost:3333?return=https://example.test/#http://a/", true},
		{"[::1]:3333/#http://example.test/", "http://[::1]:3333/#http://example.test/", true},
		{"HTTP://example.test/?q=https://elsewhere/", "HTTP://example.test/?q=https://elsewhere/", true},
		{"https://localhost:3333/#http://example.test/", "https://localhost:3333/#http://example.test/", true},
		{"ftp://example.test/?q=https://other.test/", "", false},
		{" https://example.com/a?q=b ", "https://example.com/a?q=b", true},
		{"http://localhost:8080/test", "http://localhost:8080/test", true},
		{"localhost:3333/#/sensor-alarm", "http://localhost:3333/#/sensor-alarm", true},
		{"127.0.0.1:3333", "http://127.0.0.1:3333", true},
		{"[::1]:3333", "http://[::1]:3333", true},
		{"https://localhost:3333", "https://localhost:3333", true},
		{"file:///C:/secret", "", false},
		{"javascript:alert(1)", "", false},
		{"https://user:password@example.com", "", false},
		{"", "", false},
	} {
		t.Run(tt.input, func(t *testing.T) {
			got, err := NormalizeURL(tt.input)
			if (err == nil) != tt.valid || got != tt.want {
				t.Fatalf("NormalizeURL(%q)=%q,%v", tt.input, got, err)
			}
		})
	}
}

func TestBrowserAddressEnterPreservesNestedURLs(t *testing.T) {
	s := linkWorkspace(t)
	s.OpenBrowser("")
	b := s.browsers[s.tabs[s.active].id]
	tt := ui.NewTester(s.View, 760, 480)
	defer tt.Close()
	for _, tc := range []struct{ input, want string }{
		{"example.test/a?next=https://other.test/", "https://example.test/a?next=https://other.test/"},
		{"localhost:3333/#https://other.test/", "http://localhost:3333/#https://other.test/"},
	} {
		if err := tt.Click("Website address"); err != nil {
			t.Fatal(err)
		}
		tt.Key(ui.Cmd, ui.KeyA)
		tt.Type(tc.input)
		tt.Key(0, ui.KeyEnter)
		if b.data.URL != tc.want || b.address.Peek() != tc.want || b.addressError.Peek() != "" {
			t.Fatalf("entering %q gave URL %q, address %q, error %q", tc.input, b.data.URL, b.address.Peek(), b.addressError.Peek())
		}
	}
}

func TestFileActionsCreateRenameDelete(t *testing.T) {
	s, backend, snapshot := testWorkspace(t)
	s.ProjectID = snapshot.Projects[0].ID
	s.requestFileAction("create", "", "workspace")
	s.fileActionName.Set("notes.md")
	s.performFileAction()
	if s.Error != "" {
		t.Fatal(s.Error)
	}
	refresh := func(name string) contracts.File {
		t.Helper()
		if err := s.fileActionError.Peek(); err != "" {
			t.Fatal(err)
		}
		latest := projectSnapshot(t, backend)
		s.Update(latest)
		for _, f := range latest.Files {
			if f.Name == name {
				return f
			}
		}
		return contracts.File{}
	}
	created := refresh("notes.md")
	if created.ID == "" {
		t.Fatal("create did not publish a file")
	}
	s.OpenFile(created.ID)
	draft := s.documents[created.ID]
	draft.editor.Buffer.Set("local draft")
	s.requestFileAction("rename", created.ID, "workspace")
	s.fileActionName.Set("journal.md")
	s.performFileAction()
	renamed := refresh("journal.md")
	if renamed.ID == "" || refresh("notes.md").ID != "" || draft.editor.Buffer.String() != "local draft" {
		t.Fatal("rename lost the file or local edit")
	}
	path := filepath.Join(snapshot.Projects[0].Path, renamed.Path)
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Fatalf("rename changed saved content: %q, %v", data, err)
	}
	s.OpenFile(renamed.ID)
	document := s.documents[renamed.ID]
	document.editor.Buffer.Set("unsaved")
	s.requestFileAction("delete", renamed.ID, "workspace")
	tt := ui.NewTester(s.FilesView, 500, 400)
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil || s.fileActionOpen.Peek() {
		t.Fatalf("cancel did not preserve the file and close the dialog: %v", err)
	}
	s.requestFileAction("delete", renamed.ID, "workspace")
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	if refresh("journal.md").ID != "" {
		t.Fatal("file still listed after deletion")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("file was not deleted: %v", err)
	}
	if !document.deleted || document.editor.Buffer.String() != "unsaved" {
		t.Fatal("deleted document lost unsaved content")
	}
}

func TestHistoryTopologyMerge(t *testing.T) {
	commits := []contracts.Commit{{SHA: "merge", Parents: []string{"left", "right"}}, {SHA: "left", Parents: []string{"base"}}, {SHA: "right", Parents: []string{"base"}}, {SHA: "base"}}
	rows, columns := layoutHistory(commits)
	if columns != 2 || len(rows) != 4 {
		t.Fatalf("merge lanes=%d,rows=%d", columns, len(rows))
	}
	var mergeOut, baseIn int
	for _, segment := range rows[0].segments {
		if segment.shape == "outgoing" {
			mergeOut++
		}
	}
	for _, segment := range rows[3].segments {
		if segment.shape == "incoming" {
			baseIn++
		}
	}
	if mergeOut != 2 || baseIn != 2 {
		t.Fatalf("split/rejoin lost parents: outgoing=%d,incoming=%d", mergeOut, baseIn)
	}
}

func TestSurfacePickerMatchesReferenceChoices(t *testing.T) {
	s, _, snapshot := testWorkspace(t)
	s.ProjectID = s.snapshot.Projects[0].ID
	tt := ui.NewTester(s.View, 520, 842)
	for _, label := range []string{"Browser", "Terminal", "Changes", "History"} {
		if !tt.HasText(label) {
			t.Fatalf("missing reference picker choice %q", label)
		}
	}
	for _, label := range []string{"Open in workspace", "Files", "Pull requests"} {
		if tt.HasText(label) {
			t.Fatalf("non-reference picker entry %q", label)
		}
	}
	for i := range snapshot.Projects {
		// A stale branch label is not evidence of a currently detected repo.
		snapshot.Projects[i].GitDetected = false
	}
	s.Update(snapshot)
	tt.Frame()
	if tt.HasText("Changes") || tt.HasText("History") {
		t.Fatal("Git-only surfaces shown for a non-Git project")
	}
	for i := range snapshot.Projects {
		snapshot.Projects[i].GitDetected = true
		snapshot.Projects[i].Branch = ""
		snapshot.Projects[i].Branches = nil
	}
	s.Update(snapshot)
	tt.Frame()
	if !tt.HasText("Changes") || !tt.HasText("History") {
		t.Fatal("detected Git without a loaded branch list lost its launcher entries")
	}
}

func TestImageGeometryFitAndCursorAnchor(t *testing.T) {
	g := imageGeometry{}
	g.resize(1000, 500, 500, 300)
	x, y := g.origin()
	if g.scale != .5 || x != 0 || y != 25 {
		t.Fatalf("fit scale/origin = %v %v %v", g.scale, x, y)
	}
	ix, iy := (100-x)/g.scale, (150-y)/g.scale
	g.zoom(2, 100, 150)
	x, y = g.origin()
	if dx, dy := (100-x)/g.scale-ix, (150-y)/g.scale-iy; dx > .001 || dx < -.001 || dy > .001 || dy < -.001 {
		t.Fatal("zoom moved the cursor's image point")
	}
	g.zoom(1e9, 250, 150)
	if g.scale != 32 {
		t.Fatalf("unbounded zoom %v", g.scale)
	}
	g.pan(1e9, -1e9)
	if g.panX != 15750 || g.panY != -7850 {
		t.Fatalf("unbounded pan %v %v", g.panX, g.panY)
	}
	g.zoom(1e-9, 250, 150)
	if g.scale != .01 || g.panX != 0 || g.panY != 0 {
		t.Fatal("minimum scale/pan differs from source")
	}
}

func TestAnnotationPollCapsAndPreservesData(t *testing.T) {
	picks := make([]annotationPick, 30)
	for i := range picks {
		picks[i] = annotationPick{Annotation: contracts.Annotation{Element: "button", Text: "Save", HTML: strings.Repeat("界", 1000), Selector: "#save", Path: []string{"body", "main", "button"}}, Marker: uint32(i + 1)}
	}
	data, err := json.Marshal(annotationPoll{State: "active", Picks: picks})
	if err != nil {
		t.Fatal(err)
	}
	poll, err := decodeAnnotationPoll(string(data))
	if err != nil {
		t.Fatal(err)
	}
	if len(poll.Picks) != 24 {
		t.Fatalf("unbounded pick count: %d", len(poll.Picks))
	}
	if poll.Picks[0].Selector != "#save" || poll.Picks[0].Marker != 1 || len(poll.Picks[0].HTML) > 2403 {
		t.Fatal("annotation data lost or exceeded source caps")
	}
	for _, value := range []any{nil, 12, `{}`, strings.Repeat("x", 1024*1024+1)} {
		if _, err := decodeAnnotationPoll(value); err == nil {
			t.Fatalf("malformed poll accepted: %T", value)
		}
	}
}

func TestImageViewportSettlesHeadlessly(t *testing.T) {
	var viewport ImageViewport
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 1000, 500)))
	tt := ui.NewTester(func() { viewport.View(bitmap) }, 500, 300)
	for i := 0; i < 3; i++ {
		tt.Frame()
	}
	if viewport.geometrySignal().Peek().scale != .5 {
		t.Fatalf("native image viewport did not fit: %g", viewport.geometrySignal().Peek().scale)
	}
	if tt.FrameRequested() {
		t.Fatal("image viewport never stopped rebuilding")
	}
}

func TestSaveRetainsOriginalLineEndings(t *testing.T) {
	for _, original := range []string{"a\nb\n", "a\r\nb\r\n", "a\rb\r", "a\r\nb\nc\rd"} {
		s, _, snapshot := testWorkspace(t)
		f := openableFile(snapshot)
		s.OpenFile(f.ID)
		d := s.documents[f.ID]
		d.editor.Buffer.Reset(original)
		d.editor.Buffer.Edit(editor.Edit{Start: 0, End: 1, Text: "X"})
		want := "X" + original[1:]
		s.snapshot.Settings.Files.Autosave = true
		if got := s.PendingAutosaves(); len(got) != 1 || got[0].Text != want {
			t.Fatalf("autosave for %q: %+v", original, got)
		}
		s.save(f.ID)
		got, err := os.ReadFile(filepath.Join(snapshot.Projects[0].Path, f.Path))
		if err != nil || string(got) != want || d.modified() || d.conflict != nil {
			t.Fatalf("save %q: disk=%q error=%v modified=%t conflict=%v", original, got, err, d.modified(), d.conflict)
		}
	}
}
