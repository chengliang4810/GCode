package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestSessionInfoBackgroundTasks(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, width := range []int{900, 1700} {
			t.Run(fmt.Sprintf("%s-%d", mode, width), func(t *testing.T) {
				a := testApp(t)
				firstID := a.state.Sessions[0].ID
				secondID := a.state.Sessions[1].ID
				a.selectSession(firstID)
				a.state.Settings.Appearance.Mode = mode
				a.state.Settings.Appearance.ThemeID = "gcode-" + mode
				a.state.Settings.General.Language = "zh-CN"
				a.right, a.files = false, false
				a.expanded["session-info-user"], a.expanded["session-info"] = true, true
				a.state.BackgroundTasks = []contracts.BackgroundTask{
					{ID: "active", SessionID: firstID, Title: "Active check", Status: "running"},
					{ID: "done", SessionID: firstID, Title: "Finished check", Status: "completed", Command: "echo result"},
					{ID: "failed", SessionID: firstID, Title: "Failed check", Status: "failed"},
					{ID: "other", SessionID: secondID, Title: "Unrelated check", Status: "running"},
				}
				tt := ui.NewTester(a.View, float32(width), 880)
				tt.SetLocale("zh-CN")
				tt.Advance(300 * time.Millisecond)
				if !tt.HasText("后台任务") || !tt.HasText("Active check") {
					t.Fatal("running background task was not displayed for the current conversation")
				}
				if tt.HasText("Finished check") || tt.HasText("Failed check") {
					t.Fatal("finished background tasks were displayed")
				}
				if tt.HasText("Unrelated check") {
					t.Fatal("background task of another conversation was displayed")
				}
				if _, ok := tt.Find("停止任务: Active check"); !ok {
					t.Fatal("running task is missing its stop action")
				}
				if _, ok := tt.Find("停止任务: Finished check"); ok {
					t.Fatal("completed task offers a stop action")
				}
				if !tt.HasText("2") {
					t.Fatal("expected the completed and failed records in the finished count")
				}
				if err := tt.Click("已完成"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "background-tasks" {
					t.Fatal("finished count did not open the background tasks tab")
				}
				workspace := ui.NewTester(a.workspace.View, float32(width), 880)
				workspace.SetLocale("zh-CN")
				workspace.Frame()
				for _, label := range []string{"Active check", "Finished check", "Failed check"} {
					if !workspace.HasText(label) {
						t.Fatalf("background tasks tab did not list %q", label)
					}
				}
				if workspace.HasText("Unrelated check") {
					t.Fatal("background tasks tab included another conversation")
				}
				if err := workspace.Click("Finished check"); err != nil {
					t.Fatal(err)
				}
				if a.workspace.ActiveKind() != "background-task" || !workspace.HasText("echo result") {
					t.Fatalf("task details did not open: %v", workspace.Texts())
				}

			})
		}
	}
}

func TestSessionInfoKeepsBackgroundTaskHistoryWithoutRunningTasks(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.state.Settings.General.Language = "zh-CN"
	a.right, a.files = false, false
	a.expanded["session-info-user"], a.expanded["session-info"] = true, true
	a.state.BackgroundTasks = []contracts.BackgroundTask{
		{ID: "done", SessionID: firstID, Title: "Finished check", Status: "completed"},
	}
	tt := ui.NewTester(a.View, 1400, 880)
	tt.SetLocale("zh-CN")
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("后台任务") || !tt.HasText("已完成") || tt.HasText("Finished check") {
		t.Fatal("finished-only group should show its history link with no inline task")
	}
}

func TestSessionDeleteDialogDimsSessionInfo(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		for _, width := range []int{900, 1700} {
			t.Run(fmt.Sprintf("%s-%d", mode, width), func(t *testing.T) {
				a := testApp(t)
				firstID := a.state.Sessions[0].ID
				a.selectSession(firstID)
				a.state.Settings.Appearance.Mode = mode
				a.state.Settings.Appearance.ThemeID = "gcode-" + mode
				a.state.Settings.General.Language = "zh-CN"
				a.right, a.files = false, false
				a.expanded["session-info-user"], a.expanded["session-info"] = true, true
				tt := ui.NewTester(a.View, float32(width), 880)
				tt.SetLocale("zh-CN")
				tt.Advance(300 * time.Millisecond)
				info, ok := tt.Find(a.t("Changes"))
				if !ok {
					t.Fatal("session information card missing")
				}
				x, y := int(info.X+3), int(info.Y+3)
				before := tt.Image().RGBAAt(x, y)
				captureWorkbenchAudit(t, tt, fmt.Sprintf("session-info-%s-%d", mode, width))
				a.sidebarUI.deleteID = a.sessionID
				a.sidebarUI.dialogs().deleteSession.Set(true)
				tt.Frame()
				tt.Advance(300 * time.Millisecond)
				after := tt.Image().RGBAAt(x, y)
				captureWorkbenchAudit(t, tt, fmt.Sprintf("delete-session-%s-%d", mode, width))
				if float32(after.R) > float32(before.R)*.75 || float32(after.G) > float32(before.G)*.75 || float32(after.B) > float32(before.B)*.75 {
					t.Fatalf("session info was not dimmed by modal: before=%v after=%v", before, after)
				}
				if title := sidebarSession(t, a, a.sessionID).Title; title == "" || !tt.HasText(title) {
					t.Fatalf("delete confirmation is missing the target title %q", title)
				}
				if !tt.HasText("删除后，该对话将无法找回。如果只是想从列表中隐藏，可以使用归档操作。") {
					t.Fatal("irreversible deletion and archive guidance missing")
				}
				// Intentionally send a pointer press to the covered
				// background. A named click rejects this target before
				// dispatch, so it would not exercise modal blocking.
				tt.ClickAt(ui.Point{X: info.X + info.W/2, Y: info.Y + info.H/2})
				if a.right {
					t.Fatal("modal allowed the background session-info action")
				}
				tt.Frame()
				a.sidebarUI.dialogs().deleteSession.Set(true)
				tt.Frame()
				if err := tt.Click(a.t("Cancel")); err != nil {
					t.Fatal(err)
				}
				if a.sidebarUI.dialogs().deleteSession.Peek() || sidebarSession(t, a, firstID).ID != firstID {
					t.Fatal("cancel did not preserve the conversation")
				}
				a.sidebarUI.dialogs().deleteSession.Set(true)
				tt.Frame()
				tt.Key(0, ui.KeyEscape)
				if a.sidebarUI.dialogs().deleteSession.Peek() {
					t.Fatal("Escape did not dismiss deletion")
				}
				tt.Frame()
				if err := tt.Click(a.t("Changes")); err != nil {
					t.Fatal(err)
				}
				if !a.right {
					t.Fatal("session-info action did not recover after dismissal")
				}
			})
		}
	}
}
