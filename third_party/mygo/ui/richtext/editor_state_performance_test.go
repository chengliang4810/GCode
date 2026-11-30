package richtext

import (
	"github.com/egoist/mygo/ui"
	"strings"
	"testing"
)

func TestEditorStateReusesUnchangedDisplayText(t *testing.T) {
	state := EditorState{}
	v := view{shown: NewText(strings.Repeat("paragraph\n", 700)), opts: EditorOptions{State: &state}}
	v.publishState()
	if allocations := testing.AllocsPerRun(10, func() { v.publishState() }); allocations != 0 {
		t.Fatalf("unchanged display text allocated %.0f objects", allocations)
	}
	v.shown = NewText("ab")
	v.compose = "中"
	v.caret = 1
	v.publishState()
	if state.DisplayText != "a中b" || !state.Composing {
		t.Fatalf("composition lost: %+v", state)
	}
	v.caret = 2
	v.publishState()
	if state.DisplayText != "ab中" {
		t.Fatal("moving composition caret reused stale display")
	}
	v.compose = ""
	v.publishState()
	if state.DisplayText != "ab" || state.Composing {
		t.Fatal("ending composition reused stale display")
	}
}

func TestEditorStateHeightTracksLongDocumentChanges(t *testing.T) {
	doc := NewDocument(NewText(strings.Repeat("paragraph\n", 700)))
	state := EditorState{}
	tt := ui.NewTester(func(c *ui.Context) { Editor(c, doc, EditorOptions{State: &state}).Fill() }, 400, 200)
	tt.Frame()
	height := state.ContentHeight
	if height <= 200 {
		t.Fatalf("long document content height = %v", height)
	}
	tt.Frame()
	if state.ContentHeight != height {
		t.Fatal("unchanged long document changed cached height")
	}
	doc.SetText(NewText("short"))
	tt.Frame()
	if state.ContentHeight >= height || state.DisplayText != "short" {
		t.Fatal("document change retained stale height or text")
	}
}
