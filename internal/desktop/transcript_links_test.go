package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"os"
	"path/filepath"
)

func linkTestApp(t *testing.T) *App {
	t.Helper()
	a := openProjectFiles(t, map[string]string{
		"guide.MARKDOWN": "# Guide\n\nNative preview.",
		"note.md":        "# Root",
		"child/note.md":  "# Child",
	})
	desktopExecute(t, a.service, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: filepath.Join(a.state.Projects[0].Path, "child"), Name: "Child"}})
	state := desktopSnapshot(t, a.service)
	addDesktopSession(t, a, state.Projects[1].ID, "Child conversation")
	root := addDesktopSession(t, a, a.projectID, "Root conversation")
	a.selectSession(root)
	a.state.Sessions[1].ParentSessionID = root
	a.workspace.Update(a.state)
	return a
}

func linkMessageTester(t *testing.T, a *App, message contracts.Message, dark bool) *ui.Tester {
	t.Helper()
	a.palette = design.Palette("gcode", dark)
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		a.openURL = c.OpenURL
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Selectable().Children(func() { a.transcriptMessageForTest(message) })
	}, 680, 500)
	tt.Frame()
	return tt
}

func TestTranscriptLinksShareFileRoutingAcrossRenderers(t *testing.T) {
	for _, scene := range []struct{ name, role, text, label string }{
		{"ordinary", "assistant", "Read [guide](guide.MARKDOWN).", "guide"},
		{"math", "assistant", `Use \(x^2\), then [guide](guide.MARKDOWN).`, "guide"},
		{"reference", "user", "Use [review](gcode://command/review), then [guide](guide.MARKDOWN).", "guide"},
		{"table", "assistant", "| File |\n|---|\n| Read [guide](guide.MARKDOWN) |", "guide"},
		{"table code path", "assistant", "| File |\n|---|\n| `child/note.md:1` |", "child/note.md:1"},
	} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%t", scene.name, dark), func(t *testing.T) {
				a := linkTestApp(t)
				a.draft = "Keep central draft"
				m := contracts.Message{ID: "links", SessionID: a.sessionID, Role: scene.role, Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: scene.text}}}
				tt := linkMessageTester(t, a, m, dark)
				node, ok := tt.AccessByRole(ui.RoleLink, scene.label)
				if !ok {
					t.Fatalf("missing link %q in %v", scene.label, tt.Texts())
				}
				tt.ClickAt(node.Bounds.Center())
				if a.workspace.ActiveKind() != "file" {
					t.Errorf("before manual open %s", a.workspace.ActiveKind())
					t.Logf("direct command: %v", a.workspace.OpenLink(a.sessionID, scene.label))
				}
				if a.workspace.ActiveKind() != "file" || a.workspace.TabCount() != 1 || a.errorText != "" {
					t.Fatalf("link did not open native file: kind=%s error=%s", a.workspace.ActiveKind(), a.errorText)
				}
				if a.sessionID != a.state.Sessions[0].ID || a.draft != "Keep central draft" || !a.right {
					t.Fatal("file link changed central conversation or did not reveal the side pane")
				}
				if urls := tt.OpenedURLs(); len(urls) != 0 {
					t.Fatalf("file link leaked to the system opener: %v", urls)
				}
			})
		}
	}
}

