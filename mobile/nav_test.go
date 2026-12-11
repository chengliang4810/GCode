package main

import (
	"context"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/remote"
)

// The bottom navigation connects three destinations. Narrow conversation
// details use their Back control to return to the list.

// navTab is one destination as assistive technology sees it.
func navTab(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleTab, label)
	if !ok {
		t.Fatalf("no destination named %q: %v", label, tt.Texts())
	}
	return info
}

// workingDirectory is a conversation's tree shaped like the host's answer: one
// walk of the working directory with paths relative to it.
func workingDirectory() filesState {
	return filesState{
		root: "/srv/books", loaded: true,
		files: []contracts.File{
			{ID: "f1", Path: "src", Name: "src", Kind: "directory"},
			{ID: "f2", Path: "src/main.go", Name: "main.go", Kind: "file", Modified: true, ParentID: "f1"},
			{ID: "f3", Path: "README.md", Name: "README.md", Kind: "file"},
			{ID: "f4", Path: "assets", Name: "assets", Kind: "directory"},
		},
	}
}

// The bar stands under every destination, edge to edge and on the window's
// bottom, and the chosen one is the screen's own: a bar that moved between
// screens or lost a corner is a bar a thumb has to hunt for.
func TestTheBottomNavigationSitsUnderEveryDestination(t *testing.T) {
	for _, tc := range []struct {
		name   string
		screen int
		chosen int
	}{
		{"conversations", screenSessions, tabConversations},
		{"files", screenFiles, tabFiles},
		{"settings", screenSettings, tabSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.English
			a.screen = tc.screen
			tt := build(t, a) // 420x860
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			k := phoneTokens()
			const width, height = 420, 860

			labels := []string{a.t("Conversations"), a.t("Files"), a.t("My settings")}
			first := navTab(t, tt, labels[0])
			last := navTab(t, tt, labels[2])
			if first.Bounds.X != 0 {
				t.Fatalf("the bar starts at %g DIP, not at the window's edge", first.Bounds.X)
			}
			if want := float32(width); last.Bounds.X+last.Bounds.W != want {
				t.Fatalf("the bar ends at %g DIP in a %d DIP window", last.Bounds.X+last.Bounds.W, width)
			}
			if want := float32(height); last.Bounds.Y+last.Bounds.H != want {
				t.Fatalf("the bar's bottom is at %g DIP in a %d DIP window", last.Bounds.Y+last.Bounds.H, height)
			}
			for i, label := range labels {
				info := navTab(t, tt, label)
				if info.Bounds.H != k.NavHeight {
					t.Errorf("%q is %g DIP tall, want the bar's %g", label, info.Bounds.H, k.NavHeight)
				}
				if info.Bounds.H < k.TapTarget {
					t.Errorf("%q is %g DIP tall, under the 44 a thumb finds", label, info.Bounds.H)
				}
				if want := i == tc.chosen; info.Selected != want {
					t.Errorf("%q reads selected=%v, want %v", label, info.Selected, want)
				}
			}
		})
	}
}

