package desktop

import (
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestComposerHistoryBadge(t *testing.T) {
	a := testApp(t)
	a.sidebar = false
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.General.Language = "zh-CN"
	for i := range a.state.Devices {
		a.state.Devices[i].Name = "This device"
	}
	a.state.Messages[a.sessionID] = []contracts.Message{
		composerHistoryMessage("user", "检查分屏布局"),
		composerHistoryMessage("user", "运行相关测试"),
	}
	tt := ui.NewTester(a.View, 720, 480)
	defer tt.Close()
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	if err := tt.Click("消息"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyUp)
	tt.Advance(time.Second)
	captureTitlebarImage(t, "history", tt)
	if !tt.HasExactText("历史输入 2/2  Esc") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyUp)
	if !tt.HasExactText("历史输入 1/2  Esc") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("历史输入") || !tt.Focused("消息") {
		t.Fatal(tt.Texts())
	}
}

func TestSendButtonCarriesTheAccentAndStopsWithoutIt(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.General.Language = "en"
	tt := ui.NewTester(a.View, 1320, 880)
	tt.Frame()
	if _, ok := tt.Find("Send message"); !ok {
		t.Fatal("send button missing")
	}
	// The stop control is not a primary action: it keeps the plain ink, so the
	// accent marks exactly one action.
	if got := composerActionInk(a, composerStop); got.tint == a.palette.Accent {
		t.Fatal("stop control took the accent")
	}
	if got := composerActionInk(a, composerSend); got.tint != a.palette.Accent || got.ink != a.palette.AccentOn {
		t.Fatalf("send control is not the accent pair: %+v", got)
	}
}

func TestPendingSendSpinsTheActionControl(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	if a.pendingSendInFlight() {
		t.Fatal("an idle composer reported a send in flight")
	}
	a.pendingSends = map[string]primaryPendingSend{a.sessionID: {RequestID: "primary:test"}}
	if !a.pendingSendInFlight() {
		t.Fatal("an accepted send did not report itself in flight")
	}
	a.pendingSends[a.sessionID] = primaryPendingSend{RequestID: "primary:test", Queued: true}
	if a.pendingSendInFlight() {
		t.Fatal("a queued send spun the primary action")
	}
}
