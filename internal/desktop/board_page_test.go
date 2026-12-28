package desktop

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/board"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
)

func boardTester(t *testing.T, app *App, width float32) *ui.Tester {
	t.Helper()
	app.route = "boards"
	app.boardUI.refreshPage()
	tt := ui.NewTester(func() {
		ui.Current().SetTheme(app.palette.UI())
		app.boardPage()
		app.toastView()
	}, width, 720)
	t.Cleanup(tt.Close)
	tt.Frame()
	return tt
}

func clickBoard(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(200 * time.Millisecond)
}

func TestBoardPageNeedsProject(t *testing.T) {
	app, _ := settingsTestApp(t)
	app.OpenRoute("boards")
	tt := ui.NewTester(app.View, 900, 720)
	t.Cleanup(tt.Close)
	if !tt.HasText("Add a project to create a board.") {
		t.Fatalf("missing empty state: %v", tt.Texts())
	}
	clickBoard(t, tt, "Add project")
	if _, ok := tt.AccessByRole(ui.RoleDialog, "New project picker"); !ok {
		t.Fatalf("project picker missing: %v", tt.Texts())
	}
}

func TestBoardPageAutoRunIsOptIn(t *testing.T) {
	for _, action := range []string{"开始任务", "自动运行"} {
		t.Run(action, func(t *testing.T) {
			app, core := settingsTestApp(t)
			settings := desktopSnapshot(t, core).Settings
			settings.General.Language = i18n.Chinese
			desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
			desktopExecute(t, core, contracts.CreateProject{
				ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "本地项目"},
			})
			app.apply(desktopSnapshot(t, core))
			app.OpenRoute("boards")
			tt := ui.NewTester(app.View, 1360, 860)
			t.Cleanup(tt.Close)
			tt.SetLocale(i18n.Native(i18n.Chinese))
			tt.Frame()
			click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
			click("新建看板")
			if field, ok := tt.AccessByRole(ui.RolePopUpButton, "智能体"); !ok || field.Value != "默认" {
				t.Fatalf("missing localized default agent: %+v", field)
			}
			click("看板名称")
			tt.Type("项目验收")
			click("保存")
			for _, label := range []string{"待办", "进行中", "待验收", "已完成"} {
				if !tt.HasExactText(label) {
					t.Fatalf("missing column %q in %v", label, tt.Texts())
				}
			}
			click("新建卡片")
			click("卡片标题")
			tt.Type("检查发布说明")
			click("保存")
			snapshot := desktopSnapshot(t, core)
			if len(snapshot.Boards) != 1 || snapshot.Boards[0].AutoRun || len(snapshot.Boards[0].Cards) != 1 {
				t.Fatalf("expected a manual board with one task: %+v", snapshot.Boards)
			}
			card := snapshot.Boards[0].Cards[0]
			if card.Column != contracts.BoardTodo || !card.StartedAt.IsZero() || card.DispatchID != "" ||
				card.SessionID != "" || len(snapshot.Sessions) != 0 {
				t.Fatalf("a new card was dispatched without user input: %+v", card)
			}
			// The isolated host has no provider. Only an explicit start can reach its model check.
			click(action)
			after := awaitDesktopSnapshot(t, core, "", func(snapshot contracts.Snapshot) bool {
				return snapshot.Boards[0].Cards[0].Error != ""
			})
			app.apply(after)
			tt.Frame()
			task := after.Boards[0].Cards[0]
			if task.StartedAt.IsZero() || task.Column != contracts.BoardTodo ||
				after.Boards[0].AutoRun != (action == "自动运行") || !tt.HasText(app.t(task.Error)) {
				t.Fatalf("task launch failure did not return to todo: %+v, view: %v", task, tt.Texts())
			}
		})
	}
}

