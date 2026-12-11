package main

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func TestMobileConversationSearchMatchesAcrossProjects(t *testing.T) {
	l := newLink()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	l.mirror.state = contracts.Snapshot{
		Projects: []contracts.Project{{ID: "one", Name: "Alpha"}, {ID: "two", Path: `D:\work\Release`}},
		Devices:  []contracts.Device{{ID: "workstation", Name: "Studio"}},
		Sessions: []contracts.Session{
			{ID: "title", ProjectID: "one", Title: "Release 测试", Branch: "stable", DeviceID: "workstation", UpdatedAt: now},
			{ID: "project", ProjectID: "two", Title: "测试记录", Branch: "stable", UpdatedAt: now.Add(time.Hour)},
			{ID: "archived", Title: "Release 测试", Archived: true, UpdatedAt: now.Add(2 * time.Hour)},
			{ID: "side", Title: "Release 测试", SideChat: true, UpdatedAt: now},
			{ID: "child", Title: "Release 测试", ParentSessionID: "title", UpdatedAt: now},
			{ID: "agent", Title: "Release 测试", SubagentType: "worker", UpdatedAt: now},
		},
	}
	for _, tc := range []struct {
		name, query, current string
		want                 []string
	}{
		{name: "recent active conversations", want: []string{"project", "title"}},
		{name: "recent excludes current", current: "project", want: []string{"title"}},
		{name: "rank title before project and include archive", query: " RELease  测试 ", want: []string{"title", "project", "archived"}},
		{name: "branch and project", query: "stable alpha", want: []string{"title"}},
		{name: "device in host projection", query: "stuDIO 测试", want: []string{"title"}},
		{name: "unassigned and selected host", query: "未分配 laptop", want: []string{"archived"}},
		{name: "all terms must match", query: "release unrelated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := l.searchConversations(tc.query, tc.current, "Laptop", "未分配")
			var ids []string
			for _, row := range rows {
				ids = append(ids, row.id)
			}
			if !slices.Equal(ids, tc.want) {
				t.Errorf("search found %v, want %v", ids, tc.want)
			}
		})
	}
}

func TestMobileConversationSearchNavigation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		width      int
		height     int
		keyboardY  int
		theme      *ui.Theme
		byKeyboard bool
	}{
		{name: "narrow light touch", width: 320, height: 800, keyboardY: 460, theme: ui.LightTheme()},
		{name: "wide dark keyboard", width: 800, height: 360, keyboardY: 310, theme: ui.DarkTheme(), byKeyboard: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.language = i18n.Chinese
			a.projectQuery.Set("Alpha")
			a.link.phase = phaseLive
			a.link.mirror.state = contracts.Snapshot{
				Projects: []contracts.Project{{ID: "one", Name: "Alpha"}, {ID: "two", Name: "Beta"}},
				Sessions: []contracts.Session{
					{ID: "a", ProjectID: "one", Title: "项目计划"},
					{ID: "b", ProjectID: "two", Title: "归档测试", Branch: "main", Archived: true},
				},
				Messages: map[string][]contracts.Message{"b": {{
					ID: "msg", SessionID: "b", Role: "assistant",
					Blocks: []contracts.Block{{ID: "text", Kind: "text", Text: "这是搜索结果对应的正文。"}},
				}}},
			}
			tt := ui.NewTester(func() { c := ui.Current(); c.SetTheme(tc.theme); a.view() }, float32(tc.width), float32(tc.height))
			label := a.t("Search conversations")
			if tc.byKeyboard {
				tt.Key(0, ui.KeyTab)
				if opener, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !opener.Focused {
					t.Fatalf("search opener not focused: %+v", opener)
				}
				tt.Key(0, ui.KeyEnter)
			} else if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			if _, ok := tt.AccessByRole(ui.RoleDialog, label); !ok {
				t.Fatal("named search dialog is missing")
			}
			if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || !field.Focused {
				t.Fatalf("search input did not receive initial focus: %+v", field)
			}
			if _, ok := tt.AccessByRole(ui.RoleTextField, a.t("Search")); ok {
				t.Fatal("project search is accessible through the modal")
			}
			if _, ok := tt.AccessByRole(ui.RoleStatus, a.t("Recent Threads")); !ok {
				t.Fatal("recent conversations have no accessible status")
			}
			tt.Type("不存在")
			if _, ok := tt.AccessByRole(ui.RoleStatus, a.t("No results")); !ok {
				t.Fatalf("no-results status missing: %v", tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			if opener, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !opener.Focused {
				t.Fatalf("Escape did not restore focus to search opener: %+v", opener)
			}
			tt.Key(0, ui.KeyEnter)
			if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || field.Value != "" {
				t.Fatalf("reopening did not clear the query: %+v", field)
			}
			tt.Key(0, ui.KeyBack)
			if opener, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !opener.Focused {
				t.Fatalf("system Back did not close search and restore focus: %+v", opener)
			}
			tt.Key(0, ui.KeyEnter)
			tt.SetInsets(24, 0, float32(tc.height-tc.keyboardY), 0)
			tt.Type("BETA 测试")
			name := "归档测试, " + joinReading("Beta", "main", a.t(i18n.ArchivedConversation))
			result, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok || !result.Focusable || result.Bounds.H == 0 || result.Bounds.Y+result.Bounds.H > float32(tc.keyboardY) {
				t.Fatalf("search result inaccessible above keyboard: %+v, texts=%v", result, tt.Texts())
			}
			if tc.byKeyboard {
				tt.Key(ui.Shift, ui.KeyTab)
				if focused, _ := tt.AccessByRole(ui.RoleButton, name); !focused.Focused {
					t.Fatalf("Shift+Tab did not wrap to the result: %+v", focused)
				}
				tt.Key(0, ui.KeyTab)
				tt.Key(0, ui.KeyTab)
				if closeButton, ok := tt.AccessByRole(ui.RoleButton, a.t("Close search")); !ok || !closeButton.Focused {
					t.Fatalf("Tab did not reach the close button: %+v", closeButton)
				}
				tt.Key(0, ui.KeyTab)
				tt.Key(0, ui.KeyEnter)
			} else {
				tt.ClickAt(ui.Point{X: result.Bounds.X + result.Bounds.W/2, Y: result.Bounds.Y + result.Bounds.H/2})
			}
			tt.SetInsets(24, 0, 0, 0)
			if a.openSession != "b" || a.screen != screenTranscript || !tt.HasText("这是搜索结果对应的正文。") {
				t.Fatalf("result did not open the correct transcript: %q %v", a.openSession, tt.Texts())
			}
			if _, ok := tt.AccessByRole(ui.RoleDialog, label); ok {
				t.Fatal("search remained open after navigating to the result")
			}
			if a.projectQuery.Peek() != "Alpha" {
				t.Fatalf("project filter was changed by global search: %q", a.projectQuery.Peek())
			}
		})
	}
}
