package workbench

import (
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/linktarget"
	"gcode/internal/linkui"
	"gcode/internal/remote"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func projectLinks(t *testing.T) (*State, *gcodehost.Host, contracts.Session) {
	t.Helper()
	s, core, snapshot := testWorkspace(t)
	session := snapshot.Sessions[0]
	s.SwitchSession(session.ID)
	return s, core, session
}

func requireSameFile(t *testing.T, actual, expected string) {
	t.Helper()
	got, err := os.Stat(actual)
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(expected)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(got, want) {
		t.Fatalf("opened %q, want %q", actual, expected)
	}
}

func TestUnsupportedFilesUseDefaultAppWithoutReplacingPreview(t *testing.T) {
	for _, name := range []string{"report.xlsx", "slides.pptx", "video.mp4", "custom.unknown"} {
		t.Run(name, func(t *testing.T) {

			s, _, session := projectLinks(t)
			path := writeWorkspaceFile(t, session.CWD, name, []byte{0, 1, 2, 3})
			s.choose("file", "existing", "Existing text")
			s.Error = "previous read error"
			var opened string
			s.OnOpenExternalFile = func(source string, result contracts.LinkedFileResult) {
				if source != session.ID {
					t.Fatalf("source changed: %s", source)
				}
				opened = result.AbsolutePath
			}
			if err := s.OpenLink(session.ID, name); err != nil {
				t.Fatal(err)
			}
			requireSameFile(t, opened, path)
			if s.Error != "" || len(s.tabs) != 1 || s.tabs[0].id != "existing" || len(s.documents) != 0 {
				t.Fatalf("external open damaged preview or retained error: opened=%q error=%q tabs=%+v", opened, s.Error, s.tabs)
			}
		})
	}
}

func TestLocalUnsupportedFileBypassesTextRead(t *testing.T) {
	s := linkWorkspace(t)
	s.OnLinkConfig = func(string, string) linkui.Config {
		return linkui.Config{Resolve: func(raw string) (linkui.Destination, bool) {
			return linkui.Destination{Kind: linktarget.File, Local: true}, true
		}}
	}
	var opened string
	s.OnOpenExternalFile = func(_ string, result contracts.LinkedFileResult) { opened = result.AbsolutePath }
	if err := s.OpenLink("root", "report.xlsx"); err != nil {
		t.Fatal(err)
	}
	if opened != "/workspace/report.xlsx" || len(s.tabs) != 0 {
		t.Fatal("local unsupported file was read or opened in an editor tab")
	}
}

func TestProjectCanvasUnsupportedFileUsesDefaultApp(t *testing.T) {
	s := linkWorkspace(t)
	s.SwitchSession("")
	s.ProjectID = "project"
	s.snapshot.Files = []contracts.File{{ID: "report", ProjectID: "project", Path: "report.xlsx", Name: "report.xlsx", Kind: "file"}}
	var opened contracts.LinkedFileResult
	s.OnOpenExternalFile = func(sessionID string, result contracts.LinkedFileResult) {
		if sessionID != "" {
			t.Fatal("project canvas invented a conversation")
		}
		opened = result
	}
	s.OpenFile("report")
	if opened.AbsolutePath != "/workspace/report.xlsx" || len(s.tabs) != 0 || s.Error != "" {
		t.Fatalf("project canvas did not open externally: %+v, %s", opened, s.Error)
	}
}

// A renderable document keeps its bytes out of the editor and opens the embedded
// browser through the host's path resolution.
func TestRenderableFilesOpenEmbeddedPreview(t *testing.T) {
	for _, name := range []string{"index.html", "PAGE.HTM", "manual.pdf"} {
		t.Run(name, func(t *testing.T) {
			s := linkWorkspace(t)
			s.OnLinkConfig = func(string, string) linkui.Config {
				return linkui.Config{Resolve: func(string) (linkui.Destination, bool) {
					return linkui.Destination{Kind: linktarget.File, Local: true}, true
				}}
			}
			var opened contracts.LinkedFileResult
			s.OnOpenFilePreview = func(source string, result contracts.LinkedFileResult) {
				if source != "root" {
					t.Fatalf("source changed: %s", source)
				}
				opened = result
			}
			if err := s.OpenLink("root", name); err != nil {
				t.Fatal(err)
			}
			if opened.AbsolutePath != "/workspace/"+name || opened.File.Kind != contracts.FilePreview ||
				s.Error != "" || len(s.tabs) != 0 {
				t.Fatalf("renderable file did not reach the preview: %+v error=%q tabs=%+v", opened, s.Error, s.tabs)
			}
		})
	}
}

func TestRenderableFileLineTargetOpensSource(t *testing.T) {
	for _, mode := range []string{"local", "remote"} {
		t.Run(mode, func(t *testing.T) {
			s, core, session := projectLinks(t)
			if mode == "remote" {
				devices, err := remote.OpenDevices(t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				code, _, err := devices.BootstrapCode()
				if err != nil {
					t.Fatal(err)
				}
				server := remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "links"}}
				handler, err := server.Handler()
				if err != nil {
					t.Fatal(err)
				}
				host := httptest.NewServer(handler)
				defer host.Close()
				paired, err := remote.Pair(t.Context(), host.URL, nil, code, "editor")
				if err != nil {
					t.Fatal(err)
				}
				client, err := remote.NewClient(host.URL, paired.Token)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				s.backend = client
			}
			previews := 0
			s.OnOpenFilePreview = func(source string, result contracts.LinkedFileResult) {
				if source != session.ID || result.File.Kind != contracts.FilePreview || result.File.AssetRef == "" {
					t.Fatal("preview lost its managed source")
				}
				previews++
			}
			const html = "<html>\n<body>\n</body>\n</html>"
			for i, path := range []string{"index.html", "PAGE.HTM", "page.xhtml"} {
				writeWorkspaceFile(t, session.CWD, path, []byte(html))
				if err := s.OpenLink(session.ID, path); err != nil {
					t.Fatal(err)
				}
				if previews != i+1 {
					t.Fatalf("missing preview for %q", path)
				}
				if err := s.OpenLink(session.ID, path+":2"); err != nil {
					t.Fatal(err)
				}
				d := s.documents[s.activeFile()]
				if previews != i+1 || d == nil || d.preview || d.file.Name != path || d.editor.Buffer.String() != html || d.editor.Cursor() != len("<html>\n") || s.ActiveKind() != "file" {
					t.Fatalf("line target did not reveal source for %q", path)
				}
			}
			writeWorkspaceFile(t, session.CWD, "binary.html", []byte{0xff, 0x00})
			if err := s.OpenLink(session.ID, "binary.html:1"); err == nil {
				t.Fatal("invalid UTF-8 opened as source")
			}
			writeWorkspaceFile(t, session.CWD, "manual.pdf", []byte("%PDF-1.7\n"))
			if err := s.OpenLink(session.ID, "manual.pdf:1"); err != nil || previews != 4 {
				t.Fatalf("a PDF line suffix must not create a text editor: %v", err)
			}
		})
	}
}