func TestBottomNavigationCanBeOperatedWithKeyboard(t *testing.T) {
	selected := tabConversations
	items := []navItem{{Key: "conversations", Label: "Conversations"}, {Key: "files", Label: "Files"}, {Key: "settings", Label: "My settings"}}
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		bottomNav(phoneTokens(), items, selected, func(i int) { selected = i })
	}, 360, 100)
	tt.Key(0, ui.KeyTab)
	if first := navTab(t, tt, "Conversations"); !first.Focusable || !first.Focused {
		t.Fatalf("first tab did not get keyboard focus: %+v", first)
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	if files := navTab(t, tt, "Files"); !files.Focused || !files.Selected {
		t.Fatalf("Enter did not activate the focused tab: %+v", files)
	}
	tt.Key(ui.Shift, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	if first := navTab(t, tt, "Conversations"); !first.Focused || !first.Selected {
		t.Fatalf("Space did not activate the tab reached with Shift+Tab: %+v", first)
	}
}

// Switching between destinations keeps the active conversation. Its Back
// button takes the reader to the list.
func TestTheNavigationOpensItsDestination(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "s1", ProjectID: "books", Title: "Fix the build", CWD: "/srv/books", UpdatedAt: time.Now(),
	}}, Projects: []contracts.Project{{ID: "books", Name: "Books", Path: "/srv/books"}}}
	messages := syntheticMirror(40).state.Messages["gate"]
	a.link.mirror.state.Messages = map[string][]contracts.Message{"s1": messages}
	a.open("s1")
	position := a.conversationNavigation("s1")
	position.draftSignal().Set("unfinished")
	tt := ui.NewTester(func() { a.view() }, 800, 860)
	tt.Frame()
	tt.Scroll(480, 300, 0, 190)
	first, last := position.historyList.Visible()
	if first <= 0 {
		t.Fatal("the transcript did not scroll before leaving")
	}

	if err := tt.Click(a.t("Files")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenFiles || a.tab() != tabFiles {
		t.Fatalf("the files destination left screen=%d tab=%d", a.screen, a.tab())
	}
	if !tt.HasText("/srv/books") {
		t.Fatalf("the files destination does not list the project directory: %v", tt.Texts())
	}

	if err := tt.Click(a.t("My settings")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSettings || a.tab() != tabSettings {
		t.Fatalf("the settings destination left screen=%d tab=%d", a.screen, a.tab())
	}
	if !tt.HasText(a.t("Connect to another device")) {
		t.Fatalf("the settings destination does not offer pairing: %v", tt.Texts())
	}

	if err := tt.Click(a.t("Conversations")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenTranscript || a.openSession != "s1" || position.draftSignal().Peek() != "unfinished" {
		t.Fatalf("the conversation tab did not restore its draft: screen %d, session %q", a.screen, a.openSession)
	}
	if gotFirst, gotLast := position.historyList.Visible(); gotFirst != first || gotLast != last {
		t.Fatalf("the transcript resumed at rows %d–%d, want %d–%d", gotFirst, gotLast, first, last)
	}
	a.back()
	tt.Frame()
	if a.screen != screenSessions {
		t.Fatalf("the conversations destination landed on screen %d, want the list", a.screen)
	}
	if !tt.HasText("Books (1)") {
		t.Fatalf("the list lost its project: %v", tt.Texts())
	}
}

func TestNarrowConversationDetailReturnsToTabbedList(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleTab, a.t("Files")); ok {
		t.Fatal("a narrow conversation detail still shows the destination tabs")
	}
	if err := tt.Click(a.t("Back")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	navTab(t, tt, a.t("Files"))
	if a.screen != screenSessions {
		t.Fatalf("Back landed on screen %d, want conversation list", a.screen)
	}
}

func TestTranscriptKeepsItsOffsetWhileScopedHistoryLoads(t *testing.T) {
	a := newApp()
	a.openSession, a.screen = "s1", screenTranscript
	a.link.client = &remote.Client{}
	a.link.mirror.state.Sessions = []contracts.Session{{ID: "s1"}}
	position := a.conversationNavigation("s1")
	a.link.historyReceived = "s1"
	messages := syntheticMirror(40).state.Messages["gate"]
	messages[10].Blocks[0].Text = "Saved history anchor"
	a.link.mirror.state.Messages = map[string][]contracts.Message{"s1": messages}
	position.historyList.ScrollTo(10, s.Start)
	tt := build(t, a)
	before := historyTextY(t, tt, "Saved history anchor")
	a.link.historyReceived = ""
	a.link.mirror.state.Messages = nil
	tt.Frame()
	if !tt.HasText(a.t("Loading conversation…")) {
		t.Fatal("expected the scoped history loading shell")
	}
	a.link.historyReceived = "s1"
	a.link.mirror.state.Messages = map[string][]contracts.Message{"s1": messages}
	tt.Frame()
	if after := historyTextY(t, tt, "Saved history anchor"); after != before {
		t.Fatalf("the scoped transcript resumed at Y=%g, want %g", after, before)
	}
}

// A directory's own children are what it lists: one level, directories first,
// and nothing from deeper down. The host sends the whole tree in one answer, so
// this is the projection that turns it back into a browsable list.
func TestFileEntriesListOneDirectoryDirectoriesFirst(t *testing.T) {
	files := workingDirectory().files
	root := fileEntries(files, "")
	var names []string
	for _, entry := range root {
		names = append(names, entry.Name)
		if entry.Dir && entry.Name == "README.md" {
			t.Fatalf("a file is listed as a directory: %+v", entry)
		}
	}
	want := []string{"assets", "src", "README.md"}
	if len(names) != len(want) {
		t.Fatalf("the root lists %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("the root lists %v, want %v", names, want)
		}
	}
	inside := fileEntries(files, "src")
	if len(inside) != 1 || inside[0].Name != "main.go" || inside[0].Dir {
		t.Fatalf("src lists %+v, want just main.go", inside)
	}
	if !inside[0].Modified {
		t.Fatalf("main.go does not carry the host's mark that the conversation changed it")
	}
	for _, entry := range fileEntries(files, "assets") {
		t.Fatalf("an empty directory lists %+v", entry)
	}
	if got := parentDir("src"); got != "" {
		t.Fatalf("the directory above src is %q, want the root", got)
	}
	if got := parentDir("src/pkg"); got != "src" {
		t.Fatalf("the directory above src/pkg is %q", got)
	}
}

// The Files tab asks the host for each folder, then returns to the project list
// with the same action that takes users upward inside a project.
func TestTheFilesTabOpensDirectoriesAndGoesBackUp(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "books", Name: "Books", Path: "/srv/books"}},
	}
	a.screen = screenFiles
	files := workingDirectory().files
	var calls []contracts.ProjectPathRequest
	previous := projectFilesFor
	projectFilesFor = func(_ *link, _ context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
		calls = append(calls, request)
		var entries []contracts.File
		for _, file := range files {
			if parentDir(file.Path) == request.Path {
				entries = append(entries, file)
			}
		}
		return contracts.ProjectFilesResult{Root: "/srv/books", Files: entries}, nil
	}
	t.Cleanup(func() { projectFilesFor = previous })
	a.openFileProject("books")
	a.openFileDir("src")
	if a.fileDir != "src" {
		t.Fatalf("opening a directory left fileDir=%q", a.fileDir)
	}
	if entries := fileEntries(a.files.files, a.fileDir); len(entries) != 1 || entries[0].Name != "main.go" {
		t.Fatalf("src lists %+v, want only main.go", entries)
	}
	a.upFiles()
	if a.fileDir != "" {
		t.Fatalf("going up left fileDir=%q", a.fileDir)
	}
	a.upFiles()
	if a.fileProjectID != "" || a.files.loaded {
		t.Fatalf("going up from root did not return to the project list: %q %+v", a.fileProjectID, a.files)
	}
	if want := []string{"", "src", ""}; len(calls) != len(want) {
		t.Fatalf("folder requests = %+v", calls)
	} else {
		for i, request := range calls {
			if request.ProjectID != "books" || request.Path != want[i] {
				t.Fatalf("folder request %d = %+v, path should be %q", i, request, want[i])
			}
		}
	}
}

