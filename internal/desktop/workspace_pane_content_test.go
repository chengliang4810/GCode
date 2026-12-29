package desktop

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/workbench"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

// insideLeaf reports whether a box lies inside a leaf's box, allowing the
// half-pixel layout rounding the shell may apply.
func insideLeaf(inner ui.Rect, leaf worklayout.Rect) bool {
	return inner.X >= float32(leaf.X)-.5 && inner.Y >= float32(leaf.Y)-.5 &&
		inner.X+inner.W <= float32(leaf.Right())+.5 && inner.Y+inner.H <= float32(leaf.Bottom())+.5
}

func TestPaneCloseToolSelectsPromotedConversation(t *testing.T) {
	for _, kind := range []string{"workspace", "terminal"} {
		t.Run(kind, func(t *testing.T) {
			a := testApp(t)
			first, second := a.state.Sessions[0], a.state.Sessions[1]
			var terminal string
			if kind == "terminal" {
				terminal = addDesktopTerminal(t, a)
			}
			sendDesktopMessage(t, a, first.ID, "First transcript")
			sendDesktopMessage(t, a, second.ID, "Second transcript")
			a.apply(desktopSnapshot(t, a.service, first.ID, second.ID))
			a.sidebar = false
			a.selectSession(first.ID)
			tt := ui.NewTester(a.View, 2400, 880)
			t.Cleanup(tt.Close)
			tt.Frame()
			typeDraft := func(text string) {
				t.Helper()
				if err := tt.Focus("Message"); err != nil {
					t.Fatal(err)
				}
				tt.Type(text)
				if a.draft != text {
					t.Fatalf("draft = %q, want %q", a.draft, text)
				}
			}
			typeDraft("Send to first")
			a.openSessionBeside(second.ID)
			tt.Frame()
			typeDraft("Keep in second")
			right := a.paneRegion().active
			var tool worklayout.PaneID
			var ok bool
			label := "Close workspace Workspace"
			if kind == "terminal" {
				label = "Close terminal Terminal"
				tool, ok = a.openTerminalPane(right, worklayout.SideRight, terminal)
			} else {
				tool, ok = a.openWorkspacePane(right, worklayout.SideRight, workbench.TabRef{})
			}
			tt.Frame()
			if !ok || a.paneRegion().active != tool || a.sessionID != second.ID {
				t.Fatal("expected an active third pane with the second conversation selected")
			}
			closeTool := func() {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if len(worklayout.Leaves(a.panes.tree)) != 2 {
					t.Fatal("tool did not close")
				}
			}
			checkConversation := func(pane worklayout.PaneID, session contracts.Session, body, draft string) {
				t.Helper()
				bounds := paneLeafBox(a, pane)
				if close, ok := tt.Find(paneCloseName(session.Title)); !ok || !insideLeaf(close, paneHeaderBox(a, pane)) {
					t.Errorf("close button outside the header: %v", close)
				}
				for _, text := range []string{body, "Message"} {
					if rect, ok := tt.Find(text); !ok || !insideLeaf(rect, bounds) {
						t.Errorf("expected %q in %s, got %+v found=%v", text, pane, rect, ok)
					}
				}
				if editor := a.prompt.doc.Text().String(); a.panes.active != pane || a.sessionID != session.ID || a.draft != draft || editor != draft {
					t.Fatalf("active=%q session=%q draft=%q editor=%q, want %q %q %q", a.panes.active, a.sessionID, a.draft, editor, pane, session.ID, draft)
				}
			}
			closeTool()
			captureTitlebarImage(t, "split-close-"+kind, tt)
			checkConversation(firstConversationPane, first, "First transcript", "Send to first")
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnter)
			got := desktopSnapshot(t, a.service, first.ID, second.ID)
			for _, id := range []string{first.ID, second.ID} {
				count := 0
				for _, message := range got.Messages[id] {
					if message.Role == "user" && message.SessionID == id && len(message.Blocks) > 0 && message.Blocks[0].Text == "Send to first" {
						count++
					}
				}
				if id == first.ID && count != 1 || id == second.ID && count != 0 {
					t.Fatalf("host recorded %d matching sends in %s", count, id)
				}
			}
			if !a.undoPaneLayout(nil) || a.panes.active != tool || a.leafWorkspaces[tool] == nil || a.sessionID != second.ID || a.draft != "Keep in second" {
				t.Fatal("undo did not restore the active tool")
			}
			a.activatePane(right)
			tt.Frame()
			closeTool()
			checkConversation(right, second, "Second transcript", "Keep in second")
			if !a.undoPaneLayout(nil) || a.leafWorkspaces[tool] == nil {
				t.Fatal("undo did not restore the inactive tool")
			}
			tt.Frame()
			checkConversation(right, second, "Second transcript", "Keep in second")
		})
	}
}