func TestTranscriptTableZoomKeepsSourceForHeaderAndBody(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := linkTestApp(t)
			child := a.state.Sessions[1]
			const table = "| [header note](note.md) |\n|---|\n| [body note](note.md) |"
			m := contracts.Message{ID: "child-table", SessionID: child.ID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "table", Kind: "text", Text: table}}}
			tt := linkMessageTester(t, a, m, dark)
			defer tt.Close()
			check := func() {
				t.Helper()
				for _, label := range []string{"header note", "body note"} {
					if err := rightClickAccessible(tt, ui.RoleLink, label); err != nil {
						t.Fatal(err)
					}
					if err := tt.ChooseMenuItem("Copy path"); err != nil {
						t.Fatal(err)
					}
					want := filepath.ToSlash(filepath.Join(child.CWD, "note.md"))
					if tt.Clipboard() != want {
						t.Fatalf("%s copied %q, want %q", label, tt.Clipboard(), want)
					}
					if err := rightClickAccessible(tt, ui.RoleLink, label); err != nil {
						t.Fatal(err)
					}
					if err := tt.ChooseMenuItem("Open in GCode"); err != nil {
						t.Fatal(err)
					}
					tabs, selected := a.workspace.Tabs()
					if len(tabs) != 1 || selected != 0 || tabs[0].ID != child.ProjectID+":note.md" {
						t.Fatalf("%s opened %+v, toast %q", label, tabs, a.latestToast().message)
					}
					view := ui.NewTester(a.workspace.View, 620, 400)
					if !view.HasText("Child") || view.HasText("Root") {
						t.Fatalf("%s opened wrong content: %v", label, view.Texts())
					}
					view.Close()
					a.workspace.CloseActive()
				}
			}
			check()
			frame, ok := tt.Find("Table frame")
			if !ok {
				t.Fatal("table not mounted")
			}
			tt.MoveTo(ui.Point{X: frame.X + frame.W/2, Y: frame.Y + frame.H/2})
			if err := tt.Click("Zoom in"); err != nil {
				t.Fatal(err)
			}
			for _, width := range []float32{680, 360, 900} {
				tt.Resize(width, 500)
				tt.Frame()
				if _, ok := tt.Find("Table preview header"); !ok {
					t.Fatal("missing fixed preview header")
				}
				check()
			}
			if err := tt.Click("Close table preview"); err != nil {
				t.Fatal(err)
			}
			check()
		})
	}
}

func TestTranscriptDriveLinkAfterUnmatchedTick(t *testing.T) {
	a := openProjectFiles(t, map[string]string{"My Project/a.go": "package sample"})
	a.selectSession(a.state.Sessions[0].ID)
	path := filepath.ToSlash(filepath.Join(a.state.Projects[0].Path, "My Project/a.go"))
	if filepath.VolumeName(path) == "" {
		t.Skip("opening a real drive path requires a Windows volume")
	}
	for _, role := range []string{"user", "assistant"} {
		m := contracts.Message{ID: role, SessionID: a.sessionID, Role: role, Blocks: []contracts.Block{
			{ID: "text", Kind: "text", Text: "literal `\n\n[读](" + path + ")"},
		}}
		tt := linkMessageTester(t, a, m, false)
		link, ok := tt.AccessByRole(ui.RoleLink, "读")
		if !ok || link.Description != path {
			t.Fatalf("%s lost path %q: %+v", role, path, link)
		}
		tt.ClickAt(link.Bounds.Center())
		if !a.workspace.HoldsTab("file", a.projectID+":My Project/a.go") {
			t.Fatalf("%s did not open %q, tabs %v, toast %q", role, path, workspaceTabs(a.workspace), a.latestToast().message)
		}
		a.workspace.CloseActive()
		tt.Close()
	}
	if _, ok := a.linkConfig(a.sessionID, path, nil).Resolve(path); ok {
		t.Fatal("document preview accepted an absolute chat link")
	}
}