// The Files tab says what it wants instead of an empty tree: a phone with no
// conversation open has no working directory to list, and a host that cannot
// list one keeps its own words under the sentence.
func TestTheFilesTabSaysWhatItNeeds(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenFiles
	a.fileProjectID = "books"
	a.files = filesState{problem: a.t("The host could not list the working directory.")}
	tt := build(t, a)
	if !tt.HasText(a.t("The host could not list the working directory.")) {
		t.Fatalf("the host's failure is not on the screen: %v", tt.Texts())
	}

	// A directory with nothing in it is a state, not a failure.
	a.files = filesState{root: "/srv/books", loaded: true}
	tt.Frame()
	if !tt.HasText(a.t("This directory is empty.")) {
		t.Fatalf("an empty directory says nothing: %v", tt.Texts())
	}
}

// Opening the tab asks the host once, reuses the answer while the conversation
// stays open, and reads again when the reader asks: a working directory changes
// while a turn runs, and the tree on screen is one moment of it.
func TestOpeningTheFilesTabKeepsTheSelectedProject(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	calls := 0
	previous := projectFilesFor
	projectFilesFor = func(_ *link, _ context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
		calls++
		if request.ProjectID != "books" || request.Path != "" {
			t.Errorf("read the directory of %+v", request)
		}
		return contracts.ProjectFilesResult{Root: "/srv/books", Files: workingDirectory().files}, nil
	}
	t.Cleanup(func() { projectFilesFor = previous })
	a.openFiles()
	if calls != 0 {
		t.Fatalf("opening the project list contacted the filesystem %d times", calls)
	}
	a.openFileProject("books")
	if calls != 1 || a.files.root != "/srv/books" {
		t.Fatalf("opening the project made %d reads and returned %+v", calls, a.files)
	}
	a.goTab(tabSettings)
	a.goTab(tabFiles)
	if calls != 1 || a.fileProjectID != "books" {
		t.Fatalf("opening the tab again set project %q with %d reads", a.fileProjectID, calls)
	}
	a.refreshFiles()
	if calls != 2 {
		t.Fatalf("the refresh entry read the tree %d times in all, want 2", calls)
	}
}

