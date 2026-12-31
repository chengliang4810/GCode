package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
	"testing"
	"time"
)

func TestComposerSuggestTab(t *testing.T) {
	a := testApp(t)
	a.sessionID = "history"
	a.state.Messages[a.sessionID] = []contracts.Message{composerHistoryMessage("assistant", "下一步：检查分屏布局")}
	var sends, stops int
	tt := promptTester(t, a, 680, &sends, &stops)
	if err := tt.Click("Draft"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	want := "Continue with this step: 检查分屏布局"
	if !tt.HasText(want) {
		t.Fatalf("suggestion hidden: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if a.draft != want || sends != 0 {
		t.Fatalf("accepted %q sends=%d", a.draft, sends)
	}
	tt.Key(ui.Cmd, ui.KeyZ)
	if a.draft != "" {
		t.Fatalf("undo failed %q", a.draft)
	}
	tt.Type("自己编辑")
	tt.Key(0, ui.KeyTab)
	if a.draft != "自己编辑" || sends != 0 {
		t.Fatalf("replaced %q", a.draft)
	}
}
func TestComposerSuggestTabInConversation(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	for i := range a.state.Devices {
		a.state.Devices[i].Name = "This device"
	}
	msg := composerHistoryMessage("assistant", "下一步：验证对话卡片布局")
	msg.ID = "latest"
	msg.Streaming = true
	a.state.Messages[a.sessionID] = []contracts.Message{msg}
	tt := ui.NewTester(a.View, 1100, 720)
	defer tt.Close()
	if err := tt.Click("Message"); err != nil {
		t.Fatal(err)
	}
	const suggestion = "Continue with this step: 验证对话卡片布局"
	if tt.HasText("Tab  ") || tt.HasText(suggestion) {
		t.Fatal("suggestion during streaming")
	}
	a.state.Messages[a.sessionID][0].Streaming = false
	a.publishTranscriptUpdates()
	tt.Advance(time.Second)
	if !tt.HasExactText("Tab  " + suggestion) {
		t.Fatalf("missing suggestion %v", tt.Texts())
	}
	captureTitlebarImage(t, "suggestion", tt)
	tt.Key(0, ui.KeyTab)
	if a.draft != suggestion {
		t.Fatalf("got %q", a.draft)
	}
}

func TestComposerReferenceHover(t *testing.T) {
	a := testApp(t)
	id := a.state.Sessions[0].ID
	a.sidebar = false
	a.selectSession(a.state.Sessions[1].ID)
	a.state.Messages[id] = []contracts.Message{composerHistoryMessage("assistant", "上一次的回复内容")}
	a.draft = (contracts.PromptReference{Kind: "session", ID: id, Label: "引用对话"}).Markdown()
	tt := ui.NewTester(a.View, 1000, 700)
	defer tt.Close()
	tt.Frame()
	tt.Advance(time.Second)
	tt.Image()
	if len(a.prompt.chips) != 1 {
		t.Fatal("missing reference")
	}
	r := a.prompt.chips[0].bounds
	tt.MoveTo(r.Center())
	tt.Frame()
	tt.Advance(time.Second)
	tt.Frame()
	captureTitlebarImage(t, "reference", tt)
	if !tt.HasText("上一次的回复内容") {
		t.Fatalf("chip %+v input %+v texts %v", r, a.composer.bounds, tt.Texts())
	}
	tt.MoveTo(ui.Point{X: 8, Y: 8})
	tt.Advance(time.Second)
	if tt.HasText("上一次的回复内容") {
		t.Fatal("sticky hover")
	}
}
func TestComposerFoldProjection(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	tree := conversationTee()
	sessions := leafSessions(t, a, tree)
	a.selectSession(a.state.Sessions[0].ID)
	tt := ui.NewTester(a.View, 1600, 1000)
	defer tt.Close()
	tt.Frame()
	installConversationTree(t, a, tt, tree, sessions, "conversation-2")
	for _, tc := range []struct {
		w, h  float32
		count int
		shot  string
	}{{1600, 1000, 3, "full"}, {620, 1000, 2, "stack"}, {620, 560, 1, "focus"}, {1600, 1000, 3, "restored"}} {
		tt.Resize(tc.w, tc.h)
		tt.Frame()
		tt.Advance(time.Second)
		tt.Frame()
		captureTitlebarImage(t, tc.shot, tt)
		if tc.count == 2 {
			a.nudgePaneSeam(nil, 24, a.conversationArea())
			tt.Frame()
			root := a.paneRegion().tree.(*worklayout.Split)
			if root.Ratio != .5 || root.Second.(*worklayout.Split).Ratio <= .5 {
				t.Fatal("wrong folded seam moved")
			}
			a.resetPaneSeam(nil)
			tt.Frame()
			tree = a.paneRegion().tree
			if tree.(*worklayout.Split).Second.(*worklayout.Split).Ratio != .5 {
				t.Fatal("folded seam reset failed")
			}
		}
		if n := len(worklayout.Leaves(a.visiblePanes())); n != tc.count || a.paneRegion().tree != tree || a.sessionID != sessions["conversation-2"] {
			t.Fatalf("%s visible %d session %s", tc.shot, n, a.sessionID)
		}
	}
}
func TestComposerWidthGesture(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.TranscriptWidth = 760
	tt := ui.NewTester(a.View, 1600, 900)
	defer tt.Close()
	tt.Frame()
	tt.Advance(time.Second)
	grip, ok := tt.AccessByRole(ui.RoleSplitter, "Conversation width")
	if !ok {
		t.Fatal("no width handle")
	}
	from := grip.Bounds.Center()
	to := from
	to.X += 40
	if from.X < 800 {
		to.X -= 80
	}
	tt.MoveTo(from)
	tt.Press(from, 0)
	tt.MoveTo(to)
	tt.Frame()
	if got := a.composerTranscriptWidth(); got != 840 {
		t.Fatalf("preview %v from %+v", got, from)
	}
	captureTitlebarImage(t, "width", tt)
	tt.Release(to)
	tt.Frame()
	if got := a.state.Settings.Appearance.TranscriptWidth; got != 840 {
		t.Fatalf("width %v", got)
	}
	tt.Advance(time.Second)
	grip, _ = tt.AccessByRole(ui.RoleSplitter, "Conversation width")
	at := grip.Bounds.Center()
	tt.Press(at, 0)
	tt.MoveTo(from)
	tt.Key(0, ui.KeyEscape)
	tt.Release(from)
	if a.composerTranscriptWidth() != 840 {
		t.Fatal("escape committed preview")
	}
	tt.Key(0, ui.KeyHome)
	if a.state.Settings.Appearance.TranscriptWidth != contracts.DefaultTranscriptWidth {
		t.Fatal("Home did not restore width")
	}
}
