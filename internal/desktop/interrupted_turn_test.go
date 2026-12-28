package desktop

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

func TestInterruptedMessageEditor(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			var attempts atomic.Int32
			a := projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
				if attempts.Add(1) == 1 {
					http.Error(w, "revise the input", http.StatusBadRequest)
					return
				}
				completeChat(w, r)
			})
			firstID := a.state.Sessions[0].ID
			a.selectSession(firstID)
			if err := a.service.SendMessage(a.ctx, contracts.SendMessage{
				SessionID: a.sessionID, Text: "Original question", RequestID: "stopped-request",
			}); err != nil {
				t.Fatal(err)
			}
			a.apply(awaitDesktopSnapshot(t, a.service, firstID, func(s contracts.Snapshot) bool {
				return s.Sessions[0].LastOutcome == "failed"
			}))
			a.palette = design.Palette("gcode-"+theme, theme == "dark")
			messages := a.state.Messages[a.sessionID]
			i := contracts.EditableTurnMessage(a.currentSession(), messages, a.state.Runs)
			if i < 0 {
				t.Fatal("failed request did not preserve the editable user turn")
			}
			original := messages[i]
			session := &a.state.Sessions[0]
			for i := range a.state.Sessions {
				if a.state.Sessions[i].ID == a.sessionID {
					session = &a.state.Sessions[i]
					break
				}
			}
			status := session.Status
			session.Status = contracts.Working
			a.draft = "Unrelated draft"
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				message := original
				if theme == "dark" {
					message.ID = "side:" + message.SessionID + ":" + message.ID
				}
				now := c.Now().Local()
				message.CreatedAt = time.Date(now.Year(), now.Month(), now.Day(), 15, 26, 0, 0, now.Location())
				a.userMessage(message)
			}, 360, 500)
			if _, found := tt.Find("Edit message"); found {
				t.Fatal("edit button must be hidden while the session is working")
			}
			session.Status = status
			a.publishTranscriptUpdates()
			tt.MoveTo(ui.Point{X: 0, Y: 0})
			at, hasTime := tt.Find("15:26")
			copyButton, hasCopy := tt.Find("Copy message")
			editButton, hasEdit := tt.Find("Edit message")
			if !hasTime || !hasCopy || !hasEdit || at.X+at.W > copyButton.X || copyButton.X+copyButton.W > editButton.X {
				t.Fatalf("incorrect footer layout: time=%+v copy=%+v edit=%+v", at, copyButton, editButton)
			}
			size := design.Controls().InlineIconButtonSize
			if copyButton.W != size || copyButton.H != size || editButton.W != size || editButton.H != size || copyButton.Y != editButton.Y {
				t.Fatalf("action sizes or alignment differ: copy=%+v edit=%+v", copyButton, editButton)
			}
			bubble, hasBubble := tt.Find("Original question")
			if !hasBubble {
				t.Fatal("missing user bubble")
			}
			idle := tt.Image()
			hasVisibleTime := func() bool {
				current := tt.Image()
				for y := int(at.Y); y < int(at.Y+at.H); y++ {
					for x := int(at.X); x < int(at.X+at.W); x++ {
						if current.RGBAAt(x, y) != idle.RGBAAt(x, y) {
							return true
						}
					}
				}
				return false
			}
			tt.MoveTo(ui.Point{X: bubble.X + bubble.W/2, Y: bubble.Y + bubble.H/2})
			if !hasVisibleTime() {
				t.Fatal("hovering over the bubble did not reveal the actions")
			}
			tt.MoveTo(ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2})
			if !hasVisibleTime() {
				t.Fatal("moving to the action row hid it")
			}
			tt.MoveTo(ui.Point{X: 5, Y: at.Y + at.H/2})
			if hasVisibleTime() {
				t.Fatal("the action row remained visible after the pointer left")
			}
			tt.MoveTo(ui.Point{X: bubble.X + bubble.W/2, Y: bubble.Y + bubble.H/2})
			if err := tt.Click("Copy message"); err != nil {
				t.Fatal(err)
			}
			if got := tt.Clipboard(); got != "Original question" {
				t.Fatalf("clipboard = %q", got)
			}
			if err := tt.Click("Edit message"); err != nil {
				t.Fatal(err)
			}
			if a.messageEditors[firstID].text != "Original question" {
				t.Fatalf("incorrect prefilled text: %q", a.messageEditors[firstID].text)
			}
			if err := tt.Click("Cancel"); err != nil {
				t.Fatal(err)
			}
			if a.messageEditors[firstID] != nil || a.state.Messages[a.sessionID][i].ID != original.ID {
				t.Fatal("cancel changed history")
			}
			if err := tt.Click("Edit message"); err != nil {
				t.Fatal(err)
			}
			if err := tt.Focus("Message"); err != nil {
				t.Fatal(err)
			}
			tt.Key(ui.Cmd, ui.KeyA)
			tt.Type("Revised input")
			models := a.state.Models
			a.state.Models = nil
			a.publishTranscriptUpdates()
			tt.Frame()
			if resend, ok := tt.AccessByRole(ui.RoleButton, "Replace and resend"); !ok || !resend.Disabled || a.messageEditors[firstID].text != "Revised input" {
				t.Fatal("missing model allowed replacement or lost the edit")
			}
			a.state.Models = models
			a.publishTranscriptUpdates()
			tt.Frame()
			holdDesktopJobs(t, a)
			if err := tt.Click("Replace and resend"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if len(a.jobs) != 1 {
				t.Fatal("resend was not queued")
			}
			job := <-a.jobs
			input, ok := tt.AccessByRole(ui.RoleTextField, "Message")
			if !ok || !input.Disabled {
				t.Fatal("pending editor still accepts input")
			}
			tt.ClickAt(input.Bounds.Center())
			tt.Type("late")
			if a.messageEditors[firstID].text != "Revised input" {
				t.Fatal("editor accepted a late edit while submitting")
			}
			a.jobs = nil
			if err := job.Apply(t.Context(), a.service); err != nil {
				t.Fatal(err)
			}
			a.commandFinished(job.Operation, nil)
			if a.messageEditors[firstID] != nil || a.draft != "Unrelated draft" {
				t.Fatalf("unexpected editor or draft state: %+v", a.messageEditors[firstID])
			}
			a.apply(awaitDesktopSnapshot(t, a.service, firstID, func(s contracts.Snapshot) bool {
				return s.Sessions[0].LastOutcome == "completed"
			}))
			messages = a.state.Messages[a.sessionID]
			if messages[i].ID == original.ID || messages[i].Blocks[0].Text != "Revised input" {
				t.Fatal("edited input did not replace the original row")
			}
		})
	}
}
