package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

// Capture actual MyGo frames with a fixed clock. These images show behavior,
// and do not measure the compositor speed or the platform input method.
func TestConversationMotionEvidence(t *testing.T) {
	dir := os.Getenv("GCODE_MOTION_EVIDENCE")
	if dir == "" {
		t.Skip("set GCODE_MOTION_EVIDENCE to capture the native interaction at 30 fps")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	a := fileProjectApp(t)
	a.dispatch(contracts.RenameDevice{ID: a.deviceID, Name: "This device"})
	a.dispatch(contracts.RenameProject{ID: a.projectID, Name: "桌面应用"})
	for i, title := range []string{"整理快捷键", "调整文件面板"} {
		a.dispatch(contracts.UpdateSession{ID: a.state.Sessions[i].ID, Title: &title})
	}
	a.state.Settings.General.Language = "zh-CN"
	a.state.Settings.Appearance.Mode = "light"
	a.state.Settings.Appearance.ThemeID = "gcode-light"
	a.state.Settings.Appearance.MotionPreference = "off"
	a.saveSettings()
	a.newConversation()
	tt := ui.NewTester(a.View, 1200, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale("zh-CN")
	tt.Advance(time.Second)
	frame := 0
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	record := func(n int) {
		t.Helper()
		for range n {
			tt.Advance(time.Second / 30)
			path := filepath.Join(dir, fmt.Sprintf("native-%04d.png", frame))
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			err = encoder.Encode(f, tt.Image())
			closeErr := f.Close()
			if err != nil {
				t.Fatal(err)
			}
			if closeErr != nil {
				t.Fatal(closeErr)
			}
			frame++
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(a.t(label)); err != nil {
			t.Fatal(err)
		}
	}
	record(15)
	click("Message")
	const prompt = "检查工作区布局"
	for _, ch := range prompt {
		tt.Type(string(ch))
		record(3)
	}
	record(12)
	tt.Key(0, ui.KeyEnter)
	record(12)
	if a.sessionID == "" {
		t.Fatal("missing new session")
	}
	a.apply(awaitDesktopSnapshot(t, a.service, a.sessionID, func(s contracts.Snapshot) bool {
		for _, session := range s.Sessions {
			if session.ID == a.sessionID {
				return session.LastOutcome == "completed"
			}
		}
		return false
	}))
	record(28)
	if !tt.HasText("Received.") {
		t.Fatal("missing reply")
	}
	if !tt.HasText(prompt) {
		t.Fatal("the submitted message disappeared")
	}
	click("Toggle sidebar")
	record(18)
	click("Toggle sidebar")
	record(20)
	tt.Key(ui.Cmd, ui.KeyK)
	record(24)
	if !a.paletteVisibility().Peek() {
		t.Fatal("command palette missing")
	}
	for i := 1; i <= 2; i++ {
		tt.Key(0, ui.KeyTab)
		record(17)
		if a.commands.tab != i {
			t.Fatalf("tab selection did not reach %d", i)
		}
	}
	tt.Key(0, ui.KeyEscape)
	record(16)
	if a.paletteVisibility().Peek() {
		t.Fatal("palette did not close")
	}
	click("Settings")
	record(35)
	click("Back to conversations")
	record(20)
	click("New conversation")
	record(29)
	if a.sessionID != "" || a.composerFrame.Amount != 0 {
		t.Fatal("new conversation did not settle")
	}
}
