package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSidebarProjectNewConversationHoverAndTarget(t *testing.T) {
	root := initDesktopRepo(t)
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{264, 350} {
			t.Run(fmt.Sprintf("dark-%v-width-%g", dark, width), func(t *testing.T) {
				a := gitProjectApp(t, root)
				a.state.Settings.General.Language = "zh-CN"
				a.sidebarWidth = width
				a.state.Settings.Appearance.Mode = "light"
				if dark {
					a.state.Settings.Appearance.Mode = "dark"
					a.state.Settings.Appearance.FontSize = 20
				}
				a.saveSettings()
				target := a.state.Projects[0]
				oldProject := addDesktopProject(t, a)
				previous := addDesktopSession(t, a, oldProject, "Previous conversation")
				a.selectSession(previous)
				a.draft = "Keep the existing conversation draft"
				a.attachments = []contracts.Attachment{{Name: "existing.txt"}}
				a.expanded["project:"+target.ID] = true
				count := len(a.state.Sessions)
				tt := ui.NewTester(a.View, 1320, 1000)
				tt.SetLocale(a.state.Settings.General.Language)
				label := "在 Project 中新建对话"
				if _, ok := tt.Find(label); ok {
					t.Fatal("project action is visible without hover or focus")
				}
				project, ok := tt.Find("Project")
				if !ok {
					t.Fatal("target project missing")
				}
				tt.MoveTo(ui.Point{X: project.X + 40, Y: project.Y + project.H/2})
				tt.Frame()
				action, ok := tt.Find(label)
				if !ok || action.X+action.W > project.X+project.W || action.X < project.X+project.W/2 {
					t.Fatalf("hover action missing or not at the row's end: row=%+v action=%+v", project, action)
				}
				tt.MoveTo(ui.Point{X: action.X + action.W/2, Y: action.Y + action.H/2})
				tt.Frame()
				if _, ok := tt.Find(label); !ok {
					t.Fatal("action vanished while moving onto it")
				}
				tt.MoveTo(ui.Point{X: 800, Y: 120})
				tt.Frame()
				if _, ok := tt.Find(label); ok {
					t.Fatal("action remained visible after leaving the row")
				}
				tt.MoveTo(ui.Point{X: project.X + 40, Y: project.Y + project.H/2})
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				if a.sessionID != "" || a.route != "chat" || a.projectID != target.ID || a.deviceID != target.DeviceID || a.branch != target.Branch {
					t.Fatalf("new canvas used the old destination: session=%q project=%q device=%q branch=%q",
						a.sessionID, a.projectID, a.deviceID, a.branch)
				}
				if a.draft != "" || len(a.attachments) != 0 || a.workspace.ProjectID != target.ID {
					t.Fatal("new canvas did not clear or retarget its workspace")
				}
				if !a.expanded["project:"+target.ID] || len(a.state.Sessions) != count {
					t.Fatal("new button toggled the project or prematurely created a session")
				}
				old := a.sessionStates[previous]
				if old.Draft != "Keep the existing conversation draft" || len(old.Attachments) != 1 {
					t.Fatal("new project conversation discarded the old conversation's draft")
				}
			})
		}
	}
}