func TestBoardPageProjectModelAndEffort(t *testing.T) {
	app, core := settingsTestApp(t)
	for _, name := range []string{"Client", "Server"} {
		desktopExecute(t, core, contracts.CreateProject{
			ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: name},
		})
	}
	app.apply(desktopSnapshot(t, core))
	first, second := app.state.Projects[0], app.state.Projects[1]
	app.projectID = first.ID
	app.state.Projects[1].ModelChoices = &contracts.ModelChoices{
		Providers: []contracts.Provider{
			{ID: "local", Name: "Local", Enabled: true},
			{ID: "disabled", Name: "Disabled"},
		},
		Models: []contracts.Model{
			{ID: "local/a", ProviderID: "local", Label: "A", ReasoningLevels: []string{"low", "high"}},
			{ID: "local/b", ProviderID: "local", Label: "B"},
			{ID: "disabled/c", ProviderID: "disabled", Label: "C"},
		},
	}
	tt := boardTester(t, app, 900)
	click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
	click("New board")
	click("Board name")
	tt.Type("Project board")
	click("Project")
	click(second.Path)
	click("Model")
	if tt.HasText("Disabled/C") {
		t.Fatal("disabled provider is offered")
	}
	click("Local/A")
	choices := app.state.Projects[1].ModelChoices
	click("Save")
	snapshot := desktopSnapshot(t, core)
	if len(snapshot.Boards) != 1 || snapshot.Boards[0].ProjectID != second.ID || snapshot.Boards[0].ModelID != "local/a" {
		t.Fatalf("wrong board scope: %+v", snapshot.Boards)
	}
	for i := range app.state.Projects {
		if app.state.Projects[i].ID == second.ID {
			app.state.Projects[i].ModelChoices = choices
		}
	}
	click("New card")
	click("Card title")
	tt.Type("Model choice")
	click("Reasoning effort")
	click("high")
	click("Model")
	click("Local/B")
	if tt.HasText("Reasoning effort") {
		t.Fatal("inapplicable reasoning control is still visible")
	}
	click("Save")
	cards := desktopSnapshot(t, core).Boards[0].Cards
	if len(cards) != 1 || cards[0].ModelID != "local/b" || cards[0].ReasoningLevel != "" {
		t.Fatalf("card model choice = %+v", cards)
	}
}

func TestBoardPageAgentAssignment(t *testing.T) {
	app, core := settingsTestApp(t)
	settings := desktopSnapshot(t, core).Settings
	settings.Subagents = []contracts.SubagentProfile{
		{ID: "check-release", Name: "Release reviewer", Description: "Check the release", Prompt: "Review the release."},
		{ID: "inactive", Name: "Inactive agent", Description: "Do not offer", Disabled: true},
	}
	desktopExecute(t, core, contracts.UpdateSettings{Settings: &settings})
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Release"},
	})
	app.apply(desktopSnapshot(t, core))
	tt := boardTester(t, app, 360)
	click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
	checkAgent := func(want string) {
		t.Helper()
		if field, ok := tt.AccessByRole(ui.RolePopUpButton, "Agent"); !ok || field.Value != want {
			t.Fatalf("want agent %q, got %+v, view %v", want, field, tt.Texts())
		}
	}
	click("New board")
	click("Board name")
	tt.Type("Delivery")
	checkAgent("Default")
	click("Agent")
	if tt.HasText("Inactive agent") || !tt.HasExactText("General purpose") || !tt.HasExactText("Plan") {
		t.Fatalf("unexpected agent menu: %v", tt.Texts())
	}
	click("Explore")
	click("Save")
	click("New card")
	click("Card title")
	tt.Type("Inspect changes")
	checkAgent("Default")
	click("Save")
	click("New card")
	click("Card title")
	tt.Type("Check release")
	click("Agent")
	click("Release reviewer")
	click("Save")
	click("Check release")
	checkAgent("Release reviewer")
	click("Agent")
	click("Default")
	click("Cancel")
	click("Inspect changes")
	click("Agent")
	click("General purpose")
	click("Save")
	click("Inspect changes")
	checkAgent("General purpose")
	click("Agent")
	click("Default")
	click("Save")
	click("Edit board")
	checkAgent("Explore")
	click("Agent")
	click("Plan")
	click("Save")
	if !tt.HasExactText("Plan") || !tt.HasExactText("Release reviewer") {
		t.Fatalf("wrong card agents after changing board default: %v", tt.Texts())
	}
	root := app.state.Runtime.ConfigDirectory
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	service, err := board.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	saved := service.Snapshot()
	if len(saved) != 1 || saved[0].Agent != "Plan" || len(saved[0].Cards) != 2 ||
		saved[0].Cards[0].Agent != "" || saved[0].Cards[1].Agent != "check-release" {
		t.Fatalf("saved agent choices: %+v", saved)
	}
	for _, card := range saved[0].Cards {
		if err := service.Edit(contracts.EditBoard{
			Action: contracts.StartBoardCard, BoardID: saved[0].ID, CardID: card.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	jobs, err := service.TakeReady(time.Now())
	if err != nil || len(jobs) != 2 || jobs[0].Agent != "Plan" || jobs[1].Agent != "check-release" {
		t.Fatalf("dispatch agents: %+v, %v", jobs, err)
	}
}

func TestBoardPageRunningAgentIsReadOnly(t *testing.T) {
	app, _ := settingsTestApp(t)
	service, err := board.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	edit := func(cmd contracts.EditBoard) {
		t.Helper()
		if err := service.Edit(cmd); err != nil {
			t.Fatal(err)
		}
	}
	edit(contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{
		ProjectID: "release", Name: "Delivery", Agent: "Explore",
	}})
	b := service.Snapshot()[0]
	edit(contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: b.ID, Card: &contracts.BoardCard{Title: "Inspect changes"}})
	app.state.Boards = service.Snapshot()
	tt := boardTester(t, app, 360)
	click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
	click("Inspect changes")
	click("Agent")
	click("Plan")
	edit(contracts.EditBoard{Action: contracts.StartBoardCard, BoardID: b.ID, CardID: app.state.Boards[0].Cards[0].ID})
	if jobs, err := service.TakeReady(time.Now()); err != nil || len(jobs) != 1 || jobs[0].Agent != "Explore" {
		t.Fatalf("unsubmitted draft affected dispatch: %+v, %v", jobs, err)
	}
	b.Agent = "general-purpose"
	edit(contracts.EditBoard{Action: contracts.SaveBoard, Board: &b})
	app.state.Boards = service.Snapshot()
	app.boardUI.refreshPage()
	tt.Frame()
	agent, hasAgent := tt.AccessByRole(ui.RolePopUpButton, "Agent")
	save, hasSave := tt.AccessByRole(ui.RoleButton, "Save")
	if !hasAgent || !agent.Disabled || !hasSave || !save.Disabled || !tt.HasText("stop the running session") {
		t.Fatalf("card stayed editable after dispatch: %+v, %+v, %v", agent, save, tt.Texts())
	}
	click("Cancel")
	click("In progress")
	click("Inspect changes")
	if _, ok := tt.AccessByRole(ui.RolePopUpButton, "Agent"); ok || tt.HasExactText("Save") || !tt.HasExactText("Explore") {
		t.Fatalf("running card must show only its assigned agent: %v", tt.Texts())
	}
	click("Close")
}

