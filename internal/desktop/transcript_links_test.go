package desktop

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workbench"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func linkTestApp(t *testing.T) *App {
	t.Helper()
	a := testApp(t, "default")
	a.state.Projects = []contracts.Project{{ID: "links", Path: "/workspace", Name: "Links"}}
	a.state.Sessions = []contracts.Session{
		{ID: "root-links", ProjectID: "links", CWD: "/workspace"},
		{ID: "child-links", ParentSessionID: "root-links", ProjectID: "links", CWD: "/workspace/child"},
		{ID: "other-links", ProjectID: "links", CWD: "/other"},
	}
	a.state.Files = []contracts.File{
		{ID: "guide", ProjectID: "links", Path: "guide.MARKDOWN", Name: "guide.MARKDOWN", Kind: "file", Loaded: true, Content: "# Guide\n\nNative preview."},
		{ID: "root-note", ProjectID: "links", Path: "note.md", Name: "note.md", Kind: "file", Loaded: true, Content: "# Root"},
		{ID: "child-note", ProjectID: "links", Path: "child/note.md", Name: "note.md", Kind: "file", Loaded: true, Content: "# Child"},
	}
	a.sessionID, a.projectID = "root-links", "links"
	a.workspace.ProjectID = a.projectID
	a.workspace.Update(a.state)
	a.workspace.SwitchSession(a.sessionID)
	return a
}

func linkMessageTester(t *testing.T, a *App, message contracts.Message, dark bool) *ui.Tester {
	t.Helper()
	a.palette = design.Palette("gcode", dark)
	return ui.NewTester(func() {
		c := ui.Current()
		c.DisableAnimations()
		c.SetTheme(a.palette.UI())
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		a.services = c.Services()
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Selectable().Children(func() { a.transcriptMessageForTest(message) })
	}, 680, 500)
}

func TestTranscriptLinksShareFileRoutingAcrossRenderers(t *testing.T) {
	for _, scene := range []struct{ name, role, text string }{
		{"ordinary", "assistant", "Read [guide](guide.MARKDOWN)."},
		{"math", "assistant", `Use \(x^2\), then [guide](guide.MARKDOWN).`},
		{"reference", "user", "Use [review](gcode://command/review), then [guide](guide.MARKDOWN)."},
		{"table", "assistant", "| File |\n|---|\n| Read [guide](guide.MARKDOWN) |"},
	} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/dark=%t", scene.name, dark), func(t *testing.T) {
				a := linkTestApp(t)
				a.draft = "Keep central draft"
				m := contracts.Message{ID: "links", SessionID: a.sessionID, Role: scene.role, Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: scene.text}}}
				tt := linkMessageTester(t, a, m, dark)
				if err := tt.Click("guide"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "file" || a.workspace.TabCount() != 1 || a.errorText != "" {
					t.Fatalf("link did not open native file: kind=%s error=%s", a.workspace.ActiveKind(), a.errorText)
				}
				if a.sessionID != "root-links" || a.draft != "Keep central draft" || !a.right {
					t.Fatal("file link changed central conversation or did not reveal the side pane")
				}
				if urls := tt.OpenedURLs(); len(urls) != 0 {
					t.Fatalf("file link leaked to the system opener: %v", urls)
				}
			})
		}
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
				message := contracts.Message{ID: "native-menu", SessionID: "root-links", Role: role,
					Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: source.text}}}
				tt := linkMessageTester(t, a, message, false)
				if err := tt.RightClick("native guide"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("Copy path"); err != nil {
					t.Fatal(err)
				}
				if tt.Clipboard() != "/workspace/guide.MARKDOWN" {
					t.Fatalf("native menu copied wrong source path: %q", tt.Clipboard())
				}
				if err := tt.RightClick("native guide"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem("Open in GCode"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "file" || a.sessionID != "root-links" {
					t.Fatal("native link menu changed the source conversation or failed to open its file")
				}
			})
		}
	}
}

