package desktop

import (
	"io"
	"net/http"
	"testing"
	"time"

	"gcode/internal/contracts"

	"github.com/egoist/mygo/ui"
)

func TestQueueEditorKeepsDraftAfterAnotherClientEdits(t *testing.T) {
	app := projectApp(t, t.TempDir(), func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	})
	id := app.state.Sessions[0].ID
	app.selectSession(id)
	desktopExecute(t, app.service, contracts.SendMessage{SessionID: id, Text: "Start"})
	send := contracts.SendMessage{SessionID: id, Text: "Original"}
	send.SetActiveDelivery(desktopSnapshot(t, app.service, id), contracts.DeliveryFollowUp)
	desktopExecute(t, app.service, send)
	app.apply(desktopSnapshot(t, app.service, id))
	if len(app.state.Queue) != 1 {
		t.Fatalf("queue: %+v", app.state.Queue)
	}
	row := app.state.Queue[0]
	tt := ui.NewTester(app.View, 680, 520)
	defer tt.Close()
	if err := tt.Click("Edit queued message"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("My draft")
	desktopExecute(t, app.service, contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: &row.Text, Text: "Other edit"})
	tt.Frame()
	save, ok := tt.Find("Save")
	if !ok {
		t.Fatal("missing save button")
	}
	editor := &app.queueEditor
	click := func(button string) {
		t.Helper()
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	checkDraft := func(expected, current string) {
		t.Helper()
		if !editor.open.Peek() || editor.busy.Peek() || editor.row.Text != expected || editor.draft.Peek() != "My draft" || !tt.Focused("Message") {
			t.Fatalf("lost the draft, expected text or focus: %q, %q, %v", editor.draft.Peek(), editor.row.Text, tt.Focused("Message"))
		}
		if got := desktopSnapshot(t, app.service, id).Queue; len(got) != 1 || got[0].Text != current {
			t.Fatalf("unexpected queue before explicit save: %+v", got)
		}
	}
	checkReview := func(shown string) {
		t.Helper()
		if _, ok := tt.Find("Continue"); !ok {
			t.Fatal("no way to continue from the reviewed version")
		}
		if _, ok := tt.AccessByRole(ui.RoleAlert, "Update failed · Current version\n"+shown); !ok {
			t.Fatalf("missing the reviewed version %q: %q", shown, editor.failure.Peek())
		}
	}
	click("Save")
	checkDraft(row.Text, "Other edit")
	checkReview("Other edit")
	writeModelSurfaceEvidence(t, "queue-edit-conflict", tt, map[string]any{"save": save, "focus": tt.Focused("Message")})
	click("Cancel")
	checkDraft(row.Text, "Other edit")
	if current, ok := tt.Find("Save"); !ok || current != save {
		t.Fatalf("save button moved after review: %+v -> %+v", save, current)
	}
	click("Save")
	checkReview("Other edit")
	desktopExecute(t, app.service, contracts.EditQueuedMessage{SessionID: id, ID: row.ID, ExpectedText: new("Other edit"), Text: "Third edit"})
	app.apply(desktopSnapshot(t, app.service, id))
	tt.Key(ui.Cmd, ui.KeyS)
	tt.Frame()
	checkReview("Other edit")
	click("Continue")
	checkDraft("Other edit", "Third edit")
	click("Save")
	checkReview("Third edit")
	click("Continue")
	checkDraft("Third edit", "Third edit")
	click("Save")
	if got := desktopSnapshot(t, app.service, id).Queue; editor.open.Peek() || len(got) != 1 || got[0].Text != "My draft" {
		t.Fatalf("explicit save after review failed: %+v", got)
	}
}