func TestBoardPagePreservesUnlistedAgents(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Project"},
	})
	project := desktopSnapshot(t, core).Projects[0]
	desktopExecute(t, core, contracts.EditBoard{
		Action: contracts.SaveBoard, Board: &contracts.Board{ProjectID: project.ID, Name: "Board", Agent: "project-only"},
	})
	desktopExecute(t, core, contracts.EditBoard{
		Action: contracts.SaveBoardCard, BoardID: desktopSnapshot(t, core).Boards[0].ID,
		Card: &contracts.BoardCard{Title: "Investigate", Agent: "other-host"},
	})
	app.apply(desktopSnapshot(t, core))
	tt := boardTester(t, app, 900)
	click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
	click("Edit board")
	click("Increase parallel tasks")
	click("Save")
	click("Investigate")
	if field, ok := tt.AccessByRole(ui.RolePopUpButton, "Agent"); !ok || field.Value != "other-host" {
		t.Fatalf("unlisted card agent not shown: %+v", field)
	}
	click("Task description")
	tt.Type("Trace the issue")
	click("Save")
	b := desktopSnapshot(t, core).Boards[0]
	if b.Agent != "project-only" || b.Parallel != 2 || b.Cards[0].Agent != "other-host" || b.Cards[0].Body != "Trace the issue" {
		t.Fatalf("editing other fields changed an agent: %+v", b)
	}
}

