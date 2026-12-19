package desktop

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestSideReasoningPickerPreservesOwnership(t *testing.T) {
	a, tt, child := sideViewTester(t)
	mainModel, mainReason := a.modelID, a.reasoning

	if err := tt.Click("Select reasoning effort in " + child.Title); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEnd)
	state := a.sideComposer(child.ID)
	if state.reasoning != "Max" || a.reasoning != mainReason || a.modelID != mainModel || a.effortMenuOpen() {
		t.Fatal("side reasoning changed the main composer")
	}
	saved := desktopSnapshot(t, a.service, child.ID)
	var found bool
	for _, session := range saved.Sessions {
		if session.ID == child.ID {
			found = session.ReasoningLevel == state.reasoning
		}
	}
	if !found {
		t.Fatalf("side effort not persisted: %+v", saved.Sessions)
	}
	tt.Key(0, ui.KeyEscape)
	if state.effortMenuOpen() {
		t.Fatal("side effort popup did not close")
	}
}

func TestReasoningPickerKeyboardAndModelSearchRemainIndependent(t *testing.T) {
	a := testApp(t)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Select reasoning effort"); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		key  ui.Key
		want string
	}{{ui.KeyEnd, "Max"}, {ui.KeyLeft, "High"}, {ui.KeyHome, "Low"}, {ui.KeyRight, "Medium"}} {
		tt.Key(0, step.key)
		if a.reasoning != step.want || a.modelMenuOpen() || !a.effortMenuOpen() {
			t.Fatalf("effort key selected %q want %q", a.reasoning, step.want)
		}
	}
	selected, reason := a.modelID, a.reasoning
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	if !tt.Focused("Search models") || a.effortMenuOpen() {
		t.Fatal("model list did not focus search independently")
	}
	tt.Key(0, ui.KeyDown)
	if a.modelID != selected || a.reasoning != reason {
		t.Fatal("highlighting a model changed committed config")
	}
	tt.Key(0, ui.KeyEscape)
	if a.modelMenuOpen() {
		t.Fatal("Escape did not dismiss model list")
	}
	if err := openTestModelList(tt, "Select model"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(600 * time.Millisecond)
	if !tt.Focused("Search models") {
		t.Fatal("remounted native search did not keep focus")
	}
}
