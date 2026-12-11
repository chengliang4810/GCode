package main

import (
	"math"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestNarrowProjectHeaderShowsItsTitleAndRealDevice(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen, a.projectID = screenSessions, "work"
	a.link.host, a.link.phase = "https://workstation.test", phaseLive
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "work", Name: "Project"}},
		Sessions: []contracts.Session{{ID: "s1", ProjectID: "work", Title: "Open session"}},
	}
	const width = 360
	tt := ui.NewTester(a.view, width, 800)
	title, found := tt.AccessByRole(ui.RoleHeading, "Project (1)")
	if !found || math.Abs(float64(title.Bounds.X+title.Bounds.W/2-width/2)) > 1 {
		t.Fatalf("project title is absent or out of center: %+v", title)
	}
	device, found := tt.Find(a.deviceLabel())
	if !found || device.Y <= title.Bounds.Y || math.Abs(float64(device.X+device.W/2-width/2)) > 1 {
		t.Fatalf("selected device subtitle is absent or misplaced: %+v", device)
	}
	row, found := tt.Find("Open session")
	if !found {
		t.Fatal("missing session row")
	}
	for _, notice := range []string{"Connection lost", strings.Repeat("Connection lost. ", 30), ""} {
		a.notice = notice
		a.repaint()
		tt.Frame()
		if notice != "" {
			if err := tt.Click(notice); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if !tt.HasText(notice) {
				t.Fatal("feedback details did not open")
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
		}
		if current, ok := tt.Find("Open session"); !ok || current != row {
			t.Fatalf("feedback changed session bounds: %v -> %v", row, current)
		}
	}
	back := buttonBox(t, tt, a.t("Back"))
	actions, found := tt.Find(a.t("Project actions"))
	if !found {
		t.Fatal("project actions are missing")
	}
	if back.X+back.W >= title.Bounds.X || actions.X <= title.Bounds.X+title.Bounds.W {
		t.Fatalf("project header actions overlap the title: %v / %v / %v", back, title.Bounds, actions)
	}
	if _, found := tt.AccessByRole(ui.RoleTab, a.t("Files")); found {
		t.Fatal("narrow project detail shows the root navigation")
	}
	if err := tt.Click(a.t("Back")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, found := tt.AccessByRole(ui.RoleButton, a.deviceLabel()); found {
		t.Fatal("project back restored the removed device selector")
	}
	if _, found := tt.AccessByRole(ui.RoleTab, a.t("Files")); !found {
		t.Fatal("project back did not restore the root navigation")
	}
}

func TestProjectConversationSubtitlesUseMessageOrKnownHostStatus(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	a.screen, a.projectID = screenSessions, "work"
	a.link.host, a.link.phase = "https://workstation.test", phaseLive
	const providerID = "provider-opaque/model"
	a.link.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "work", Name: "Project"}},
		Sessions: []contracts.Session{
			{ID: "body", ProjectID: "work", Title: "Visible body", ModelID: providerID, LastOutcome: "completed"},
			{ID: "settled", ProjectID: "work", Title: "Settled session", ModelID: providerID, LastOutcome: "completed"},
			{ID: "waiting", ProjectID: "work", Title: "Waiting session", ModelID: providerID, Status: contracts.AwaitingInput},
			{ID: "stopping", ProjectID: "work", Title: "Stopping session", ModelID: providerID, Status: contracts.Working},
			{ID: "cold", ProjectID: "work", Title: "Cold cache", ModelID: providerID, Status: contracts.Idle},
		},
		Messages: map[string][]contracts.Message{
			"body": {{Role: "assistant", Blocks: []contracts.Block{
				{Kind: "text", Text: "测试完成。\n\t已修复分页。"},
			}}},
		},
		Runs: []contracts.Run{{SessionID: "stopping", Status: contracts.RunStatusStopping}},
	}
	tt := ui.NewTester(a.view, 360, 800)
	for _, want := range []string{"测试完成。 已修复分页。", "已完成", "等待输入", "正在停止…"} {
		if !tt.HasText(want) {
			t.Fatalf("project list lost the subtitle %q: %v", want, tt.Texts())
		}
	}
	cold := rowInfo(t, tt, "Cold cache")
	if strings.Contains(cold.Name, ", ") || tt.HasText(providerID) || tt.HasText(" messages") {
		t.Fatalf("unknown body was presented as an invented subtitle: %+v %v", cold, tt.Texts())
	}
}