func TestBoardPageEditAndReorder(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Board project"},
	})
	app.apply(desktopSnapshot(t, core))
	tt := boardTester(t, app, 1200)
	click := func(label string) { t.Helper(); clickBoard(t, tt, label) }
	click("New board")
	if toggle, ok := tt.AccessByRole(ui.RoleSwitch, "Auto-run"); !ok || toggle.Checked {
		t.Fatal("new boards must start with auto-run off")
	}
	click("Save")
	if !tt.HasText("Enter a board name.") {
		t.Fatalf("blank board did not keep the editor open: %v", tt.Texts())
	}
	click("Board name")
	tt.Type("First board")
	click("Decrease parallel tasks")
	click("Pause auto-run (host time)")
	tt.Type("bad range")
	click("Save")
	field, ok := tt.AccessByRole(ui.RoleTextField, "Board name")
	if !ok || field.Value != "First board" || !tt.HasText("invalid board pause range") {
		t.Fatalf("failed save lost draft or validation error: %v", tt.Texts())
	}
	click("Pause auto-run (host time)")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("21:00-05:00")
	click("Save")
	boards := desktopSnapshot(t, core).Boards
	if len(boards) != 1 || boards[0].Name != "First board" || boards[0].ProjectID != app.state.Projects[0].ID ||
		boards[0].AutoRun || boards[0].Parallel != 4 || boards[0].Pause != "21:00-05:00" {
		t.Fatalf("saved boards = %+v, view = %v", boards, tt.Texts())
	}
	click("Edit board")
	click("Increase parallel tasks")
	click("Save")
	click("Auto-run")
	if b := desktopSnapshot(t, core).Boards[0]; !b.AutoRun || b.Parallel != 5 || b.Pause != "21:00-05:00" {
		t.Fatalf("editing the board or enabling auto-run lost settings: %+v", b)
	}
	click("Auto-run")
	for _, title := range []string{"First card", "Second card"} {
		click("New card")
		click("Save")
		if !tt.HasText("Enter a card title.") {
			t.Fatal("missing empty title error")
		}
		click("Card title")
		tt.Type(title)
		click("Task description")
		tt.Type("Implement and verify changes")
		app.boardUI.refreshPage()
		tt.Frame()
		click("Save")
	}
	cards := desktopSnapshot(t, core).Boards[0].Cards
	if len(cards) != 2 || cards[0].Title != "First card" || cards[1].Body != "Implement and verify changes" {
		t.Fatalf("saved cards = %+v", cards)
	}
	first, ok := tt.Find("First card")
	second, found := tt.Find("Second card")
	if !ok || !found || first.Y+first.H > second.Y {
		t.Fatalf("card bounds = %+v, %+v", first, second)
	}
	tt.Drag(first.Center(), ui.Point{X: second.Center().X, Y: second.Y + second.H*.8})
	tt.Frame()
	if got := desktopSnapshot(t, core).Boards[0].Cards; got[0].ID != cards[1].ID || got[1].ID != cards[0].ID {
		t.Fatalf("drag did not change scheduling order: %+v", got)
	}
	click("Second card")
	click("Card title")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Edited card")
	click("Save")
	if !tt.HasText("Edited card") {
		t.Fatalf("updated title missing: %v", tt.Texts())
	}
	click("Card actions")
	click("Move down")
	if got := desktopSnapshot(t, core).Boards[0].Cards; got[0].ID != cards[0].ID {
		t.Fatalf("move menu did not reorder: %+v", got)
	}
	click("Card actions")
	click("Delete card")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if got := desktopSnapshot(t, core).Boards[0].Cards; len(got) != 2 {
		t.Fatal("escape deleted a card")
	}
	click("Card actions")
	click("Delete card")
	holdDelete(t, tt, "Confirm delete")
	if got := desktopSnapshot(t, core).Boards[0].Cards; len(got) != 1 || got[0].Title != "Edited card" {
		t.Fatalf("wrong card after delete: %+v", got)
	}
	click("New board")
	click("Board name")
	tt.Type("Another board")
	click("Save")
	if tt.HasText("Edited card") || !tt.HasText("Another board") {
		t.Fatal("new board was not selected")
	}
	click("Switch board")
	click("First board")
	if !tt.HasText("Edited card") {
		t.Fatal("switching boards did not restore cards")
	}
	click("Delete board")
	holdDelete(t, tt, "Confirm delete")
	if boards := desktopSnapshot(t, core).Boards; len(boards) != 1 || boards[0].Name != "Another board" {
		t.Fatalf("wrong board after delete: %+v", boards)
	}
}

