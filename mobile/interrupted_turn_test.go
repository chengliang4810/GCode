package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

func interruptedEditSnapshot() contracts.Snapshot {
	return contracts.Snapshot{
		Models:   []contracts.Model{{ID: "provider/model"}},
		Sessions: []contracts.Session{{ID: "s1", ProjectID: "work", ModelID: "provider/model", Status: contracts.Idle, LastOutcome: "interrupted"}},
		Runs: []contracts.Run{
			{ID: "old", SessionID: "s1", Status: contracts.RunStatusCompleted},
			{ID: "stopped", SessionID: "s1", Status: contracts.RunStatusInterrupted, RequestID: "original-request"},
		},
		Messages: map[string][]contracts.Message{"s1": {
			{ID: "old-user", SessionID: "s1", Role: "user", TurnID: "old", Blocks: []contracts.Block{
				{ID: "old-text", Kind: "text", Text: "Earlier request"},
			}},
			{ID: "input", SessionID: "s1", Role: "user", TurnID: "stopped", Blocks: []contracts.Block{
				{ID: "input-text", Kind: "text", Text: "Original interrupted message"},
			}},
			{ID: "reply", SessionID: "s1", Role: "assistant", TurnID: "stopped", Blocks: []contracts.Block{
				{ID: "reply-text", Kind: "text", Text: "Partial response"},
			}},
		}},
	}
}