func TestNativeMarkdownLinkMenusRetainSourceConversation(t *testing.T) {
	for _, source := range []struct{ name, text string }{
		{"html", "[native guide](guide.MARKDOWN) <b>details</b>"},
		{"image", "[native guide](guide.MARKDOWN) ![picture](missing.png)"},
		{"footnote", "[native guide](guide.MARKDOWN) [^note]\n\n[^note]: Details"},
	} {
		for _, role := range []string{"assistant", "user"} {
			t.Run(source.name+"/"+role, func(t *testing.T) {
				a := linkTestApp(t)
				message := contracts.Message{ID: "native-menu", SessionID: a.state.Sessions[0].ID, Role: role,
					Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: source.text}}}
				tt := linkMessageTester(t, a, message, false)
				if err := rightClickAccessible(tt, ui.RoleLink, "native guide"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("Copy path"); err != nil {
					t.Fatal(err)
				}
				if tt.Clipboard() != filepath.ToSlash(a.state.Projects[0].Path)+"/guide.MARKDOWN" {
					t.Fatalf("native menu copied wrong source path: %q", tt.Clipboard())
				}
				if err := rightClickAccessible(tt, ui.RoleLink, "native guide"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("Open in GCode"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "file" || a.sessionID != a.state.Sessions[0].ID {
					t.Fatal("native link menu changed the source conversation or failed to open its file")
				}
			})
		}
	}
}

func TestConversationTranscriptFileLinkContextMenu(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			firstID := a.state.Sessions[0].ID
			a.selectSession(firstID)
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == firstID {
					a.state.Sessions[i].CWD = "D:/projects/GCode"
				}
			}
			a.workspace.Update(a.state)
			a.state.Settings.Appearance.Mode = mode
			a.state.Settings.Appearance.ReduceMotion = true
			const apk = "D:/projects/GCode/build/mobile/cf9972c0/android/gcode-0.0.10.apk"
			links := []struct{ label, raw, path string }{
				{"GCode APK", apk, apk},
				{"打开 GCode 0.0.10 APK", "/" + apk, apk},
				{"源码反斜杠路径", `D:\projects\Sample App\target.go:82:5`, "D:/projects/Sample App/target.go:82:5"},
				{"源码斜杠路径", "/D:/projects/Sample App/target.go#L82C5", "D:/projects/Sample App/target.go:82:5"},
				{"当前会话相对路径", "internal/linktarget/target.go:82", "D:/projects/GCode/internal/linktarget/target.go:82"},
			}
			var text strings.Builder
			for _, link := range links {
				fmt.Fprintf(&text, "[%s](%s)\n\n", link.label, link.raw)
			}
			a.state.Messages[a.sessionID] = []contracts.Message{{ID: "file-link", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: text.String()}}}}
			a.state.Revision++
			a.draft = "Keep this draft"
			tt := ui.NewTester(a.View, 900, 700)
			for _, link := range links {
				if err := rightClickAccessible(tt, ui.RoleLink, link.label); err != nil {
					t.Fatal(err)
				}
				if menu := tt.Menu(); !slices.Contains(menu, "Copy path") || !slices.Contains(menu, "Show in folder") {
					t.Fatalf("%q shows %v, want file actions", link.label, menu)
				}
				if err := tt.ChooseMenuItem("Copy path"); err != nil {
					t.Fatal(err)
				}
				if tt.Clipboard() != link.path || a.draft != "Keep this draft" {
					t.Fatalf("right-click affected the wrong target: path=%q draft=%q", tt.Clipboard(), a.draft)
				}
			}
		})
	}
}

func TestUnresolvedTranscriptFileLinksExplainFailure(t *testing.T) {
	const invalidPath = "../secret.txt:12"
	const link = "[broken file](" + invalidPath + ")"
	for _, scene := range []struct{ name, role, text string }{
		{"ordinary", "assistant", "Read " + link},
		{"math", "assistant", `Use \(x^2\), then read ` + link},
		{"reference", "user", "Use [review](gcode://command/review), then read " + link},
		{"table", "assistant", "| File |\n|---|\n| " + link + " |"},
		{"native", "assistant", link + " <b>details</b>"},
	} {
		t.Run(scene.name, func(t *testing.T) {
			a := linkTestApp(t)
			a.state.Settings.General.Language = "zh-CN"
			message := contracts.Message{ID: "unresolved", SessionID: a.sessionID, Role: scene.role,
				Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: scene.text}}}
			tt := linkMessageTester(t, a, message, false)
			target, ok := tt.AccessByRole(ui.RoleLink, "broken file")
			if !ok {
				t.Fatal("missing file link")
			}
			tt.ClickAt(ui.Point{X: target.Bounds.X + target.Bounds.W/2, Y: target.Bounds.Y + target.Bounds.H/2})
			const wantToast = "无法打开链接。对话里的文件链接不能包含 . 或 .. 路径段。"
			if a.latestToast().message != wantToast || a.latestToast().kind != toastError {
				t.Fatalf("click feedback = %q", a.latestToast().message)
			}
			if err := rightClickAccessible(tt, ui.RoleLink, "broken file"); err != nil {
				t.Fatal(err)
			}
			if menu := tt.Menu(); slices.Contains(menu, "Show in folder") || slices.Contains(menu, "Open in default app") {
				t.Fatalf("unresolved link offers system file actions: %v", menu)
			}
			if err := tt.ChooseMenuItem("Copy link address"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != invalidPath || a.workspace.TabCount() != 0 || len(tt.OpenedURLs()) != 0 {
				t.Fatalf("unresolved link changed navigation or lost its address: clipboard=%q", tt.Clipboard())
			}
		})
	}
}