func TestBoardPageReviewAndSendBack(t *testing.T) {
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	store, err := storage.Open(storage.Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	desktopExecute(t, core, contracts.CreateProject{
		ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Review project"},
	})
	project := desktopSnapshot(t, core).Projects[0]
	desktopExecute(t, core, contracts.CreateSession{ProjectID: project.ID, Name: "Task conversation"})
	session := desktopSnapshot(t, core).Sessions[0]
	desktopExecute(t, core, contracts.EditBoard{
		Action: contracts.SaveBoard,
		Board:  &contracts.Board{ProjectID: project.ID, Name: "Review board", Parallel: 1},
	})
	id := desktopSnapshot(t, core).Boards[0].ID
	desktopExecute(t, core, contracts.EditBoard{
		Action: contracts.SaveBoardCard, BoardID: id, Card: &contracts.BoardCard{Title: "Verify work"},
	})
	card := desktopSnapshot(t, core).Boards[0].Cards[0]
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	service, err := board.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Edit(contracts.EditBoard{
		Action: contracts.StartBoardCard, BoardID: id, CardID: card.ID,
	}); err != nil {
		t.Fatal(err)
	}
	jobs, err := service.TakeReady(time.Now())
	if err != nil || len(jobs) != 1 {
		t.Fatalf("reserve task: %+v %v", jobs, err)
	}
	if err := service.Bind(jobs[0].DispatchID, session.ID); err != nil {
		t.Fatal(err)
	}
	if changed, err := service.Sync(session.ID, contracts.Idle, "Work ready", ""); err != nil || !changed {
		t.Fatalf("finish task: %t %v", changed, err)
	}
	reopened, err := storage.Open(storage.Options{Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	running, err := host.Open(host.Options{Storage: reopened})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = running.Close() })
	app, _ := settingsAppForCore(t, running)
	tt := boardTester(t, app, 1200)
	if !tt.HasText("Work ready") {
		t.Fatalf("result missing: %v", tt.Texts())
	}
	clickBoard(t, tt, "Accept")
	if got := desktopSnapshot(t, running).Boards[0].Cards[0]; got.Column != contracts.BoardDone {
		t.Fatalf("accept did not persist: %+v", got)
	}
	clickBoard(t, tt, "Reopen for review")
	review, ok := tt.Find("Verify work")
	todo, found := tt.Find("To do")
	if !ok || !found {
		t.Fatalf("missing source or target: %v", tt.Texts())
	}
	tt.Drag(review.Center(), todo.Center())
	tt.Advance(200 * time.Millisecond)
	if !tt.HasText("What needs to change?") {
		t.Fatalf("dragging to todo skipped feedback: %v", tt.Texts())
	}
	tt.Type("Please cover empty inputs")
	clickBoard(t, tt, "Send back")
	got := desktopSnapshot(t, running).Boards[0].Cards[0]
	if got.Column != contracts.BoardTodo || got.Feedback != "Please cover empty inputs" || got.SessionID != session.ID {
		t.Fatalf("sent back card = %+v", got)
	}
	clickBoard(t, tt, "Open conversation")
	if app.route != "chat" || app.sessionID != session.ID {
		t.Fatalf("conversation not opened: %s %s", app.route, app.sessionID)
	}
}

func TestBoardDeletionClosesOnlyTheRemovedGap(t *testing.T) {
	app, core := settingsTestApp(t)
	desktopExecute(t, core, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir(), Name: "Release"}})
	projectID := desktopSnapshot(t, core).Projects[0].ID
	desktopExecute(t, core, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{Name: "Work", ProjectID: projectID, Parallel: 1}})
	id := desktopSnapshot(t, core).Boards[0].ID
	for _, title := range []string{"Prepare", "Review", "Publish"} {
		desktopExecute(t, core, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: id, Card: &contracts.BoardCard{Title: title}})
	}
	app.apply(desktopSnapshot(t, core))
	tt := boardTester(t, app, 1200)
	tt.SetReduceMotion(false)
	tt.Advance(time.Second)
	bounds := func(title string) ui.Rect {
		t.Helper()
		box, ok := tt.Find(title)
		if !ok {
			t.Fatalf("card %s missing", title)
		}
		return box
	}
	first, middle, last := bounds("Prepare"), bounds("Review"), bounds("Publish")
	desktopExecute(t, core, contracts.EditBoard{Action: contracts.DeleteBoardCard, BoardID: id, CardID: app.state.Boards[0].Cards[1].ID})
	app.apply(desktopSnapshot(t, core))
	tt.Frame()
	if _, ok := tt.Find("Review"); ok {
		t.Fatal("removed card is still interactive")
	}
	for _, interval := range []time.Duration{0, 42 * time.Millisecond} {
		tt.Advance(interval)
		if got := bounds("Prepare"); got != first {
			t.Fatalf("card above the removed row jumped from %v to %v", first, got)
		}
	}
	during := bounds("Publish")
	tt.Advance(400 * time.Millisecond)
	end := bounds("Publish")
	if during.Y >= last.Y || during.Y <= end.Y || end.Y != middle.Y || bounds("Prepare") != first {
		t.Fatalf("removed gap %v, lower card %v -> %v -> %v", middle, last, during, end)
	}
}

