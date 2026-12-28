package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/design"
	"gcode/internal/i18n"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestBrowserActionsMenuAndRowsFitNarrowPane(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := linkWorkspace(t)
			s.snapshot.Settings.Appearance.Mode = mode
			s.OpenBrowser("http://localhost:3333/")
			b := s.browsers[s.tabs[s.active].id]
			a := b.actionState()
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(s.palette().UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
					s.browserView(b.data.ID)
				})
			}, design.RightMin, 440)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			visible := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok || r.X < 0 || r.X+r.W > design.RightMin || r.Y < 0 || r.Y+r.H > 440 || r.W <= 0 {
					t.Fatalf("%q missing or clipped: %+v, texts %q", label, r, tt.Texts())
				}
				return r
			}
			click("Browser actions")
			find := visible("Find in page")
			share := visible("Share tab with authorized devices")
			if share.Y <= find.Y || share.Y >= visible("Reload without cache").Y {
				t.Fatal("sharing should immediately follow Find")
			}
			for _, label := range []string{"100%", "Mute tab", "Export as PDF", "Save page screenshot", "Developer tools", "Page console"} {
				visible(label)
			}
			tt.Key(0, ui.KeyEscape)
			if a.menu.Peek() {
				t.Fatal("menu did not close")
			}
			a.finding.Set(true)
			a.matches.Set("1234/5678")
			tt.Frame()
			if visible("Find in page").W < 90 {
				t.Fatal("search field is too narrow")
			}
			visible("Previous match")
			visible("Next match")
			click("Find in page")
			tt.Type("needle")
			if a.query.Peek() != "needle" {
				t.Fatalf("typed %q", a.query.Peek())
			}
			click("Close search")
			if a.finding.Peek() || a.query.Peek() != "" || a.matches.Peek() != "" {
				t.Fatal("closing Find retained a query or result")
			}
			b.console = []string{"info  local test"}
			a.console.Set(true)
			tt.Frame()
			visible("info  local test")
			click("Clear console")
			visible("No console messages")
			click("Close console")
			d := &browserDownload{path: strings.Repeat("测试", 35) + ".pdf", done: ui.NewSignal(false)}
			a.addDownload(d)
			tt.Frame()
			visible("Saving…")
			d.done.Set(true)
			tt.Frame()
			visible("File saved")
			visible("Show in folder")
			a.addDownload(&browserDownload{path: d.path, done: ui.NewSignal(true)})
			tt.Frame()
			click("Close")
			if len(a.downloads.Peek()) != 0 {
				t.Fatal("dismissed file remains in the download list")
			}
		})
	}
}

func TestBrowserActionsLocalTabOnly(t *testing.T) {
	s := linkWorkspace(t)
	s.OpenBrowser("http://localhost:3333/")
	b := s.browsers[s.tabs[s.active].id]
	if !s.localBrowserActive(b) {
		t.Fatal("local foreground tab should accept manual actions")
	}
	checkBlocked := func() {
		t.Helper()
		e := &mygo.DownloadEvent{Path: "default.txt", SuggestedName: "test.txt"}
		s.chooseBrowserDownload(b, b.view, e)
		if !e.DefaultPrevented() || e.Path != "" {
			t.Fatal("download kept the MyGo default save path")
		}
	}
	checkBlocked()
	b.shared = true
	checkBlocked()
	b.shared = false
	b.automated = true
	checkBlocked()
	if s.localBrowserActive(b) {
		t.Fatal("automated tab accepted a local action")
	}
	b.automated, b.remote = false, true
	checkBlocked()
	if s.localBrowserActive(b) {
		t.Fatal("remote tab accepted a local action")
	}
	b.remote = false
	s.OpenBrowser("")
	checkBlocked()
	if s.localBrowserActive(b) {
		t.Fatal("background tab accepted a local action")
	}
}

func TestBrowserActionsDownloadDetails(t *testing.T) {
	for _, name := range []string{"", ".", "..", "../file.txt", "C:\\example.txt", "/tmp/file", "x:y", "test\u202egnp.exe", "a\nb"} {
		if got := browserDownloadName(name); got != "download" {
			t.Errorf("unsafe suggested name %q became %q", name, got)
		}
	}
	if got := browserDownloadName("示例 1.pdf"); got != "示例 1.pdf" {
		t.Errorf("valid name changed to %q", got)
	}
	for _, tc := range []struct {
		received, total int64
		want            string
	}{{0, 20, "0%"}, {1, 4, "25%"}, {12, 10, "100%"}, {1536, 0, "1.5 KiB"}} {
		if got := browserDownloadProgress(tc.received, tc.total); got != tc.want {
			t.Errorf("%d/%d = %q, want %q", tc.received, tc.total, got, tc.want)
		}
	}
}

func TestBrowserActionsZoomAndLanguage(t *testing.T) {
	if browserZoom(.3, -10) != .25 || browserZoom(2.98, 10) != 3 || browserZoom(2.3, 0) != 1 ||
		browserZoom(browserZoom(1, 10), -10) != 1 {
		t.Fatal("zoom limits, steps or reset changed")
	}
	for _, key := range []string{"Browser actions", "Find in page", "Page console", "Cancel download", "Save page screenshot"} {
		if i18n.In(i18n.Chinese, key) == key || i18n.In(i18n.English, key) != key {
			t.Errorf("missing translation for %q", key)
		}
	}
}

func TestBrowserExportsReservePathAcrossPanes(t *testing.T) {
	var saves BrowserSaves
	first, second := linkWorkspace(t), linkWorkspace(t)
	first.BrowserSaves, second.BrowserSaves = &saves, &saves
	dir := t.TempDir()
	path := filepath.Join(dir, "page.pdf")
	if !first.BrowserSaves.reserve(path) {
		t.Fatal("first export denied")
	}
	if second.BrowserSaves.reserve(dir + "/./page.pdf") {
		t.Fatal("second export could overwrite first")
	}
	if err := saveBrowserExport(path, []byte("first")); err != nil {
		t.Fatal(err)
	}
	first.BrowserSaves.release(path)
	if !second.BrowserSaves.reserve(path) {
		t.Fatal("path blocked after completion")
	}
	defer second.BrowserSaves.release(path)
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "first" {
		t.Fatalf("first export %q %v", got, err)
	}
}

func TestBrowserExportFailureLeavesExistingDirectoryIntact(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := saveBrowserExport(dir, []byte("page")); err == nil {
		t.Fatal("replaced directory")
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "keep" {
		t.Fatalf("lost marker %q %v", got, err)
	}
}