func TestConversationTranscriptFileLinkContextMenu(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t, "default")
			a.selectSession("chat-0")
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == "chat-0" {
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
			tt.ClickAt(target.Bounds.X+target.Bounds.W/2, target.Bounds.Y+target.Bounds.H/2)
			const wantToast = "无法打开链接。对话里的文件链接不能包含 . 或 .. 路径段。"
			if a.toast != wantToast || a.toastKind != toastError {
				t.Fatalf("click feedback = %q", a.toast)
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
	const absolute = "/Users/example/.gcode/workspaces/task/" + filename
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := linkTestApp(t)
			a.state.Projects, a.state.Files = nil, nil
			a.state.Sessions[0].ProjectID = ""
			a.workspace.Update(a.state)
			message := contracts.Message{ID: "generated-file", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "generated-path", Kind: "text", Text: "Excel 已生成：\n\n**`" + absolute + "`**"}}}
			tt := linkMessageTester(t, a, message, dark)
			link, ok := tt.AccessByRole(ui.RoleLink, filename)
			if !ok || !link.Focusable || link.Description != absolute {
				t.Fatalf("generated file did not expose its accessible link: %+v", link)
			}
			tt.RightClickAt(link.Bounds.X+link.Bounds.W/2, link.Bounds.Y+link.Bounds.H/2)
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
		{ID: "root", SessionID: "root-links", Role: "assistant", Blocks: []contracts.Block{{ID: "root-text", Kind: "text", Text: "Read [root note](note.md)"}}},
		{ID: "child", SessionID: "child-links", Role: "assistant", Blocks: []contracts.Block{{ID: "child-text", Kind: "text", Text: "Read [child note](note.md)"}}},
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
		a.services = c.Services()
		a.prepareTranscriptMarkdown()
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			for _, message := range messages {
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key(message.ID)
				a.transcriptMessageForTest(message)
			}
		})
	}, 760, 500)
	if err := tt.Click("root note"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.TabCount() != 1 || len(a.workspace.RecentFiles()) != 1 || a.workspace.RecentFiles()[0].FileID != "root-note" {
		t.Fatal("root link inherited the child working directory")
	}
	if err := tt.Click("child note"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.TabCount() != 2 || a.sessionID != "root-links" {
		t.Fatal("child link did not preserve source/root ownership")
	}
}

func TestLinkResolutionDisambiguatesKnownFilesAndProtectsRemoteSystemActions(t *testing.T) {
	a := linkTestApp(t)
	// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	config := a.linkConfig("root-links", "", ui.Services{})
	destination, ok := config.Resolve("note.md")
	if !ok || !destination.KnownFile || destination.Label != "workspace/note.md" {
		t.Fatalf("ambiguous file label: %+v", destination)
	}
	destination, ok = config.Resolve("guide.MARKDOWN:2:3")
	if !ok || destination.Tooltip != "/workspace/guide.MARKDOWN:2:3" || !destination.Local {
		t.Fatalf("missing full target/position: %+v", destination)
	}
	a.state.Runtime = &contracts.RuntimeInfo{Remote: true}
	destination, ok = config.Resolve("guide.MARKDOWN")
	if !ok || destination.Local {
		t.Fatal("remote file advertised local shell actions")
	}
	a.workspace.SwitchSession("other-links")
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

func TestTranscriptRelativeLineLinkOpensWorktreeFileOutsideProjectIndex(t *testing.T) {
	const relative = "docs/backend-file-worktree-safety.md"
	const root = "/worktrees/task"
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprintf("dark=%t", dark), func(t *testing.T) {
			a := linkTestApp(t)
			a.state.Sessions[0].CWD = root
			a.state.Files = append(a.state.Files, contracts.File{ID: "main-copy", ProjectID: "links", Path: relative, Kind: "file"})
			service := &resolvingFileReader{result: contracts.LinkedFileResult{
				File:         contracts.File{ID: "worktree-file", Name: "backend-file-worktree-safety.md", Path: relative, Kind: "file", Loaded: true, Content: "Worktree content"},
				AbsolutePath: root + "/" + relative,
			}}
			a.workspace = workbench.New(nil, service)
			a.workspace.ProjectID = a.projectID
			a.workspace.Update(a.state)
			a.workspace.SwitchSession(a.sessionID)
			a.configureWorkspaceLinks()

			raw := relative + ":1"
			// TODO(mygo 1.0): ui.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
			target, ok := a.linkConfig(a.sessionID, "", ui.Services{}).Resolve(raw)
			if !ok || target.KnownFile || target.Tooltip != root+"/"+raw {
				t.Fatalf("expected unindexed worktree path with line number, got %+v", target)
			}
			m := contracts.Message{ID: "worktree", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "body", Kind: "text", Text: "See `" + raw + "`."}}}
			tt := linkMessageTester(t, a, m, dark)
			if err := tt.Click(target.Label); err != nil {
				t.Fatal(err)
			}
			want := contracts.LinkedFileRequest{SessionID: a.sessionID, Path: relative}
			if len(service.requests) != 1 || service.requests[0] != want || a.workspace.ActiveKind() != "file" {
				t.Fatalf("click did not open the file through the worktree session: %+v", service.requests)
			}
		})
	}
}

func TestTranscriptFileLabelSelectionCopiesOriginalPath(t *testing.T) {
	const source = "Read `/workspace/guide.MARKDOWN` then [reference](https://example.com)."
	for _, role := range []string{"assistant", "user"} {
		t.Run(role, func(t *testing.T) {
			a := linkTestApp(t)
			m := contracts.Message{ID: "copy", SessionID: a.sessionID, Role: role, Blocks: []contracts.Block{
				{ID: "copy-body", Kind: "text", Text: source},
			}}
			tt := linkMessageTester(t, a, m, false)
			file, ok := tt.Find("guide.MARKDOWN")
			if !ok {
				t.Fatal("known file label is missing")
			}
			tt.Press(file.X+1, file.Y+file.H/2)
			tt.Move(file.X+file.W-1, file.Y+file.H/2)
			tt.Release(file.X+file.W-1, file.Y+file.H/2)
			tt.Key(ui.Cmd, ui.KeyC)
			if tt.Clipboard() != "/workspace/guide.MARKDOWN" || a.workspace.TabCount() != 0 {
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