// The host supplies a local path, so the preview surface renders it with the
// embedded browser and reuses the tab when the same file opens again.
func TestFilePreviewSurfaceReusesBrowserTabAndShowsPath(t *testing.T) {
	s := linkWorkspace(t)
	path := filepath.Join(t.TempDir(), "报告.html")
	if err := s.OpenFilePreview(path, "报告.html"); err != nil {
		t.Fatal(err)
	}
	if s.TabCount() != 1 || s.ActiveKind() != "browser" {
		t.Fatalf("preview did not open a browser surface: %+v", s.tabs)
	}
	b := s.browsers[s.tabs[0].id]
	if b == nil || b.file != path || b.data.Title != "报告.html" || b.view != nil {
		t.Fatalf("preview surface is wrong: %#v", b)
	}
	tt := ui.NewTester(s.View, 700, 500)
	if !tt.HasText(path) {
		t.Fatal("preview header does not show the host path")
	}
	if tt.HasText("Enter URL") || tt.HasText("Annotate an element") || tt.HasText("Open in default browser") {
		t.Fatal("preview header kept browser-only controls")
	}
	for _, address := range []string{"file:///workspace/报告.html#part", "https://example.com/docs"} {
		if !b.allowsNavigation(address) {
			t.Fatalf("preview refused the document's own navigation: %q", address)
		}
	}
	for _, address := range []string{"gcode:settings", "javascript:alert(1)", ""} {
		if b.allowsNavigation(address) {
			t.Fatalf("preview accepted an unreachable scheme: %q", address)
		}
	}
	if (&browser{}).allowsNavigation("file:///workspace/index.html") {
		t.Fatal("a web browser surface accepted a local file")
	}
	if err := s.OpenFilePreview(path, "报告.html"); err != nil || s.TabCount() != 1 {
		t.Fatalf("second open duplicated the preview: %d %v", s.TabCount(), err)
	}
	if err := s.OpenFilePreview("报告.html", ""); err == nil {
		t.Fatal("relative path was accepted")
	}
}

