package desktop

import (
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestAttachAnnotationBrowserDraft(t *testing.T) {
	a := testApp(t)
	path := filepath.Join(t.TempDir(), "drafts.json")
	a.messageDrafts = OpenMessageDrafts(path)
	a.selectSession(a.state.Sessions[0].ID)
	a.draft = "保留原文"
	a.syncComposerPrompt(a.draft)
	a.attachAnnotation(contracts.Annotation{Index: 1, Element: "button", Text: "原有标注"})
	before := len(a.state.Messages[a.sessionID])
	quote := "> https://example.test/\n> " + strings.Repeat("内容", 300)
	a.workspace.OnAnnotation(contracts.Annotation{Text: quote})
	want := "保留原文\n\n" + quote + "\n\n"
	if a.draft != want || a.prompt.displayText() != want || !a.focusComposer || a.route != "chat" {
		t.Fatal("quotation did not reach the active editor intact")
	}
	if len(a.annotations) != 1 || a.annotations[0].Index != 1 || len(a.state.Messages[a.sessionID]) != before {
		t.Fatal("quotation changed element annotations or sent a message")
	}
	if err := a.messageDrafts.flush(); err != nil {
		t.Fatal(err)
	}
	if got := OpenMessageDrafts(path).get(a.sessionID); got != want {
		t.Fatal("saved draft lost the quotation")
	}
	a.prompt.doc.Undo()
	if a.prompt.displayText() != "保留原文" {
		t.Fatal("a single undo should remove only the quotation")
	}
}