func TestFileDirectoriesAreRestoredForTheirOwnDevice(t *testing.T) {
	a := newApp()
	previous := projectFilesFor
	t.Cleanup(func() { projectFilesFor = previous })
	projectFilesFor = func(_ *link, _ context.Context, request contracts.ProjectPathRequest) (contracts.ProjectFilesResult, error) {
		return contracts.ProjectFilesResult{Root: request.ProjectID}, nil
	}
	switchTo := func(address string) {
		t.Helper()
		l := newLink()
		l.phase = phaseLive
		a.replaceLink(address, l)
		a.openFiles()
	}
	assertPosition := func(project, dir string) {
		t.Helper()
		if a.fileProjectID != project || a.fileDir != dir || a.files.root != project || a.filePreview.path != "" {
			t.Fatalf("files opened %q/%q with root %q and preview %q", a.fileProjectID, a.fileDir, a.files.root, a.filePreview.path)
		}
	}
	switchTo("windows")
	a.openFileProject("gcode-win")
	a.openFileDir("internal")
	a.filePreview.path = "internal/main.go"
	switchTo("linux")
	assertPosition("", "")
	a.openFileProject("gcode-linux")
	a.openFileDir("src")
	switchTo("windows")
	assertPosition("gcode-win", "internal")
	switchTo("linux")
	assertPosition("gcode-linux", "src")
}

// A phone with no host has no conversations to wait for: the list sends it to
// Settings, where the address is, instead of inviting a conversation that has
// nowhere to be created. A connected host with nothing on it keeps the old
// empty state.
func TestAnUnconnectedListOffersPairing(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSessions
	tt := build(t, a)
	if !tt.HasText(a.t("No paired computer")) {
		t.Fatalf("the empty list does not say where the host is set: %v", tt.Texts())
	}
	if err := tt.Click(a.t("Connect to another device")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.phone.panelOpen || a.phone.panel != panelPair {
		t.Fatal("pairing sheet did not open")
	}
	a.phone.panelOpen = false
	a.link.phase = phaseLive
	a.screen = screenSessions
	tt.Frame()
	if !tt.HasText(a.t("No conversations yet")) {
		t.Fatalf("a connected host with no conversations lost its empty state: %v", tt.Texts())
	}
}

// Reading a working directory without a host is the phone's own sentence, not
// a transport error: nothing was asked, so nothing failed on the wire.
func TestReadingTheWorkingDirectoryWithoutAHostSaysSo(t *testing.T) {
	l := newLink()
	request := contracts.ProjectPathRequest{ProjectID: "books"}
	if _, err := l.projectFiles(context.Background(), request); err == nil {
		t.Fatal("a phone with no host read a working directory")
	} else if !strings.Contains(err.Error(), "Not connected to a host.") {
		t.Fatalf("the failure is not the phone's own sentence: %v", err)
	}
}

func TestSettingsShowsDeviceAndAppearanceEntries(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := build(t, a)
	for _, want := range []string{
		a.t("Paired devices"), a.t("%d/%d online", 0, 0), a.t("Connect to another device"),
		a.t("Language"), a.t("Follow system"), a.t("Theme"), a.t("Text size"), a.t("Current version"), appVersion(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("settings does not show %q: %v", want, tt.Texts())
		}
	}
}

func TestHapticFeedbackCanBeTurnedOffAndOn(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := build(t, a)
	label := a.t("Haptic feedback")
	for _, quiet := range []bool{true, false} {
		info, ok := tt.AccessByRole(ui.RoleSwitch, label)
		if !ok || info.Checked != quiet {
			t.Fatalf("haptic switch before tap: %+v, want checked=%v", info, quiet)
		}
		tt.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
		tt.Frame()
		if a.phone.prefs.NoHaptics != quiet {
			t.Fatalf("noHaptics=%v after tap, want %v", a.phone.prefs.NoHaptics, quiet)
		}
	}
}

func TestDevicePickerReopensFromFilePreview(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenFiles
	a.fileProjectID = "books"
	a.filePreview = filePreviewState{path: "README.md", content: "# GCode"}
	a.link.host = "wss://relay.example#win"
	a.link.phase = phaseLive
	a.bindings = bindings{Selected: a.link.host, Hosts: []credentials{
		{Host: a.link.host, Name: "Windows"},
		{Host: "wss://relay.example#linux", Name: "Linux"},
	}}
	tt := build(t, a)
	advanceSheet := func() {
		for range 60 {
			tt.Advance(16 * time.Millisecond)
		}
	}
	for range 3 {
		picker := buttonBox(t, tt, "Windows")
		tt.ClickAt(picker.X+picker.W/2, picker.Y+picker.H/2)
		advanceSheet()
		// Device rows now expose their current status with the name so a
		// screen reader can distinguish the same computer in different states.
		device := rowBox(t, tt, "Linux")
		if !a.phone.panelOpen || device.Y < 0 || device.Y+device.H > 860 {
			t.Fatalf("device picker open=%v, row is outside viewport at %+v", a.phone.panelOpen, device)
		}
		if err := tt.Click(a.t("Done")); err != nil {
			t.Fatal(err)
		}
		advanceSheet()
		if a.phone.panelOpen {
			t.Fatal("device picker remains open after Done")
		}
	}
}
