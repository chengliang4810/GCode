package desktop

import (
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/worklayout"
	"github.com/egoist/mygo/ui"
)

func TestDragReferencesEditorAndTab(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar = false
	id := a.projectID + ":internal/layout.go"
	a.workspace.OpenFile(id)
	tt := ui.NewTester(a.View, 1740, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	to := conversationAreaBox(t, tt).Center()
	tcPaneDrag(tt, tabCenter(t, tt, "layout.go"), to)
	if !promptHasReference(a.draft, contracts.PromptReference{Kind: "file", ID: "internal/layout.go"}) || !a.workspace.HoldsTab("file", id) || a.splitPanesVisible() {
		t.Fatalf("center drop moved tab or omitted path: %q", a.draft)
	}
	info, ok := tt.AccessByRole(ui.RoleTextField, "layout.go")
	if !ok {
		t.Fatal("editor missing")
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("package layout\n// changed locally\n")
	tt.Key(ui.Cmd, ui.KeyA)
	grip, ok := tt.Find("Drag selection or file to chat")
	if !ok {
		t.Fatal("missing selection handle")
	}
	tcPaneDrag(tt, grip.Center(), to)
	if !strings.Contains(a.draft, "internal/layout.go L1–2") || !strings.Contains(a.draft, "changed locally") || !strings.Contains(a.draft, "gcode://file/") || a.draft != a.prompt.raw {
		t.Fatalf("code quote and file chip: %q", a.draft)
	}
	captureTitlebarImage(t, "editor-quote", tt)
	a.prompt.doc.Undo()
	if got := promptCanonical(a.prompt.doc.Text()); !strings.Contains(got, "gcode://file/") || strings.Contains(got, "changed locally") {
		t.Fatalf("undo quote changed the rest of the draft: %q", got)
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Key(ui.Cmd, ui.KeyZ)
}

func TestDragReferencesMultipleFiles(t *testing.T) {
	a, tt, leaves := splitWithFilesDock(t, 1950, 900)
	t.Cleanup(tt.Close)
	active, other := activeAndInactive(a.paneRegion(), leaves)
	target := a.paneSession(other)
	a.storeSessionDraft(target, "keep")
	tt.HoldModifiers(ui.Cmd)
	for _, name := range []string{"go.mod", "resources", "README.md"} {
		tt.ClickAt(fileRowCenter(t, tt, name))
	}
	tt.HoldModifiers(0)
	from := fileRowCenter(t, tt, "go.mod")
	area := dropPreviewLeafBox(a, other)
	captureTitlebarImage(t, "file-selection", tt)
	for range 2 {
		tcPaneDrag(tt, from, area.Center())
	}
	draft := a.sessionDraft(target)
	if !strings.HasPrefix(draft, "keep ") || strings.Count(draft, "gcode://file/") != 3 || !strings.Contains(draft, "resources") || !strings.Contains(draft, "README.md") || a.draft != "" || a.paneRegion().active != active {
		t.Fatalf("multi-file selection: %q, active %q", draft, a.draft)
	}
	captureTitlebarImage(t, "file-batch", tt)
}

func TestDragReferencesBoard(t *testing.T) {
	a := fileProjectApp(t)
	id := a.state.Sessions[0].ID
	a.selectSession(id)
	a.sidebar = true
	desktopExecute(t, a.service, contracts.EditBoard{Action: contracts.SaveBoard, Board: &contracts.Board{ProjectID: a.projectID, Name: "Sprint"}})
	board := desktopSnapshot(t, a.service).Boards[0]
	desktopExecute(t, a.service, contracts.EditBoard{Action: contracts.SaveBoardCard, BoardID: board.ID, Card: &contracts.BoardCard{Title: "Investigate", Body: "Trace the issue"}})
	a.apply(desktopSnapshot(t, a.service, id))
	a.navigate("boards")
	tt := ui.NewTester(a.View, 1640, 920)
	t.Cleanup(tt.Close)
	tt.Frame()
	session, _ := a.sessionByID(id)
	row, ok := tt.Find(session.Title)
	card, found := tt.Find("Investigate")
	if !ok || !found {
		t.Fatalf("no card or target: %v", tt.Texts())
	}
	tcPaneDrag(tt, card.Center(), row.Center())
	tt.Advance(time.Second)
	if a.route != "chat" || a.sessionID != id || !strings.Contains(a.draft, "Investigate") || !strings.Contains(a.draft, "Trace the issue") || a.state.Boards[0].Cards[0].Column != contracts.BoardTodo {
		t.Fatalf("board drop %q %q", a.route, a.draft)
	}
	captureTitlebarImage(t, "board-reference", tt)
	a.storeSessionDraft("", "existing draft")
	a.navigate("boards")
	tt.Advance(time.Second)
	tt.Frame()
	card, found = tt.Find("Investigate")
	canvas, ok := tt.Find("New conversation")
	if !ok || !found {
		t.Fatalf("missing new conversation or card: %v %v", canvas, card)
	}
	tcPaneDrag(tt, card.Center(), canvas.Center())
	tt.Advance(time.Second)
	if !strings.HasPrefix(a.draft, "existing draft") || a.sessionID != "" || a.route != "chat" || !strings.Contains(a.draft, "Trace the issue") {
		t.Fatalf("new conversation board drop: %s %s %q %v %v", a.route, a.sessionID, a.draft, canvas, card)
	}
}

func TestDragReferencesDiffToInactive(t *testing.T) {
	a, tt, _ := splitWithFilesDock(t, 2280, 940)
	t.Cleanup(tt.Close)
	a.setPanel(2, false)
	a.workspace.OpenReplyDiff("m", contracts.ReplyFileChange{Path: "internal/file.go", HasDiff: true, Before: "same\nold\n", After: "same\nnew\n"})
	tt.Advance(time.Second)
	tt.Frame()
	leaves := worklayout.Leaves(a.paneRegion().tree)
	active, other := activeAndInactive(a.paneRegion(), leaves)
	grip, ok := tt.Find("Drag selected lines or diff to chat")
	if !ok {
		t.Fatalf("no diff handle %v", tt.Texts())
	}
	tcPaneDrag(tt, grip.Center(), edgeTarget(paneLeafBox(a, other), worklayout.SideTop))
	draft := a.sessionDraft(a.paneSession(other))
	if !strings.Contains(draft, "internal/file.go") || !strings.Contains(draft, "-old") || !strings.Contains(draft, "+new") || a.paneRegion().active != active || a.draft != "" {
		t.Fatalf("diff quote: %q active %q", draft, a.draft)
	}
	captureTitlebarImage(t, "diff-reference", tt)
}

func TestDragReferencesCommit(t *testing.T) {
	a := footerGitTestApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.sidebar = false
	a.workspace.OpenSurface("history")
	tt := ui.NewTester(a.View, 1700, 900)
	t.Cleanup(tt.Close)
	tt.Frame()
	commit, ok := tt.AccessByRole(ui.RoleButton, "Search")
	if !ok {
		t.Fatalf("commit missing %v", tt.Texts())
	}
	tcPaneDrag(tt, commit.Bounds.Center(), conversationAreaBox(t, tt).Center())
	if !strings.Contains(a.draft, "Git — ") || !strings.Contains(a.draft, "+search") || !strings.Contains(a.draft, "search.txt") {
		t.Fatalf("commit drop %q", a.draft)
	}
	captureTitlebarImage(t, "git-patch", tt)
}

func TestDragReferencesAnnotationToOtherPane(t *testing.T) {
	a, tt, leaves := splitWithFilesDock(t, 1880, 900)
	t.Cleanup(tt.Close)
	active, other := activeAndInactive(a.paneRegion(), leaves)
	a.attachAnnotation(contracts.Annotation{Index: 1, Title: "Example", URL: "https://example.test/", Element: "button", Selector: "#go", Text: "Start"})
	tt.Frame()
	chip, ok := tt.Find(a.annotationLabel(1))
	if !ok {
		t.Fatalf("annotation missing %v", tt.Texts())
	}
	tcPaneDrag(tt, chip.Center(), dropPreviewLeafBox(a, other).Center())
	draft := a.sessionDraft(a.paneSession(other))
	if !strings.Contains(draft, "https://example.test/") || !strings.Contains(draft, "#go") || !strings.Contains(draft, "Start") || len(a.annotations) != 1 || a.draft != "" || a.paneRegion().active != active {
		t.Fatalf("annotation drop %q", draft)
	}
	captureTitlebarImage(t, "element-drop", tt)
}