func TestBoardDetailsExpandFromSelectedCard(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		t.Run(fmt.Sprint(reduced), func(t *testing.T) {
			app, _ := settingsTestApp(t)
			app.state.Projects = []contracts.Project{{ID: "p", Name: "Project", Path: t.TempDir()}}
			app.state.Boards = []contracts.Board{{
				ID: "b", Name: "Release", ProjectID: "p", Cards: []contracts.BoardCard{
					{ID: "a", Title: "Prepare", Column: contracts.BoardTodo},
					{ID: "b", Title: "Verify", Column: contracts.BoardTodo},
				},
			}}
			app.route = "boards"
			tt := ui.NewTester(func() {
				ui.Current().SetTheme(app.palette.UI())
				if reduced {
					ui.Current().SetMotion(ui.MotionReduced)
				} else {
					ui.Current().SetMotion(ui.MotionFull)
				}
				app.boardPage()
			}, 1200, 750)
			t.Cleanup(tt.Close)
			tt.Advance(time.Second)
			card, ok := tt.Find("Verify")
			if !ok {
				t.Fatal("card not visible")
			}
			if err := tt.Click("Verify"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			start, ok := tt.Find("Edit card")
			if !ok {
				t.Fatal("no detail dialog")
			}
			tt.Advance(350 * time.Millisecond)
			final, ok := tt.Find("Edit card")
			if !ok || final.W < 500 || start.W < card.W-2 ||
				(reduced && start != final) || (!reduced && (start.W >= final.W-20 || start.X >= final.X-20)) {
				t.Fatalf("reduced=%v, card=%+v start=%+v final=%+v", reduced, card, start, final)
			}
			field, ok := tt.AccessByRole(ui.RoleTextField, "Card title")
			if !ok || field.Value != "Verify" {
				t.Fatalf("selected wrong card: %+v", field)
			}
		})
	}
}

func TestBoardPageColumnLayout(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []float32{360, 620, 1200} {
			t.Run(fmt.Sprintf("dark=%t/width=%.0f", dark, width), func(t *testing.T) {
				app, _ := settingsTestApp(t)
				theme := "gcode-light"
				if dark {
					theme = "gcode-dark"
				}
				app.palette = design.Palette(theme, dark)
				name := "Release " + strings.Repeat("2026.Q4 ", 24)
				longTitle := "Track " + strings.Repeat("跨项目进度 ", 30)
				app.state.Projects = []contracts.Project{{ID: "p", Name: "App", Path: strings.Repeat("/workspace", 30)}}
				app.state.Boards = []contracts.Board{{
					ID: "b", Name: name, ProjectID: "p", AutoRun: true, Parallel: 5, Pause: "22:00-08:00",
					Cards: []contracts.BoardCard{
						{ID: "1", Column: contracts.BoardTodo, Title: longTitle, Body: strings.Repeat("Read docs. ", 200)},
						{ID: "2", Column: contracts.BoardDoing, Title: "Deploy preview", NeedsYou: true},
						{ID: "3", Column: contracts.BoardReview, Title: "Review changes", Result: strings.Repeat("verify ", 230)},
						{ID: "4", Column: contracts.BoardDone, Title: "Release notes"},
					},
				}}
				tt := boardTester(t, app, width)
				tt.Frame()
				first, ok := tt.Find(longTitle)
				if !ok || first.X < 0 || first.X+first.W > width || first.H > 320 {
					t.Fatalf("first card bounds = %+v", first)
				}
				if _, ok := tt.Find("New card"); !ok {
					t.Fatalf("new card action missing: %v", tt.Texts())
				}
				if width < 900 {
					for range 4 {
						if app.boardUI.horizontal.X() >= app.boardUI.horizontal.MaxX() {
							break
						}
						clickBoard(t, tt, "Next column")
					}
				} else if app.boardUI.horizontal.MaxX() != 0 {
					t.Fatalf("unexpected wide pane overflow: %v", app.boardUI.horizontal.MaxX())
				}
				last, ok := tt.Find("Release notes")
				if !ok || last.X < 0 || last.X+last.W > width+1 {
					t.Fatalf("last column is unreachable: %+v", last)
				}
				if width-last.X-last.W > 24 {
					t.Fatalf("lanes leave unused space at the right: %+v", last)
				}
				clickBoard(t, tt, "New card")
				clickBoard(t, tt, "Agent")
				clickBoard(t, tt, "Explore")
				clickBoard(t, tt, "Card title")
				tt.Type("保留编辑内容")
				app.state.Boards[0].Cards = app.state.Boards[0].Cards[1:]
				app.boardUI.refreshPage()
				tt.Frame()
				if field, ok := tt.AccessByRole(ui.RoleTextField, "Card title"); !ok || field.Value != "保留编辑内容" {
					t.Fatalf("board refresh cleared the card draft: %+v", field)
				}
				if field, ok := tt.AccessByRole(ui.RolePopUpButton, "Agent"); !ok || field.Value != "Explore" ||
					field.Offscreen || field.Bounds != field.UnclippedBounds {
					t.Fatalf("agent choice lost or clipped after refresh: %+v", field)
				}
				tt.Key(0, ui.KeyEscape)
				tt.Frame()
				if tt.HasText(longTitle) || tt.HasText("保留编辑内容") {
					t.Fatal("closed editor or stale card still present")
				}
			})
		}
	}
}

