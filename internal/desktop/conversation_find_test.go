package desktop

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestConversationFindKeepsInputWidth(t *testing.T) {
	a, tt := messageRailTester(t, 360, true, 3)
	a.findVisibility().Set(true)
	tt.Frame()
	const label = "Find in conversation"
	before, ok := tt.Find(label)
	if !ok {
		t.Fatal("find field missing")
	}
	tt.Type("Prompt 00")
	if !tt.HasText("1 matches") {
		t.Fatal("query did not produce a match count")
	}
	if after, ok := tt.Find(label); !ok || after != before {
		t.Errorf("match count resized the find field: %+v -> %+v", before, after)
	}
}

func TestConversationFindKeyboard(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.Appearance.ReduceMotion = true
	a.state.Settings.General.StopWithEscape = true
	var history []contracts.Message
	for i := range 32 {
		id := fmt.Sprintf("find-message-%d", i)
		body := fmt.Sprintf("Different content, message %d", i)
		if i == 0 || i == 31 {
			body = fmt.Sprintf("Search target, message %d", i)
		}
		history = append(history, contracts.Message{
			ID: id, SessionID: a.sessionID, Role: "user", TurnID: id,
			Blocks: []contracts.Block{{ID: id + "-text", Kind: "text", Text: body}},
		})
	}
	a.state.Messages[a.sessionID] = history
	a.state.Revision++
	recorder := &recordingService{Service: a.service}
	a.service = recorder
	setSessionStatus(a, contracts.Working)
	a.focusComposer = true
	tt := ui.NewTester(a.View, 900, 700)
	tt.Key(ui.Cmd, ui.KeyF)
	if !tt.Focused("Find in conversation") || tt.HasText("0 matches") {
		t.Fatal("opening search should focus an empty query without a result count")
	}
	for _, label := range []string{"Previous match", "Next match"} {
		if button, ok := tt.AccessByRole(ui.RoleButton, label); !ok || !button.Disabled {
			t.Fatalf("%q is not disabled with an empty query: %+v", label, button)
		}
	}
	tt.Type("search target")
	if !tt.HasText("2 matches") || a.draft != "" {
		t.Fatal("the query should search the conversation without editing the composer draft")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("1 of 2 matches") || !tt.HasText("Search target, message 0") {
		t.Fatalf("Enter did not reveal the first match: index=%d in transcript=%v", a.findIndex, tt.HasText("Search target, message 0"))
	}
	tt.Key(ui.Shift, ui.KeyEnter)
	if !tt.HasText("2 of 2 matches") || !tt.HasText("Search target, message 31") {
		t.Fatalf("Shift+Enter did not wrap to the last match: index=%d in transcript=%v", a.findIndex, tt.HasText("Search target, message 31"))
	}
	tt.Key(ui.Cmd, ui.KeyF)
	tt.Type("without a match")
	if !tt.HasText("0 matches") || a.conversationQuery != "without a match" {
		t.Fatal("reopening search did not select the previous query for replacement")
	}
	tt.Key(0, ui.KeyEscape)
	if _, open := tt.AccessByRole(ui.RoleTextField, "Find in conversation"); open {
		t.Fatal("Escape left the find bar open")
	}
	for _, command := range recorder.executed {
		if command.Kind == "message.stop" {
			t.Fatal("closing the find bar interrupted the running response")
		}
	}
	tt.Key(ui.Cmd, ui.KeyF)
	a.selectSession(a.state.Sessions[1].ID)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyF)
	if query, ok := tt.AccessByRole(ui.RoleTextField, "Find in conversation"); !ok || query.Value != "" {
		t.Fatalf("search query carried across conversations: %+v", query)
	}
}
