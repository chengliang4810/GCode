package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestChatFailureOnlyAppearsInTranscript(t *testing.T) {
	for _, theme := range []string{"gcode-light", "gcode-dark"} {
		t.Run(theme, func(t *testing.T) {
			a := testApp(t)
			a.selectSession(a.state.Sessions[0].ID)
			a.palette = design.Palette(theme, theme == "gcode-dark")
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == a.sessionID {
					a.state.Sessions[i].Status = contracts.Errored
				}
			}
			const failure = "Run failed: model request failed (HTTP 405)"
			const priorReply = "Partial reply before failure"
			history := []contracts.Message{
				{ID: "reply", SessionID: a.sessionID, Role: "assistant",
					Blocks: []contracts.Block{{ID: "reply-text", Kind: "text", Text: priorReply}}},
				{ID: "failure", SessionID: a.sessionID, Role: "assistant", ContinuationOf: "reply",
					Blocks: []contracts.Block{{ID: "failure-text", Kind: "error", Text: failure}}},
			}
			a.state.Messages[a.sessionID] = history
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				a.chatView(chatPaneFrame(a, 900))
			}, 900, 600)
			for _, text := range tt.Texts() {
				if text == "Run failed" {
					t.Fatal("redundant failure status is still visible")
				}
			}
			if !tt.HasText(failure) {
				t.Fatalf("transcript failure detail was removed: %v", tt.Texts())
			}
			const prompt = "Continue the conversation"
			followUp := contracts.Message{ID: "accepted", SessionID: a.sessionID, Role: "user",
				Blocks: []contracts.Block{{ID: "prompt", Kind: "text", Text: prompt}}}
			a.localSends = []*localSend{{message: contracts.Message{
				ID: pendingMessagePrefix + "request", SessionID: a.sessionID, Role: "user", Blocks: followUp.Blocks,
			}}}
			a.publishTranscriptUpdates()
			tt.Frame()
			if !tt.HasText(failure) {
				t.Fatal("pending send dismissed the previous failure before acceptance")
			}
			a.localSends = nil
			a.state.Messages[a.sessionID] = append(history, followUp)
			a.publishTranscriptUpdates()
			tt.Frame()
			if tt.HasText(failure) || !tt.HasText(priorReply) || !tt.HasText(prompt) {
				t.Fatalf("accepted follow-up rendered incorrectly: %v", tt.Texts())
			}
			if history[1].Blocks[0].Text != failure {
				t.Fatal("rendering changed the saved error")
			}
			const newFailure = "Run failed: follow-up timed out"
			a.state.Messages[a.sessionID] = append(a.state.Messages[a.sessionID], contracts.Message{
				ID: "new-failure", SessionID: a.sessionID, Role: "assistant",
				Blocks: []contracts.Block{{ID: "new-failure-text", Kind: "error", Text: newFailure}},
			})
			a.publishTranscriptUpdates()
			tt.Frame()
			if tt.HasText(failure) || !tt.HasText(newFailure) {
				t.Fatalf("follow-up failure rendered incorrectly: %v", tt.Texts())
			}
		})
	}
}