// activeAndInactive split the leaves of a region into the one that holds the
// focus and another one, which draws the transcript.
func activeAndInactive(region *workspaceRegion, leaves []worklayout.Leaf) (worklayout.PaneID, worklayout.PaneID) {
	inactive := leaves[0].ID
	if inactive == region.active {
		inactive = leaves[1].ID
	}
	return region.active, inactive
}

// A split leaf lays its own conversation out inside its own rect: the transcript,
// the composer and the header stay clear of the seam, and the leaf that does not
// hold the focus shows its conversation's newest words instead of a lone glyph.
func TestSplitLeavesRenderTheirOwnContent(t *testing.T) {
	a := testApp(t)
	sendDesktopMessage(t, a, a.state.Sessions[0].ID, "Inactive conversation")
	a, tt, leaves := splitApp(t, a)
	secondID := a.state.Sessions[1].ID
	a.state.Messages[secondID] = append(a.state.Messages[secondID], contracts.Message{
		ID: "active-leaf-row", SessionID: secondID, Role: "assistant", TurnID: "active-leaf",
		Blocks: []contracts.Block{{ID: "active-leaf-text", Kind: "text", Text: "ACTIVE LEAF ROW TEXT"}},
	})
	a.state.Revision++
	a.publishTranscriptUpdates()
	tt.Frame()
	tt.Advance(time.Second)

	active, inactive := activeAndInactive(a.paneRegion(), leaves)
	activeBox := paneLeafBox(a, active)
	if !insideLeaf(a.conversationViewport, activeBox) {
		t.Fatalf("the active leaf's conversation laid out at %+v, outside its leaf %+v", a.conversationViewport, activeBox)
	}
	row, ok := tt.Find("ACTIVE LEAF ROW TEXT")
	if !ok {
		t.Fatal("the active leaf lost its transcript row")
	}
	if !insideLeaf(row, activeBox) {
		t.Fatalf("the transcript row %+v crossed the leaf %+v", row, activeBox)
	}
	composer, ok := tt.Find("Message")
	if !ok {
		t.Fatal("the active leaf lost its composer")
	}
	if !insideLeaf(composer, activeBox) {
		t.Fatalf("the composer %+v crossed the leaf %+v", composer, activeBox)
	}
	header, ok := tt.Find(paneCloseName(a.paneTitle(a.sessionOfLeaf(active), true)))
	if !ok {
		t.Fatal("the active leaf lost its header")
	}
	if !insideLeaf(header, paneHeaderBox(a, active)) {
		t.Fatalf("the header %+v crossed the leaf %+v", header, activeBox)
	}
	// The composer measures the leaf: its input is the leaf's width, capped by
	// the appearance setting, and centered in the leaf.
	width := float32(a.state.Settings.Appearance.TranscriptWidth)
	if width <= 0 {
		width = 736
	}
	want := min(float32(activeBox.W), width+32) - 32
	if math.Abs(float64(a.composerSurface.W-want)) > 1 {
		t.Fatalf("the composer measured %g in a %g leaf, want %g", a.composerSurface.W, activeBox.W, want)
	}

	// The inactive leaf names its conversation, draws its activity glyph and
	// carries the newest words: not a blank body and not a single fading icon.
	quiet := a.paneSession(inactive)
	title := a.paneTitle(a.sessionOfLeaf(inactive), true)
	if _, ok := tt.Find(paneCloseName(title)); !ok {
		t.Fatalf("the inactive leaf %s lost its header", inactive)
	}
	const body = "Inactive conversation"
	quietBox := paneLeafBox(a, inactive)
	if shown, ok := tt.Find(body); !ok || !insideLeaf(shown, quietBox) {
		t.Fatalf("inactive transcript missing or outside pane: %+v, %v", shown, ok)
	}
	if input, ok := tt.Find("Message to " + title); !ok || !insideLeaf(input, quietBox) {
		t.Fatal("inactive composer missing or outside pane")
	}
	activeCache := a.paneTranscript(active)
	if activeCache.session != a.paneSession(active) || len(activeCache.flat) == 0 {
		t.Fatalf("the active leaf %s projected session %q with %d rows, want %q", active, activeCache.session, len(activeCache.flat), a.paneSession(active))
	}
	if quietCache := a.paneTranscript(inactive); quietCache == activeCache || quietCache.session != quiet || len(quietCache.flat) == 0 {
		t.Fatalf("the inactive leaf %s shares the active leaf's projection cache", inactive)
	}
	if len(a.state.Messages[quiet]) == 0 {
		t.Fatalf("the inactive leaf's conversation %q carries no source messages for its transcript", quiet)
	}

	// A narrow leaf keeps the same transcript and still lays its own content out
	// inside its rect.
	tt.Resize(800, 700)
	tt.Frame()
	activeBox = paneLeafBox(a, a.paneRegion().active)
	if !insideLeaf(a.composerSurface, activeBox) {
		t.Fatalf("the narrow leaf's composer %+v crossed its leaf %+v", a.composerSurface, activeBox)
	}
	if !tt.HasText(body) {
		t.Fatalf("the narrow leaf lost its transcript %q", body)
	}

	// Pressing the draft hands the leaf the focus.
	if err := tt.Click("Open conversation " + title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.paneRegion().active != inactive {
		t.Fatalf("pressing the draft left %q active", a.paneRegion().active)
	}
	if a.sessionID != quiet {
		t.Fatalf("pressing the draft selected %q, want %q", a.sessionID, quiet)
	}
}

// A leaf that is not active follows its conversation: a message and a delta
// that arrive while the focus is elsewhere reach its transcript through the same
// applyEvent path a live host reply takes, without moving the focus.
func TestInactiveLeafTranscriptFollowsItsConversation(t *testing.T) {
	a, tt, leaves := splitTestApp(t)
	_, inactive := activeAndInactive(a.paneRegion(), leaves)
	quiet := a.paneSession(inactive)
	start := a.sessionID
	a.applyEvent(contracts.Event{
		Kind: "message.changed", Revision: a.state.Revision + 1, SessionID: quiet,
		Message: &contracts.Message{
			ID: "quiet-leaf-message", SessionID: quiet, Role: "assistant", TurnID: "quiet", Streaming: true,
			Blocks: []contracts.Block{{ID: "quiet-leaf-text", Kind: "text", Text: "QUIET LEAF REPLY"}},
		},
	})
	tt.Frame()
	if !tt.HasText("QUIET LEAF REPLY") {
		t.Fatalf("the transcript did not follow its conversation: %v", tt.Texts())
	}
	a.applyEvent(contracts.Event{
		Kind: "message.delta", Revision: a.state.Revision + 1, SessionID: quiet,
		MessageID: "quiet-leaf-message", BlockKind: "text", Text: " NEWEST WORDS IN THE QUIET LEAF",
	})
	tt.Frame()
	tt.Advance(time.Second)
	if !tt.HasText("QUIET LEAF REPLY NEWEST WORDS IN THE QUIET LEAF") {
		t.Fatalf("the transcript did not follow the delta: %v", tt.Texts())
	}
	if a.sessionID != start {
		t.Fatalf("a transcript update moved the focus to %q", a.sessionID)
	}
	// A conversation with nothing to show says so instead of an empty body.
	a.state.Messages[quiet] = nil
	a.state.Revision++
	a.publishTranscriptUpdates()
	tt.Frame()
	if !tt.HasText("No messages yet") {
		t.Fatalf("an empty conversation drew no empty state: %v", tt.Texts())
	}
}

// Each leaf glues its own measured width to its own conversation: two, three and
// four leaves all lay their transcript, composer and cache out at their own rect.
func TestEachLeafLaysOutAtItsOwnWidth(t *testing.T) {
	for _, n := range []int{2, 3, 4} {
		t.Run(fmt.Sprintf("%d leaves", n), func(t *testing.T) {
			a, tt, leaves := openConversationLeaves(t, n, 2000, 880)
			seen := map[*transcriptCache]worklayout.PaneID{}
			for _, leaf := range leaves {
				cache := a.paneTranscript(leaf.ID)
				if other, ok := seen[cache]; ok {
					t.Fatalf("leaves %s and %s share one transcript cache", other, leaf.ID)
				}
				seen[cache] = leaf.ID
			}
			for _, leaf := range leaves {
				a.activatePane(leaf.ID)
				tt.Frame()
				tt.Advance(50 * time.Millisecond)
				box := paneLeafBox(a, leaf.ID)
				viewport := a.conversationViewport
				if math.Abs(float64(viewport.W)-box.W) > 1 {
					t.Fatalf("leaf %s laid its conversation out %g wide, its rect is %g", leaf.ID, viewport.W, box.W)
				}
				if !insideLeaf(viewport, box) {
					t.Fatalf("leaf %s drew its conversation at %+v, outside %+v", leaf.ID, viewport, box)
				}
				if !insideLeaf(a.composerSurface, box) {
					t.Fatalf("leaf %s drew its composer at %+v, outside %+v", leaf.ID, a.composerSurface, box)
				}
				if len(a.paneTranscript(leaf.ID).flat) == 0 {
					t.Fatalf("leaf %s rendered without projecting its rows", leaf.ID)
				}
			}
			// Moving the focus away and back keeps the leaf's own projection.
			first := a.paneTranscript(leaves[0].ID)
			a.activatePane(leaves[len(leaves)-1].ID)
			tt.Frame()
			a.activatePane(leaves[0].ID)
			tt.Frame()
			if got := a.paneTranscript(leaves[0].ID); got != first || len(first.flat) == 0 {
				t.Fatal("the leaf's projection did not survive the focus moving away")
			}
		})
	}
}

// A wide table stays inside the leaf that holds it: the leaf's own width, not the
// conversation column's, decides how far a block may expand.
func TestSplitLeafTableStaysInsideItsLeaf(t *testing.T) {
	a := testApp(t)
	secondID := a.state.Sessions[1].ID
	a.sidebar, a.right, a.files = false, false, false
	tt := ui.NewTester(a.View, 1200, 880)
	tt.Frame()
	a.selectSession(a.state.Sessions[0].ID)
	a.openSessionBeside(secondID)
	a.state.Messages[secondID] = append(a.state.Messages[secondID], contracts.Message{
		ID: "wide-table", SessionID: secondID, Role: "assistant", TurnID: "wide-table",
		Blocks: []contracts.Block{{ID: "wide-table-block", Kind: "text", Text: "| A | B | C | D | E |\n|---|---|---|---|---|\n| wide-cell-abcdefghijklmnopqrstuvwxyz | second | third | fourth | fifth |\n"}},
	})
	a.state.Revision++
	a.publishTranscriptUpdates()
	tt.Frame()
	tt.Advance(time.Second)
	active := a.paneRegion().active
	box := paneLeafBox(a, active)
	table, ok := tt.Find("Table frame")
	if !ok {
		t.Fatalf("the fixture table did not render: %v", tt.Texts())
	}
	if !insideLeaf(table, box) {
		t.Fatalf("the table %+v crossed its leaf %+v", table, box)
	}
	if !insideLeaf(a.conversationViewport, box) {
		t.Fatalf("the conversation laid out outside its leaf: %+v vs %+v", a.conversationViewport, box)
	}
}

func TestSplitComposerActionsTargetTheirSession(t *testing.T) {
	a := testApp(t)
	first, second := a.state.Sessions[0], a.state.Sessions[1]
	a.selectSession(first.ID)
	tt := ui.NewTester(a.View, 1600, 880)
	t.Cleanup(tt.Close)
	typeDraft := func(text string) {
		tt.Frame()
		if err := tt.Focus("Message"); err != nil {
			t.Fatal(err)
		}
		tt.Type(text)
	}
	typeDraft("Send from first")
	a.openSessionBeside(second.ID)
	typeDraft("Keep in second")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Send message to " + first.Title)
	got := desktopSnapshot(t, a.service, first.ID, second.ID)
	if a.sessionID != first.ID || a.sessionDraft(second.ID) != "Keep in second" || len(got.Messages[second.ID]) != 0 {
		t.Fatalf("unexpected selection or delivery: session=%s other=%q messages=%d", a.sessionID, a.sessionDraft(second.ID), len(got.Messages[second.ID]))
	}
	var sent int
	for _, m := range got.Messages[first.ID] {
		if m.Role == "user" && len(m.Blocks) > 0 && m.Blocks[0].Text == "Send from first" {
			sent++
		}
	}
	if sent != 1 {
		t.Fatalf("sent %d times", sent)
	}
	click("Select model in " + second.Title)
	if a.sessionID != second.ID || !a.modelMenuOpen() || a.draft != "Keep in second" {
		t.Fatalf("model picker selected=%q open=%v draft=%q", a.sessionID, a.modelMenuOpen(), a.draft)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	click("Select reasoning effort in " + first.Title)
	if a.sessionID != first.ID || !a.effortMenuOpen() {
		t.Fatal("wrong effort picker")
	}
}

func TestSplitChineseConversationLayout(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		t.Run(mode, func(t *testing.T) {
			repo := initDesktopRepo(t)
			volume := filepath.VolumeName(repo)
			a := gitProjectApp(t, repo)
			left, right := a.state.Sessions[0].ID, a.state.Sessions[1].ID
			titles := map[string]string{left: "分析磁盘空间", right: "核对桌面版本"}
			for id, title := range titles {
				desktopExecute(t, a.service, contracts.UpdateSession{ID: id, Title: &title})
			}
			settings := a.state.Settings
			settings.General.Language = "zh-CN"
			settings.Appearance.Mode = mode
			settings.Appearance.ThemeID = "gcode-" + mode
			desktopExecute(t, a.service, contracts.UpdateSettings{Settings: &settings})
			a.captionButtons = true
			a.apply(desktopSnapshot(t, a.service, left, right))
			a.selectSession(left)
			tt := ui.NewTester(a.View, 1600, 880)
			t.Cleanup(tt.Close)
			tt.SetLocale("zh-CN")
			tt.Frame()
			if err := tt.Focus("消息"); err != nil {
				t.Fatal(err)
			}
			tt.Type("保留最近一次构建")
			a.openSessionBeside(right)
			tt.Frame()
			a.insertPaneReference(nil, a.panes.active, contracts.PromptReference{Kind: "session", ID: left, Label: titles[left]})
			for id, dialogue := range map[string][]string{
				left:  {"磁盘空间主要被哪些文件占用？", "可以先按目录统计大小，再把构建产物与项目资料分开。", "怎么区分缓存和需要保留的文件？", "### 核对文件来源\n\n- 构建缓存可以由编译工具重新生成。\n- 安装包需要核对对应的版本和用途。\n- 工作区的源文件、文档和本地草稿应保留。", "给我一个检查顺序。", "先查看占用空间最大的目录，再确认是否有任务正在使用它。", "把检查项整理成表格。", fmt.Sprintf("### 磁盘空间检查清单\n\n| 目录 | 重点检查 |\n| --- | --- |\n| `%[1]s/dev/android-sdk` | 最近使用时间 |\n| `%[1]s/projects/game` | 是否已有归档 |\n| `%[1]s/dev/pnpm-store` | 是否有未提交的修改 |\n\n确认文件用途后，再决定是否清理。核对 `internal/modelcatalog/models-dev.json` 的来源和更新时间，并确认下次打开项目时仍可使用。", volume)},
				right: {"桌面版本在哪里查看？", "打开设置，进入关于页面，记录当前版本和构建编号。", "怎样对照发行说明？", "### 对照版本\n\n找到与当前版本对应的条目，确认平台和版本号，再逐条核对变更。", "升级前还要准备什么？", "保留当前版本的安装包，保存正在编辑的内容。升级前还可以记录打开的项目和对话。", "分屏怎么验收？", "### 两个对话并排打开\n\n1. 从侧栏拖动一条对话，在正文右侧松开。\n2. 分别滚动两个对话，确认阅读位置独立。\n3. 在两边分别输入草稿，切换后核对内容。\n\n### 引用对话\n\n从侧栏把另一条对话拖到正文中央。输入框应显示对应的**对话名称**，已有文字应保留。"},
			} {
				for i, text := range dialogue {
					key := fmt.Sprintf("%s-%d", id, i)
					role := "user"
					if i%2 == 1 {
						role = "assistant"
					}
					a.state.Messages[id] = append(a.state.Messages[id], contracts.Message{ID: key, SessionID: id, Role: role, TurnID: fmt.Sprintf("%s-%d", id, i/2), Blocks: []contracts.Block{{ID: key, Kind: "text", Text: text}}})
				}
			}
			a.state.Revision++
			a.publishTranscriptUpdates()
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
			table, ok := tt.AccessByRole(ui.RoleTable, a.t("Table frame"))
			if !ok {
				t.Fatal("missing table")
			}
			initial := tt.Image()
			captureTitlebarImage(t, "focus-right-"+mode, tt)
			for _, id := range []string{left, right} {
				a.activatePane(a.paneSessionLeafID(id))
				tt.Frame()
				tt.Advance(time.Second)
				if diff := countDiff(initial, tt.Image(), table.Bounds, 0); diff != 0 {
					t.Errorf("table changed with focus (%d pixels, box=%+v)", diff, table.Bounds)
				}
				if tt.HasText("~ @ ") || tt.HasExactText("智能体浏览器") {
					t.Fatal("split still shows titlebar identity")
				}
				if id == left {
					if _, ok := tt.AccessByRole(ui.RoleLink, volume+"/dev/android-sdk"); !ok {
						t.Errorf("focused table did not retain the full linked path")
					}
					captureTitlebarImage(t, "focus-left-"+mode, tt)
				}
				for _, session := range []string{left, right} {
					area := paneLeafBox(a, a.paneSessionLeafID(session))
					count := 0
					for _, node := range tt.AccessAll() {
						if node.Name != "复制分支名" || !insideLeaf(node.Bounds, area) {
							continue
						}
						count++
						if node.Value != "main" || node.Bounds.Y < 800 || node.Bounds.X > float32(area.X+area.W/2) {
							t.Errorf("branch %q bounds=%v pane=%v", node.Value, node.Bounds, area)
						}
					}
					if count != 1 {
						t.Errorf("found %d branch controls for %s, session=%s git=%t", count, titles[session], a.sessionOfLeaf(a.paneSessionLeafID(session)).Branch, a.state.Projects[0].GitDetected)
					}
				}
			}
			tt.MoveTo(ui.Point{X: 450, Y: 50})
			tt.Frame()
			captureTitlebarImage(t, "hover-left-"+mode, tt)
			tt.MoveTo(ui.Point{X: 0, Y: 0})
			for _, width := range []int{1600, 1120} {
				tt.Resize(float32(width), 880)
				tt.Frame()
				tt.Advance(time.Second)
				captureTitlebarImage(t, fmt.Sprintf("split-zh-%s-%d", mode, width), tt)
				for id, label := range map[string]string{left: "发消息给" + titles[left], right: "消息"} {
					pane := a.paneSessionLeafID(id)
					rect, ok := tt.Find(label)
					if !ok || !insideLeaf(rect, paneLeafBox(a, pane)) {
						t.Errorf("width=%d %s editor %v found=%v", width, id, rect, ok)
					}
					t.Logf("width=%d %s editor=%v viewport=%+v", width, titles[id], rect, a.paneScroll(pane).viewport())
				}
			}
			for _, id := range []string{left, right} {
				v := a.paneScroll(a.paneSessionLeafID(id)).viewport()
				tt.Scroll(v.bounds.Center(), 0, -137)
			}
			tt.MoveTo(ui.Point{})
			tt.Advance(time.Second)
			tt.Frame()
			history := tt.Image()
			for _, id := range []string{left, right} {
				v := a.paneScroll(a.paneSessionLeafID(id)).viewport().bounds
				found := 0
				for _, n := range tt.AccessAll() {
					if n.Name != a.t("Back to latest") || !v.Contains(n.Bounds.Center()) {
						continue
					}
					found++
					if math.Abs(float64(n.Bounds.Center().X-v.Center().X)) > 1 || n.Bounds.Y+n.Bounds.H > v.Y+v.H {
						t.Errorf("latest %v outside or off-center in %v", n.Bounds, v)
					}
				}
				if found != 1 {
					t.Errorf("found %d latest buttons for %s", found, titles[id])
				}
			}
			captureTitlebarImage(t, "history-right-"+mode, tt)
			for _, id := range []string{left, right} {
				a.activatePane(a.paneSessionLeafID(id))
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				after := tt.Image()
				if id == left {
					captureTitlebarImage(t, "history-left-"+mode, tt)
				}
				for _, session := range []string{left, right} {
					v := a.paneScroll(a.paneSessionLeafID(session)).viewport()
					content := v.bounds
					content.X += 32
					content.Y += 2
					content.W -= 64
					content.H -= 66
					diff := countDiff(history, after, content, 0)
					t.Logf("%s history: %+v diff=%d", titles[session], v, diff)
					if v.atEnd || diff != 0 {
						t.Errorf("focus changed %s while reading history (%d pixels)", titles[session], diff)
					}
				}
			}
			inactive := a.paneScroll(a.paneSessionLeafID(left))
			active := a.activePaneScroll()
			before := active.viewport()
			tt.Scroll(inactive.viewport().bounds.Center(), 0, -2500)
			tt.Advance(time.Second)
			if inactive.viewport().atEnd || active.viewport() != before || a.sessionID != right {
				t.Fatalf("scroll crossed panes: left=%+v right=%+v before=%+v", inactive.viewport(), active.viewport(), before)
			}
			tt.Resize(2230, 1010)
			a.setPanel(1, true)
			a.setPanel(2, true)
			a.workspace.OpenSurface("changes")
			tt.Frame()
			tt.Advance(time.Second)
			captureTitlebarImage(t, "split-tools-zh-"+mode, tt)
		})
	}
}

func TestSplitFocusByClick(t *testing.T) {
	a, tt, leaves := splitApp(t, historyApp(t))
	t.Cleanup(tt.Close)
	tt.Advance(time.Second)
	for i, pane := range []worklayout.PaneID{leaves[0].ID, leaves[1].ID} {
		v := a.paneScroll(pane).viewport().bounds
		point := v.Center()
		tt.Drag(point, ui.Point{X: point.X + 65, Y: point.Y + 24})
		tt.Frame()
		if a.panes.active == pane {
			t.Fatal("selection drag switched panes")
		}
		if i == 1 {
			point.X = v.X + 9
		}
		tt.ClickAt(point)
		tt.Frame()
		if a.panes.active != pane || !tt.Focused("Message") {
			t.Fatalf("click at %v: active=%s want=%s, focused=%t", point, a.panes.active, pane, tt.Focused("Message"))
		}
		tt.Type("draft")
		if a.draft != "draft" {
			t.Fatalf("input went to wrong draft: %q", a.draft)
		}
	}
}