func TestBoardPageLargeTextAndScroll(t *testing.T) {
	app, _ := settingsTestApp(t)
	b := contracts.Board{ID: "release", Name: "Release testing", Parallel: 3}
	for i := range 18 {
		b.Cards = append(b.Cards, contracts.BoardCard{
			ID: fmt.Sprintf("id%d", i), Title: fmt.Sprintf("Task %d", i), Column: contracts.BoardTodo,
		})
	}
	b.Cards = append(b.Cards, contracts.BoardCard{
		ID: "final", Title: "Final checks", Column: contracts.BoardReview, Result: strings.Repeat("All clear. ", 200),
	})
	app.state.Boards = []contracts.Board{b}
	tt := ui.NewTester(func() {
		theme := app.palette.UI()
		theme.FontSize = 22
		ui.Current().SetTheme(theme)
		app.boardPage()
	}, 360, 720)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	first, ok := tt.Find("Task 0")
	if !ok || first.H <= 0 {
		t.Fatal("first card missing")
	}
	tt.Scroll(first.Center(), 0, 460)
	tt.Advance(300 * time.Millisecond)
	before := app.boardUI.columns[0].Y()
	if before <= 0 {
		t.Fatal("the todo column did not scroll")
	}
	app.boardUI.refreshPage()
	tt.Frame()
	tt.Frame()
	if got := app.boardUI.columns[0].Y(); got != before {
		t.Fatalf("refresh moved the scroll position from %g to %g", before, got)
	}
	clickBoard(t, tt, "Awaiting review")
	for _, name := range []string{"Final checks", "Accept", "Send back", "New card"} {
		bounds, ok := tt.Find(name)
		if !ok || bounds.X < 0 || bounds.X+bounds.W > 360 || bounds.Y+bounds.H > 720 {
			t.Fatalf("large text clips %q: %+v", name, bounds)
		}
	}
	clickBoard(t, tt, "Send back")
	if field, ok := tt.AccessByRole(ui.RoleTextField, "Feedback"); !ok || !field.Focused {
		t.Fatalf("feedback field not focused: %+v", field)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.boardUI.open.Peek() {
		t.Fatal("escape did not dismiss the feedback dialog")
	}
	clickBoard(t, tt, "New card")
	clickBoard(t, tt, "Agent")
	clickBoard(t, tt, "Plan")
	if field, ok := tt.AccessByRole(ui.RolePopUpButton, "Agent"); !ok || field.Value != "Plan" ||
		field.Offscreen || field.Bounds != field.UnclippedBounds {
		t.Fatalf("large text clips the agent selector: %+v", field)
	}
	clickBoard(t, tt, "Cancel")
}