func linkWorkspace(t *testing.T) *State {
	t.Helper()
	s := New(nil, nil)
	s.Update(contracts.Snapshot{
		Projects: []contracts.Project{{ID: "project", Path: "/workspace"}},
		Sessions: []contracts.Session{
			{ID: "root", ProjectID: "project", CWD: "/workspace"},
			{ID: "child", ParentSessionID: "root", ProjectID: "project", CWD: "/workspace/child"},
			{ID: "unrelated", ProjectID: "project", CWD: "/elsewhere"},
		},
	})
	s.SwitchSession("root")
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestLinkSourceAncestryAndUpdates(t *testing.T) {
	s := linkWorkspace(t)
	s.snapshot.Sessions = append(s.snapshot.Sessions,
		contracts.Session{ID: "grandchild", ParentSessionID: "child", CWD: "/nested"},
		contracts.Session{ID: "cycle-a", ParentSessionID: "cycle-b"},
		contracts.Session{ID: "cycle-b", ParentSessionID: "cycle-a"},
		contracts.Session{ID: "orphan", ParentSessionID: "missing"},
	)
	for _, id := range []string{"root", "child", "grandchild"} {
		if !s.LinkSourceAvailable(id) {
			t.Fatalf("valid descendant %q was rejected", id)
		}
	}
	for _, id := range []string{"unrelated", "missing", "cycle-a", "orphan"} {
		if s.LinkSourceAvailable(id) {
			t.Fatalf("invalid source %q was accepted", id)
		}
	}
	s.snapshot.Sessions[1].Archived = true
	if s.LinkSourceAvailable("child") {
		t.Fatal("archived source remained available")
	}
	s.snapshot.Sessions[1].Archived = false
	s.snapshot.Sessions[1].CWD = "/changed"
	if root, err := s.LinkRoot("child"); err != nil || root != "/changed" {
		t.Fatalf("working directory update was not visible: %q, %v", root, err)
	}
	s.snapshot.Sessions[1].ParentSessionID = "unrelated"
	if s.LinkSourceAvailable("child") || s.LinkSourceAvailable("grandchild") {
		t.Fatal("reparented conversation retained access to the previous workspace")
	}
	s.Close()
	if s.LinkSourceAvailable("root") {
		t.Fatal("closed workspace still accepted links")
	}
}

func TestBrowserLauncherStartsNativeBlankTab(t *testing.T) {
	s := linkWorkspace(t)
	s.OpenSurface("browser")
	if s.TabCount() != 1 || s.ActiveKind() != "browser" {
		t.Fatal("browser did not open")
	}
	b := s.browsers[s.tabs[0].id]
	if b == nil || b.data.URL != "" || b.address.Peek() != "" || b.view != nil || b.data.Loading {
		t.Fatalf("blank browser loaded a site: %#v", b)
	}
	tt := ui.NewTester(s.View, 700, 500)
	if !tt.HasText("Open a website") {
		t.Fatal("native blank state missing")
	}
	if urls := tt.OpenedURLs(); len(urls) != 0 {
		t.Fatalf("blank browser opened URLs: %v", urls)
	}
	b.address.Set("https://example.com/docs")
	s.navigateBrowser(b)
	if b.data.URL != b.address.Peek() || b.data.Error != "" {
		t.Fatalf("explicit website navigation failed: %#v", b.data)
	}
}

func TestLinkFromChildRetainsSourceWithoutChangingRoot(t *testing.T) {
	s, core, root := projectLinks(t)
	if err := core.ForkSession(t.Context(), contracts.ForkSession{Action: contracts.ForkSideChat, SessionID: root.ID}); err != nil {
		t.Fatal(err)
	}
	s.Update(projectSnapshot(t, core))
	var child contracts.Session
	for _, session := range s.snapshot.Sessions {
		if session.ParentSessionID == root.ID && session.SideChat {
			child = session
			break
		}
	}
	if child.ID == "" {
		t.Fatal("side session not found")
	}
	path := writeWorkspaceFile(t, child.CWD, "说明.MARKDOWN", []byte("第一行\n你好 world"))
	if err := s.OpenLink(child.ID, "说明.MARKDOWN:2:3"); err != nil {
		t.Fatal(err)
	}
	d := s.documents[s.activeFile()]
	if d == nil || d.sourceSession != child.ID || s.scopeID != root.ID {
		t.Fatal("child link lost the source or changed the root")
	}
	requireSameFile(t, d.absolutePath, path)
	if d.preview || d.editor.Cursor() != len("第一行\n你好") || s.ActiveKind() != "file" {
		t.Fatalf("Unicode line/column did not reveal code: %#v", d)
	}
	if err := s.OpenLink(child.ID, "说明.MARKDOWN"); err != nil || !d.preview {
		t.Fatalf("Markdown did not default to preview: %v", err)
	}
	s.Update(s.snapshot)
	if d.deleted {
		t.Fatal("non-snapshot linked document marked deleted")
	}
	if err := s.OpenLink(child.ID, "https://example.com/path"); err != nil || s.ActiveKind() != "browser" || s.scopeID != root.ID {
		t.Fatalf("URL did not route to root workspace: %v", err)
	}
}

func TestLinksRejectUnrelatedOrMissingSources(t *testing.T) {
	s := linkWorkspace(t)
	for _, source := range []string{"unrelated", "missing"} {
		if err := s.OpenLink(source, "https://example.com"); err == nil {
			t.Errorf("accepted unrelated source %q", source)
		}
	}
	for _, raw := range []string{"javascript:alert(1)", "data:text/html,test", "mailto:user@example.com"} {
		if err := s.OpenLink("root", raw); err == nil {
			t.Errorf("accepted transcript destination %q", raw)
		}
	}
	if s.TabCount() != 0 {
		t.Fatal("invalid links opened a tab")
	}
}

func TestFailedLinkedFileReadDoesNotLeaveWorkspaceError(t *testing.T) {
	for _, failedPath := range []string{"设备清单.xlsx", "缺口说明.txt"} {
		t.Run(failedPath, func(t *testing.T) {
			s, _, session := projectLinks(t)
			err := s.OpenLink(session.ID, failedPath)
			if err == nil {
				t.Fatal("a missing file opened successfully")
			}
			tt := ui.NewTester(s.View, 700, 500)
			if s.Error != "" || tt.HasText(err.Error()) {
				t.Fatalf("failed read left a workspace banner: %q", s.Error)
			}
			const content = "安全感知能力缺口说明\n有效 UTF-8 正文"
			writeWorkspaceFile(t, session.CWD, "缺口说明.txt", []byte(content))
			if err := s.OpenLink(session.ID, "缺口说明.txt"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if d := s.documents[s.activeFile()]; d == nil || d.editor.Buffer.String() != content {
				t.Fatal("successful read did not open its UTF-8 contents")
			}
			if s.Error != "" || tt.HasText(err.Error()) {
				t.Fatalf("valid UTF-8 document still displays the previous read error: %q", s.Error)
			}
		})
	}
}

func TestSnapshotLinksResolveAgainstProjectAndPreviewDirectory(t *testing.T) {
	s := linkWorkspace(t)
	s.snapshot.Files = []contracts.File{
		{ID: "first", ProjectID: "project", Path: "child/docs/Readme.MD", Name: "Readme.MD", Content: "# Heading\n", Loaded: true, ReadOnly: true},
		{ID: "second", ProjectID: "project", Path: "child/next.markdown", Name: "next.markdown", Content: "# Next\n", Loaded: true, ReadOnly: true},
	}
	if err := s.OpenLink("child", "docs/Readme.MD"); err != nil {
		t.Fatal(err)
	}
	d := s.documents["first"]
	if d == nil || !d.preview || d.absolutePath != "/workspace/child/docs/Readme.MD" {
		t.Fatalf("relative child file resolved incorrectly: %#v", d)
	}
	if err := s.openPreviewLink(d, "../next.markdown", func(string) { t.Fatal("file opened externally") }); err != nil {
		t.Fatal(err)
	}
	if s.activeFile() != "second" || !s.documents["second"].preview {
		t.Fatal("preview relative link did not open native file")
	}
	opened := ""
	if err := s.openPreviewLink(d, "mailto:user@example.com", func(raw string) { opened = raw }); err != nil || !strings.HasPrefix(opened, "mailto:") {
		t.Fatalf("mail link failed: %q %v", opened, err)
	}
	if err := s.OpenLink("child", "missing.md"); err == nil || s.documents["missing.md"] != nil {
		t.Fatal("missing resource became an open document")
	}
}

func TestMarkdownPreviewNativeCodePreservesTabs(t *testing.T) {
	s := linkWorkspace(t)
	const code = "\tconsole.log('native tab');"
	s.snapshot.Files = []contracts.File{{
		ID: "code-guide", ProjectID: "project", Path: "guide.md", Name: "guide.md",
		Content: "```js\n" + code + "\n```", Loaded: true, ReadOnly: true,
	}}
	s.OpenFile("code-guide")
	tt := ui.NewTester(s.View, 700, 300)
	if !tt.HasText(code) {
		t.Fatalf("Markdown preview rewrote or lost the source tab: %v", tt.Texts())
	}
	if err := tt.Click("Copy code"); err != nil {
		t.Fatal(err)
	}
	if got := tt.Clipboard(); got != code+"\n" {
		t.Fatalf("Markdown preview code copied %q, want source tabs", got)
	}
}

func TestLinkedImageReadsManagedResource(t *testing.T) {
	s, _, session := projectLinks(t)
	writeWorkspaceFile(t, session.CWD, "image.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><rect width="20" height="20" fill="red"/></svg>`))
	if err := s.OpenLink(session.ID, "image.svg"); err != nil {
		t.Fatal(err)
	}
	d := s.documents[s.activeFile()]
	if d == nil || d.file.AssetRef == "" || d.image == nil || d.imageError != "" {
		t.Fatalf("managed linked image did not decode: %#v", d)
	}
}

func TestReopeningLinkedFilePreservesDraftAndRefreshesReadOnlyContent(t *testing.T) {
	s, core, session := projectLinks(t)
	writeWorkspaceFile(t, session.CWD, "notes.md", []byte("original"))
	if err := s.OpenLink(session.ID, "notes.md"); err != nil {
		t.Fatal(err)
	}
	d := s.documents[s.activeFile()]
	if d == nil || d.file.ReadOnly {
		t.Fatal("did not open an editable project file")
	}
	d.editor.Buffer.Set("draft")
	if err := s.OpenLink(session.ID, "notes.md"); err != nil || d.editor.Buffer.String() != "draft" || d.conflict != nil {
		t.Fatal("reopening unchanged file replaced an unsaved draft")
	}
	writeWorkspaceFile(t, session.CWD, "notes.md", []byte("external change"))
	if err := s.OpenLink(session.ID, "notes.md"); err != nil || d.editor.Buffer.String() != "draft" || d.conflict == nil {
		t.Fatal("reopening changed file did not preserve draft and conflict")
	}
	outside := standaloneSession(t, core, "separate")
	s.Update(projectSnapshot(t, core))
	s.SwitchSession(outside.ID)
	writeWorkspaceFile(t, outside.CWD, "notes.md", []byte("read only"))
	if err := s.OpenLink(outside.ID, "notes.md"); err != nil {
		t.Fatal(err)
	}
	readonly := s.documents[s.activeFile()]
	if readonly == nil || !readonly.file.ReadOnly {
		t.Fatal("standalone link should be read-only")
	}
	writeWorkspaceFile(t, outside.CWD, "notes.md", []byte("external change"))
	if err := s.OpenLink(outside.ID, "notes.md"); err != nil || readonly.editor.Buffer.String() != "external change" {
		t.Fatalf("read-only file did not refresh: %v", err)
	}
}

func TestConflictReloadWorksForLinkedFileOutsideSnapshot(t *testing.T) {
	s, _, session := projectLinks(t)
	writeWorkspaceFile(t, session.CWD, "notes.go", []byte("original"))
	if err := s.OpenLink(session.ID, "notes.go"); err != nil {
		t.Fatal(err)
	}
	d := s.documents[s.activeFile()]
	if d == nil || !d.linked || d.file.ReadOnly {
		t.Fatal("missing editable linked document outside snapshot")
	}
	d.editor.Buffer.Set("my edit")
	writeWorkspaceFile(t, session.CWD, "notes.go", []byte("external edit"))
	if err := s.OpenLink(session.ID, "notes.go"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(s.View, 360, 600)
	for _, label := range []string{"Reload…", "Discard and reload"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	if d.conflict != nil || d.editor.Buffer.Modified() || d.editor.Buffer.String() != "external edit" {
		t.Fatalf("linked document still shows %q", d.editor.Buffer.String())
	}
}

func TestPreviewUsesSharedNativeLinksAndCrossDocumentAnchor(t *testing.T) {
	s := linkWorkspace(t)
	s.snapshot.Files = []contracts.File{
		{ID: "guide", ProjectID: "project", Path: "docs/guide.md", Name: "guide.md", Content: "[Website](https://example.com)\n\n[Next](next.md#destination)", Loaded: true, ReadOnly: true},
		{ID: "next", ProjectID: "project", Path: "docs/next.md", Name: "next.md", Content: "# Destination\n\nText", Loaded: true, ReadOnly: true},
	}
	var openedExternal string
	s.OnLinkConfig = func(source, documentPath string) linkui.Config {
		return linkui.Config{
			Internal: func() bool { return false },
			Resolve: func(raw string) (linkui.Destination, bool) {
				target, err := linktarget.ParsePreview(raw, documentPath)
				return linkui.Destination{Raw: raw, Kind: target.Kind, Tooltip: target.Path + target.URL}, err == nil && target.Kind != linktarget.Anchor
			},
			Open: func(raw string) {
				if err := s.OpenPreviewLink(source, documentPath, raw); err != nil {
					t.Error(err)
				}
			},
			OpenExternal: func(raw string) { openedExternal = raw },
		}
	}
	if err := s.OpenLink("root", "docs/guide.md"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(s.View, 700, 500)
	// The paragraph label covers its full width; activate visible glyphs.
	website, ok := tt.Find("Website")
	if !ok {
		t.Fatal("website link is missing")
	}
	tt.ClickAt(ui.Point{X: website.X + 10, Y: website.Y + website.H/2})
	if openedExternal != "https://example.com" || s.ActiveKind() != "file" || len(tt.OpenedURLs()) != 0 {
		t.Fatalf("preview bypassed shared external policy: external=%q kind=%q urls=%v", openedExternal, s.ActiveKind(), tt.OpenedURLs())
	}
	nextLink, ok := tt.Find("Next")
	if !ok {
		t.Fatal("document link is missing")
	}
	tt.ClickAt(ui.Point{X: nextLink.X + 10, Y: nextLink.Y + nextLink.H/2})
	next := s.documents["next"]
	if next == nil || !next.preview || next.anchorRequest().Peek().anchor != "destination" || next.anchorRequest().Peek().sequence == 0 {
		t.Fatalf("cross-document anchor not retained: %#v", next)
	}
}

func TestPreviewSelectionCopiesOriginalFilePathAcrossParagraphs(t *testing.T) {
	s := linkWorkspace(t)
	const source = "Read `next.md:9` then [website](https://example.com).\n\nSecond paragraph."
	s.snapshot.Files = []contracts.File{
		{ID: "guide", ProjectID: "project", Path: "docs/guide.md", Name: "guide.md", Content: source, Loaded: true, ReadOnly: true},
	}
	s.OnLinkConfig = func(_, documentPath string) linkui.Config {
		return linkui.Config{Internal: func() bool { return true }, Resolve: func(raw string) (linkui.Destination, bool) {
			target, err := linktarget.ParsePreview(raw, documentPath)
			return linkui.Destination{Raw: raw, Kind: target.Kind, KnownFile: target.Kind == linktarget.File, Label: "next.md"}, err == nil
		}}
	}
	if err := s.OpenLink("root", "docs/guide.md"); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(s.View, 700, 500)
	file, ok := tt.Find("next.md")
	if !ok {
		t.Fatal("automatic basename link is missing")
	}
	tt.Press(ui.Point{X: file.X + 1, Y: file.Y + file.H/2}, 0)
	tt.MoveTo(ui.Point{X: file.X + file.W - 1, Y: file.Y + file.H/2})
	tt.Release(ui.Point{X: file.X + file.W - 1, Y: file.Y + file.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "next.md:9" {
		t.Fatalf("file label copied %q", tt.Clipboard())
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Key(ui.Cmd, ui.KeyC)
	if tt.Clipboard() != "Read next.md:9 then website.\nSecond paragraph." {
		t.Fatalf("cross-paragraph selection copied %q", tt.Clipboard())
	}
	md, err := tt.ClipboardData().Read(transfer.Markdown)
	if err != nil || string(md) != source {
		t.Fatalf("Markdown clipboard=%q error=%v", md, err)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if tt.Clipboard() != source {
		t.Fatalf("Copy as Markdown copied %q", tt.Clipboard())
	}
}

func linkedSVG(t *testing.T, core *gcodehost.Host, session contracts.Session, width int) contracts.LinkedFileResult {
	t.Helper()
	source := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d"/>`, width, width)
	writeWorkspaceFile(t, session.CWD, "image.svg", []byte(source))
	result, err := core.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: session.ID, Path: "image.svg"})
	if err != nil {
		t.Fatal(err)
	}
	if result.File.Kind != "image" || result.File.AssetRef == "" {
		t.Fatal("missing managed SVG resource")
	}
	return result
}

func TestDocumentImageIgnoresOlderReadCompletingLast(t *testing.T) {
	s, core, session := projectLinks(t)
	old := linkedSVG(t, core, session, 10)
	s.openDocument(old.File, session.ID, old.AbsolutePath, true)
	d := s.documents[old.File.ID]
	readOld, finishOld := s.documentImageRequest(d)
	current := linkedSVG(t, core, session, 40)
	d.file = current.File
	readNew, finishNew := s.documentImageRequest(d)
	finishNew(readNew(t.Context()))
	newImage := d.image
	svg, ok := newImage.(*ui.SVG)
	if !ok {
		t.Fatalf("new image did not decode: %q", d.imageError)
	}
	if width, _ := svg.Size(); width != 40 {
		t.Fatalf("new image width %v", width)
	}
	data, err := readOld(t.Context())
	if err != nil || !strings.Contains(string(data), "width=\"10\"") {
		t.Fatalf("old read lost its original resource: %v", err)
	}
	finishOld(data, err)
	finishOld(nil, fmt.Errorf("obsolete read failed"))
	if d.image != newImage || d.imageError != "" {
		t.Fatal("old image read replaced newer image or error")
	}
}

func TestImageRefreshWithSnapshotAndLinkedReadInEitherOrder(t *testing.T) {
	for _, snapshotFirst := range []bool{true, false} {
		for _, versionChanged := range []bool{true, false} {
			t.Run(fmt.Sprintf("snapshot-first=%t/version-changed=%t", snapshotFirst, versionChanged), func(t *testing.T) {
				s, core, session := projectLinks(t)
				oldFile := linkedSVG(t, core, session, 10).File
				newFile := linkedSVG(t, core, session, 40).File
				if oldFile.ID != newFile.ID || oldFile.AssetRef == newFile.AssetRef || oldFile.Version == newFile.Version {
					t.Fatal("expected new image bytes at the same path")
				}
				if !versionChanged {
					oldFile.Version = newFile.Version
				}
				s.snapshot.Files = []contracts.File{oldFile}
				s.OpenFile(oldFile.ID)
				d := s.documents[oldFile.ID]
				assertWidth := func(want float32) {
					t.Helper()
					svg, ok := d.image.(*ui.SVG)
					if !ok {
						t.Fatalf("image did not decode: error=%q", d.imageError)
					}
					width, _ := svg.Size()
					if width != want {
						t.Fatalf("image width=%v, want=%v", width, want)
					}
				}
				assertWidth(10)
				d.imageError = "obsolete image error"
				snapshot := s.snapshot
				snapshot.Files = []contracts.File{newFile}
				reopen := func() {
					if err := s.OpenLink(session.ID, "image.svg"); err != nil {
						t.Fatal(err)
					}
				}
				if snapshotFirst {
					s.Update(snapshot)
					assertWidth(40)
					reopen()
				} else {
					reopen()
					assertWidth(40)
					s.Update(snapshot)
				}
				assertWidth(40)
				if d.imageError != "" || d.file.AssetRef != newFile.AssetRef {
					t.Fatalf("image resource did not refresh: file=%#v error=%q", d.file, d.imageError)
				}
			})
		}
	}
}

func TestSameVersionFileRestorationRefreshesMetadataAndPreservesDraft(t *testing.T) {
	for _, dirty := range []bool{false, true} {
		t.Run(fmt.Sprintf("dirty=%t", dirty), func(t *testing.T) {
			s := linkWorkspace(t)
			file := contracts.File{ID: "notes", ProjectID: "project", Path: "notes.md", Name: "notes.md",
				Kind: "file", Content: "accepted baseline", Version: 7, Loaded: true}
			s.snapshot.Files = []contracts.File{file}
			s.OpenFile(file.ID)
			d := s.documents[file.ID]
			if dirty {
				d.editor.Buffer.Set("unsaved draft")
				d.conflict = &file
			}
			deleted := s.snapshot
			deleted.Files = nil
			s.Update(deleted)
			if !d.deleted || !d.file.ReadOnly {
				t.Fatal("deleted document did not become read-only")
			}
			restored := s.snapshot
			restored.Files = []contracts.File{file}
			s.Update(restored)
			if d.deleted || d.file.ReadOnly || d.editor.ReadOnly || !d.file.Loaded {
				t.Fatalf("same-version restored metadata is stale: %#v", d.file)
			}
			want := file.Content
			if dirty {
				want = "unsaved draft"
			}
			if d.editor.Buffer.String() != want || d.editor.Buffer.Modified() != dirty || (d.conflict != nil) != dirty {
				t.Fatal("metadata update changed the buffer, saved status, or conflict")
			}
			if d.file.Content != file.Content || d.file.Version != file.Version {
				t.Fatal("metadata update changed the accepted edit baseline")
			}
			// Loading and access metadata can also change without a new version.
			metadata := file
			metadata.Loaded, metadata.ReadOnly, metadata.Name = false, true, "renamed.md"
			restored.Files = []contracts.File{metadata}
			s.Update(restored)
			if d.file.Loaded || !d.file.ReadOnly || !d.editor.ReadOnly || d.file.Name != metadata.Name || d.editor.Label != metadata.Name {
				t.Fatal("same-version metadata was ignored")
			}
			if d.editor.Buffer.String() != want || d.file.Content != file.Content || d.file.Version != file.Version || (d.conflict != nil) != dirty {
				t.Fatal("access metadata discarded the edit baseline or draft")
			}
		})
	}
}