func TestMobileEditableTurnTargetsOnlyLatestStoppedInput(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*contracts.Snapshot)
		want   string
	}{
		{name: "interrupted", want: "input"},
		{name: "acknowledged failure matched by request", want: "input", change: func(s *contracts.Snapshot) {
			s.Sessions[0].LastOutcome = "failed"
			s.Runs[1].Status = contracts.RunStatusFailed
			s.Messages["s1"][1].TurnID = ""
			s.Messages["s1"][1].RequestID = s.Runs[1].RequestID
		}},
		{name: "archived", change: func(s *contracts.Snapshot) { s.Sessions[0].Archived = true }},
		{name: "subagent", change: func(s *contracts.Snapshot) { s.Sessions[0].SubagentType = "Explorer" }},
		{name: "goal", change: func(s *contracts.Snapshot) { s.Sessions[0].Goal = &contracts.SessionGoal{} }},
		{name: "awaiting input", change: func(s *contracts.Snapshot) { s.Sessions[0].Status = contracts.AwaitingInput }},
		{name: "newer completed run", change: func(s *contracts.Snapshot) {
			s.Runs = append(s.Runs, contracts.Run{ID: "new", SessionID: "s1", Status: contracts.RunStatusCompleted})
		}},
		{name: "still stopping", change: func(s *contracts.Snapshot) { s.Runs[0].Status = contracts.RunStatusStopping }},
		{name: "newer user input", change: func(s *contracts.Snapshot) {
			s.Messages["s1"] = append(s.Messages["s1"], contracts.Message{ID: "newer", Role: "user"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := interruptedEditSnapshot()
			if tc.change != nil {
				tc.change(&snapshot)
			}
			if got := editableTurnTarget(snapshot, "s1").messageID; got != tc.want {
				t.Fatalf("editable message = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestMobileInterruptedMessageEditPreservesDraftAndRetries(t *testing.T) {
	// Keep MyGo's process-wide raster workers out of the synctest bubble.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	for _, shape := range []struct {
		name       string
		width      int
		dark       bool
		attachment bool
	}{
		{name: "narrow light", width: 320},
		{name: "wide dark with original attachment", width: 920, dark: true, attachment: true},
	} {
		t.Run(shape.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := conversationActionApp(t)
				a.link.mirror.state = interruptedEditSnapshot()
				const draftText = "Separate composer draft"
				editedText := "Changed interrupted message"
				if shape.attachment {
					original := &a.link.mirror.state.Messages["s1"][1]
					original.Blocks = append(original.Blocks, contracts.Block{
						ID: "attachment", Kind: "attachment",
						Attachment: &contracts.Attachment{ID: "original-file", Name: "original.txt"},
					})
					editedText = ""
				}
				view := a.conversationNavigation("s1")
				view.draftSignal().Set(draftText)
				view.attachments = []contracts.Attachment{{ID: "draft-file", Name: "draft.txt"}}
				commands := make(chan contracts.SendMessage, 2)
				responses := make(chan int, 2)
				defer close(responses)
				host := httptest.NewTestServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					var submission struct {
						CommandID string
						Command   struct {
							Kind string
							contracts.SendMessage
						}
					}
					if r.Method != http.MethodPost || r.URL.Path != "/v1/commands" || json.NewDecoder(r.Body).Decode(&submission) != nil {
						t.Error("unexpected host request")
						http.Error(w, "unexpected host request", http.StatusBadRequest)
						return
					}
					if submission.Command.Kind != "message.send" {
						t.Errorf("unexpected request: %s", submission.Command.Kind)
					}
					commands <- submission.Command.SendMessage
					select {
					case status, ok := <-responses:
						if !ok {
							return
						}
						if status == http.StatusAccepted {
							writeCommandAccepted(w, submission.CommandID)
						} else {
							http.Error(w, "host rejected replacement", status)
						}
					case <-r.Context().Done():
					}
				}))
				client, err := remote.NewClientVia("https://example.com", strings.Repeat("x", 24),
					host.Client().Transport.(*http.Transport).DialTLSContext)
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				a.link.client, a.link.historyReceived = client, "s1"
				tt := ui.NewTesterWith(a.view, float32(shape.width), 520, ui.TesterOptions{Dark: shape.dark})
				tt.Frame()
				click := func(label string) {
					t.Helper()
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
				}
				checkSend := func(disabled bool) {
					t.Helper()
					button, found := tt.AccessByRole(ui.RoleButton, "Replace and resend")
					if !found || button.Disabled != disabled {
						t.Fatalf("resend unavailable or disabled unexpectedly: %+v", button)
					}
				}
				checkText := func(want string) {
					t.Helper()
					field, found := tt.AccessByRole(ui.RoleTextField, "Message")
					if !found || field.Value != want {
						t.Fatalf("editor text = %q, want %q", field.Value, want)
					}
				}
				readSend := func() contracts.SendMessage {
					t.Helper()
					select {
					case cmd := <-commands:
						if cmd.ProjectID != "work" {
							t.Fatalf("unexpected replacement command: %+v", cmd)
						}
						return cmd
					default:
						t.Fatal("host did not receive replacement")
						return contracts.SendMessage{}
					}
				}

				click("Edit message")
				checkText("Original interrupted message")
				if !tt.HasText("Resending replaces the conversation from this message onward.") {
					t.Fatal("editor did not warn about replacing the partial reply")
				}
				click("Cancel")
				click("Edit message")
				click("Message")
				tt.Key(ui.Cmd, ui.KeyA)
				tt.Key(0, ui.KeyBackspace)
				checkSend(!shape.attachment)
				if editedText != "" {
					tt.Type(editedText)
				}
				checkText(editedText)
				models := a.link.mirror.state.Models
				a.link.mirror.state.Models = nil
				a.hostRevision.Update(func(i uint64) uint64 { return i + 1 })
				tt.Frame()
				checkSend(true)
				checkText(editedText)
				a.link.mirror.state.Models = models
				a.hostRevision.Update(func(i uint64) uint64 { return i + 1 })
				tt.Frame()
				checkSend(false)
				click("Replace and resend")
				synctest.Wait()
				first := readSend()
				if first.SessionID != "s1" || first.ReplaceMessageID != "input" || first.Text != editedText || first.RequestID == "" ||
					len(first.Annotations) != 0 || first.Checkout != nil || first.Delivery != "" {
					t.Fatalf("replacement used the wrong inputs: %+v", first)
				}
				if shape.attachment {
					if len(first.Attachments) != 1 || first.Attachments[0].ID != "original-file" {
						t.Fatalf("replacement did not retain the original attachment: %+v", first.Attachments)
					}
				} else if len(first.Attachments) != 0 {
					t.Fatalf("replacement picked up unexpected attachments: %+v", first.Attachments)
				}
				checkSend(true)
				tt.Key(0, ui.KeyEscape)
				if _, found := tt.AccessByRole(ui.RoleDialog, "Edit message"); !found {
					t.Fatal("Escape closed the editor while the host was processing the edit")
				}
				responses <- http.StatusConflict
				synctest.Wait()
				tt.Frame()
				checkText(editedText)
				checkSend(false)
				if !strings.Contains(strings.Join(tt.Texts(), "\n"), "host rejected replacement") {
					t.Fatalf("missing rejection in editor: %v", tt.Texts())
				}

				click("Replace and resend")
				synctest.Wait()
				if second := readSend(); second.RequestID != first.RequestID || second.Text != first.Text {
					t.Fatalf("resending the same edit changed the request: %+v", second)
				}
				responses <- http.StatusAccepted
				synctest.Wait()
				tt.Frame()
				if _, found := tt.AccessByRole(ui.RoleDialog, "Edit message"); found {
					t.Fatal("editor stayed open after acceptance")
				}
				if edit, found := tt.AccessByRole(ui.RoleButton, "Edit message"); !found || !edit.Disabled {
					t.Fatal("the accepted message could be submitted again before the host stream catches up")
				}
				if view.draftSignal().Peek() != draftText || len(view.attachments) != 1 || view.attachments[0].ID != "draft-file" {
					t.Fatalf("editing changed the normal composer: draft=%q attachments=%v", view.draftSignal().Peek(), view.attachments)
				}
			})
		})
	}
}
