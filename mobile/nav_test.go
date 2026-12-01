package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// The bottom navigation is the phone's whole navigation: three destinations,
// one of them chosen, always under the screen. These tests read the built
// screen — where the bar stands, what it offers, and what each destination
// does — not how the pixels land on a device.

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
		session: "s1", root: "/srv/books", loaded: true,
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
			k := phoneTokens(ui.LightTheme())
			const width, height = 420, 860

			labels := []string{a.t("Conversations"), a.t("Files"), a.t("Settings")}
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

// Each destination opens its own screen, and the conversation one goes back to
// the list rather than leaving the last conversation on screen: the bar is a
// navigation, not a history.
func TestTheNavigationOpensItsDestination(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "s1", Title: "Fix the build", CWD: "/srv/books", UpdatedAt: time.Now(),
	}}}
	a.openSession = "s1"
	a.files = workingDirectory()
	a.screen = screenTranscript
	tt := build(t, a)

	if err := tt.Click(a.t("Files")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenFiles || a.tab() != tabFiles {
		t.Fatalf("the files destination left screen=%d tab=%d", a.screen, a.tab())
	}
	if !tt.HasText("/srv/books") {
		t.Fatalf("the files destination does not list the working directory: %v", tt.Texts())
	}

	if err := tt.Click(a.t("Settings")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSettings || a.tab() != tabSettings {
		t.Fatalf("the settings destination left screen=%d tab=%d", a.screen, a.tab())
	}
	if !tt.HasText(a.t("Host address")) {
		t.Fatalf("the settings destination does not offer the host address: %v", tt.Texts())
	}

	if err := tt.Click(a.t("Conversations")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSessions {
		t.Fatalf("the conversations destination landed on screen %d, want the list", a.screen)
	}
	if !tt.HasText("Fix the build") {
		t.Fatalf("the list lost its conversation: %v", tt.Texts())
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

// The Files tab opens one directory at a time and goes back up: at 360 DIP a
// tree indented by level leaves no room for the names.
func TestTheFilesTabOpensDirectoriesAndGoesBackUp(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "s1", Title: "Fix the build", CWD: "/srv/books", UpdatedAt: time.Now(),
	}}}
	a.openSession = "s1"
	a.files = workingDirectory()
	a.screen = screenFiles
	tt := build(t, a)

	if !tt.HasText("/srv/books") || !tt.HasText("src/") || !tt.HasText("README.md") {
		t.Fatalf("the working directory is not listed: %v", tt.Texts())
	}
	if tt.HasText("main.go") {
		t.Fatalf("a deeper file is listed at the root: %v", tt.Texts())
	}
	if info := upEntry(t, tt, a.t("Up")); !info.Disabled {
		t.Fatal("the root offers to go up from the root")
	}

	if err := tt.Click("src/"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.fileDir != "src" {
		t.Fatalf("opening a directory left fileDir=%q", a.fileDir)
	}
	if !tt.HasText("main.go") || tt.HasText("README.md") {
		t.Fatalf("src does not list just its own entries: %v", tt.Texts())
	}
	// contracts.File.Modified says the conversation changed the file, not when:
	// the protocol carries no modification time, so this is the whole of it.
	if !tt.HasText(a.t("Modified")) {
		t.Fatalf("a changed file does not say so: %v", tt.Texts())
	}
	// The directory on screen is named above its rows.
	if !tt.HasText("src") {
		t.Fatalf("the tab does not say which directory it is in: %v", tt.Texts())
	}

	if err := tt.Click(a.t("Up")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.fileDir != "" {
		t.Fatalf("going up left fileDir=%q", a.fileDir)
	}
	if !tt.HasText("README.md") {
		t.Fatalf("going up did not return to the root: %v", tt.Texts())
	}
}

// upEntry is the "Up" entry of the Files tab, disabled at the root.
func upEntry(t *testing.T, tt *ui.Tester, label string) ui.AccessInfo {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleButton, label)
	if !ok {
		t.Fatalf("the files tab has no way up: %v", tt.Texts())
	}
	return info
}

// The Files tab says what it wants instead of an empty tree: a phone with no
// conversation open has no working directory to list, and a host that cannot
// list one keeps its own words under the sentence.
func TestTheFilesTabSaysWhatItNeeds(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenFiles
	tt := build(t, a)
	if !tt.HasText(a.t("Open a conversation first.")) {
		t.Fatalf("the tab does not say a conversation is needed: %v", tt.Texts())
	}

	a.openSession = "s1"
	a.files = filesState{session: "s1", problem: a.t("The host could not list the working directory.")}
	tt.Frame()
	if !tt.HasText(a.t("The host could not list the working directory.")) {
		t.Fatalf("the host's failure is not on the screen: %v", tt.Texts())
	}

	// A directory with nothing in it is a state, not a failure.
	a.files = filesState{session: "s1", root: "/srv/books", loaded: true}
	tt.Frame()
	if !tt.HasText(a.t("This directory is empty.")) {
		t.Fatalf("an empty directory says nothing: %v", tt.Texts())
	}
}

// Opening the tab asks the host once, reuses the answer while the conversation
// stays open, and reads again when the reader asks: a working directory changes
// while a turn runs, and the tree on screen is one moment of it.
func TestOpeningTheFilesTabReadsTheWorkingDirectoryOnce(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{
		ID: "s1", Title: "Fix the build", CWD: "/srv/books", UpdatedAt: time.Now(),
	}}}
	a.openSession = "s1"
	calls := 0
	previous := sessionFilesFor
	sessionFilesFor = func(l *link, ctx context.Context, sessionID string) (contracts.SessionFilesResult, error) {
		calls++
		if sessionID != "s1" {
			t.Errorf("read the tree of conversation %q", sessionID)
		}
		return contracts.SessionFilesResult{Root: "/srv/books", Files: workingDirectory().files}, nil
	}
	t.Cleanup(func() { sessionFilesFor = previous })

	tt := build(t, a)
	if err := tt.Click(a.t("Files")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if calls != 1 {
		t.Fatalf("opening the tab read the tree %d times", calls)
	}
	if !tt.HasText("/srv/books") {
		t.Fatalf("the answer is not on the screen: %v", tt.Texts())
	}

	if err := tt.Click(a.t("Conversations")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click(a.t("Files")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if calls != 1 {
		t.Fatalf("opening the tab again read the tree again: %d reads", calls)
	}

	if err := tt.Click(a.t("Refresh")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if calls != 2 {
		t.Fatalf("the refresh entry read the tree %d times in all, want 2", calls)
	}
}

// A phone with no host has no conversations to wait for: the list sends it to
// Settings, where the address is, instead of inviting a conversation that has
// nowhere to be created. A connected host with nothing on it keeps the old
// empty state.
func TestAnUnconnectedListPointsAtSettings(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSessions
	tt := build(t, a)
	if !tt.HasText(a.t("A conversation lives on the host: connect in Settings first.")) {
		t.Fatalf("the empty list does not say where the host is set: %v", tt.Texts())
	}
	if err := tt.Click(a.t("Go to settings")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSettings {
		t.Fatalf("the entry left screen=%d, want settings", a.screen)
	}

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
	if _, err := l.sessionFiles(context.Background(), "s1"); err == nil {
		t.Fatal("a phone with no host read a working directory")
	} else if !strings.Contains(err.Error(), "Not connected to a host.") {
		t.Fatalf("the failure is not the phone's own sentence: %v", err)
	}
}

// Settings carries what a phone has to answer about itself: where the host is,
// which language it shows, how to measure the frame gate, whether it is
// connected, and which build it is.
func TestSettingsCarriesTheLanguageTheVersionAndTheConnection(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := build(t, a)

	for _, want := range []string{"中文", "English", a.t("Version %s", appVersion())} {
		if !tt.HasText(want) {
			t.Fatalf("settings does not show %q: %v", want, tt.Texts())
		}
	}
	// A phone that is not connected has nothing to disconnect from.
	info, ok := tt.AccessByRole(ui.RoleButton, a.t("Disconnect"))
	if !ok {
		t.Fatalf("settings has no disconnect entry: %v", tt.Texts())
	}
	if !info.Disabled {
		t.Fatal("a disconnected phone offers to disconnect")
	}

	a.link.phase = phaseLive
	tt.Frame()
	if info, _ := tt.AccessByRole(ui.RoleButton, a.t("Disconnect")); info.Disabled {
		t.Fatal("a connected phone cannot disconnect from settings")
	}
	if err := tt.Click(a.t("Disconnect")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen != screenSettings {
		t.Fatalf("disconnecting left screen=%d, want settings", a.screen)
	}
	if a.link.phase != phaseIdle {
		t.Fatalf("disconnecting left the link at phase %v", a.link.phase)
	}

	// The language is switched in place, and the screen stays where it is.
	if err := tt.Click("中文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.language != i18n.Chinese {
		t.Fatalf("choosing 中文 left language=%q", a.language)
	}
	if !tt.HasText("设置") {
		t.Fatalf("the interface did not switch: %v", tt.Texts())
	}
}