func TestTranscriptGeneratedFileWithoutProjectHasActions(t *testing.T) {
	const filename = "巴中市城乡供水一体化管理平台_平台与设备清单.xlsx"
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := testApp(t)
			id := addDesktopSession(t, a, "", "Generated files")
			a.selectSession(id)
			absolute := filepath.ToSlash(filepath.Join(t.TempDir(), filename))
			if err := os.WriteFile(absolute, []byte("generated"), 0600); err != nil {
				t.Fatal(err)
			}
			message := contracts.Message{ID: "generated-file", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "generated-path", Kind: "text", Text: "Excel 已生成：\n\n**`" + absolute + "`**"}}}
			tt := linkMessageTester(t, a, message, dark)
			link, ok := tt.AccessByRole(ui.RoleLink, filename)
			if !ok || !link.Focusable || link.Description != absolute {
				t.Fatalf("generated file did not expose its accessible link: %+v", link)
			}
			tt.RightClickAt(ui.Point{X: link.Bounds.X + link.Bounds.W/2, Y: link.Bounds.Y + link.Bounds.H/2})
			for _, label := range []string{"Copy path", "Open in default app", "Show in folder"} {
				found := false
				for _, item := range tt.Menu() {
					found = found || item == label
				}
				if !found {
					t.Fatalf("missing generated file action %q: %v", label, tt.Menu())
				}
			}
			if err := tt.ChooseMenuItem("Copy path"); err != nil {
				t.Fatal(err)
			}
			if tt.Clipboard() != absolute {
				t.Fatalf("copied generated path=%q", tt.Clipboard())
			}
		})
	}
}

func TestTranscriptURLDefaultsToSideBrowserAndRejectsInvalidDestinations(t *testing.T) {
	for _, raw := range []string{"https://example.com/docs", "https://user:pass@example.com", "javascript:alert(1)", "https://example.com/%zz"} {
		t.Run(raw, func(t *testing.T) {
			a := linkTestApp(t)
			m := contracts.Message{ID: "web", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: "Visit [website](<" + raw + ">)"}}}
			tt := linkMessageTester(t, a, m, false)
			_ = tt.Click("website")
			if len(tt.OpenedURLs()) != 0 {
				t.Fatal("model URL escaped the internal link policy")
			}
			if raw == "https://example.com/docs" {
				if a.workspace.ActiveKind() != "browser" || !a.right {
					t.Fatal("valid URL did not open the browser pane")
				}
			} else if a.workspace.TabCount() != 0 {
				t.Fatal("invalid URL created a browser tab")
			}
		})
	}
}

func TestTranscriptSourceRemainsBoundAfterAnotherPaneBuilds(t *testing.T) {
	a := linkTestApp(t)
	messages := []contracts.Message{
		{ID: "root", SessionID: a.state.Sessions[0].ID, Role: "assistant", Blocks: []contracts.Block{{ID: "root-text", Kind: "text", Text: "Read [root note](note.md)"}}},
		{ID: "child", SessionID: a.state.Sessions[1].ID, Role: "assistant", Blocks: []contracts.Block{{ID: "child-text", Kind: "text", Text: "Read [child note](note.md)"}}},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		a.openURL = c.OpenURL
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for _, message := range messages {
				a.transcriptMessageForTest(message)
			}
		})
	}, 760, 500)
	if err := tt.Click("root note"); err != nil {
		t.Fatal(err)
	}
	tabs, selected := a.workspace.Tabs()
	if len(tabs) != 1 || selected != 0 {
		t.Fatalf("root link did not open exactly one tab: %+v", tabs)
	}
	rootFile := ""
	for _, file := range a.state.Files {
		if file.ProjectID == a.projectID && file.Path == "note.md" {
			rootFile = file.ID
		}
	}
	if rootFile == "" || tabs[0].ID != rootFile {
		t.Fatalf("opened %q instead of %q", tabs[0].ID, rootFile)
	}
	if err := tt.Click("child note"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.TabCount() != 2 || a.sessionID != a.state.Sessions[0].ID {
		t.Fatal("child link did not preserve source/root ownership")
	}
}

func TestLinkResolutionDisambiguatesKnownFilesAndProtectsRemoteSystemActions(t *testing.T) {
	a := linkTestApp(t)
	config := a.linkConfig(a.state.Sessions[0].ID, "", nil)
	destination, ok := config.Resolve("note.md")
	if !ok || !destination.KnownFile || destination.Label != filepath.Base(a.state.Projects[0].Path)+"/note.md" {
		t.Fatalf("ambiguous file label: %+v", destination)
	}
	destination, ok = config.Resolve("guide.MARKDOWN:2:3")
	if !ok || destination.Tooltip != filepath.ToSlash(a.state.Projects[0].Path)+"/guide.MARKDOWN:2:3" || !destination.Local {
		t.Fatalf("missing full target/position: %+v", destination)
	}
	a.state.Runtime = &contracts.RuntimeInfo{Remote: true}
	destination, ok = config.Resolve("guide.MARKDOWN")
	if !ok || destination.Local {
		t.Fatal("remote file advertised local shell actions")
	}
	a.workspace.SwitchSession(a.state.Sessions[2].ID)
	if _, ok := config.Resolve("https://example.com/docs"); ok {
		t.Fatal("stale link remained active after changing root conversation")
	}
}

func TestKnownInlineCodeBecomesFileLinkWhileUnknownCodeRemainsCode(t *testing.T) {
	a := linkTestApp(t)
	m := contracts.Message{ID: "inline", SessionID: a.sessionID, Role: "assistant", Blocks: []contracts.Block{
		{ID: "code", Kind: "text", Text: "Read `guide.MARKDOWN` then run `unknown()`."},
	}}
	tt := linkMessageTester(t, a, m, false)
	if !tt.HasText("unknown()") {
		t.Fatal("ordinary code was lost")
	}
	if err := tt.Click("guide.MARKDOWN"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.ActiveKind() != "file" {
		t.Fatal("known inline path did not become a file link")
	}
	if strings.Contains(a.errorText, "unknown") {
		t.Fatal("ordinary code was treated as a link")
	}
}

func TestTranscriptRelativeLineLinkOpensFileOutsideProjectIndex(t *testing.T) {
	const relative = "docs/backend-file-worktree-safety.md"

	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := linkTestApp(t)
			root := filepath.ToSlash(a.state.Projects[0].Path)
			file := filepath.Join(root, relative)
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("Worktree content"), 0600); err != nil {
				t.Fatal(err)
			}
			raw := relative + ":1"
			target, ok := a.linkConfig(a.sessionID, "", nil).Resolve(raw)
			if !ok || target.KnownFile || target.Tooltip != root+"/"+raw {
				t.Fatalf("expected unindexed worktree path with line number, got %+v", target)
			}
			m := contracts.Message{ID: "worktree", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: "See `" + raw + "`."}}}
			tt := linkMessageTester(t, a, m, dark)
			if err := tt.Click(target.Label); err != nil {
				t.Fatal(err)
			}
			result, err := a.service.(contracts.LinkedFileService).ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: a.sessionID, Path: relative})
			if err != nil {
				t.Fatal(err)
			}
			if result.File.Content != "Worktree content" || !a.workspace.HoldsTab("file", result.File.ID) || a.workspace.ActiveKind() != "file" {
				t.Fatalf("relative file not opened in source session: %+v", result)
			}

		})
	}
}

func TestTranscriptFileLabelSelectionCopiesOriginalPath(t *testing.T) {

	for _, role := range []string{"assistant", "user"} {
		t.Run(role, func(t *testing.T) {
			a := linkTestApp(t)
			source := "Read `" + filepath.ToSlash(a.state.Projects[0].Path) + "/guide.MARKDOWN` then [reference](https://example.com)."
			m := contracts.Message{ID: "copy", SessionID: a.sessionID, Role: role, Blocks: []contracts.Block{
				{ID: "copy-body", Kind: "text", Text: source},
			}}
			tt := linkMessageTester(t, a, m, false)
			file, ok := tt.Find("guide.MARKDOWN")
			if !ok {
				t.Fatal("known file label is missing")
			}
			tt.Press(ui.Point{X: file.X + 1, Y: file.Y + file.H/2}, 0)
			tt.MoveTo(ui.Point{X: file.X + file.W - 1, Y: file.Y + file.H/2})
			tt.Release(ui.Point{X: file.X + file.W - 1, Y: file.Y + file.H/2})
			tt.Key(ui.Cmd, ui.KeyC)
			if tt.Clipboard() != filepath.ToSlash(a.state.Projects[0].Path)+"/guide.MARKDOWN" || a.workspace.TabCount() != 0 {
				t.Fatalf("drag selection opened a file or lost its original path: tabs=%d copied=%q", a.workspace.TabCount(), tt.Clipboard())
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
			// The assistant's selectable scope also contains its timestamp.
			if !strings.HasPrefix(tt.Clipboard(), source) {
				t.Fatalf("whole paragraph Markdown copy=%q", tt.Clipboard())
			}
		})
	}
}
