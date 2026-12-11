package main

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// A reader can open a message's Copy action without taking space from history.

// twoMessages is a conversation with two bodies, the smallest page where
// copying "the message" and copying "the page" differ.
func twoMessages(t *testing.T) *app {
	t.Helper()
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{
			"s1": {
				{
					ID: "m1", SessionID: "s1", Role: "user",
					Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: "The build is broken."}},
				},
				{
					ID: "m2", SessionID: "s1", Role: "assistant",
					Blocks: []contracts.Block{{ID: "b2", Kind: "text", Text: "I fixed the build."}},
				},
			},
		},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	return a
}

func copyMessageEntry(t *testing.T, tt *ui.Tester, a *app, author string) ui.Rect {
	t.Helper()
	node, found := tt.AccessByRole(ui.RoleGroup, a.t(author)+" "+a.t("Message"))
	if !found || !node.Focusable {
		t.Fatalf("no accessible %s copy target: %v", author, tt.AccessAll())
	}
	return node.Bounds
}

func holdMessage(tt *ui.Tester, body ui.Rect) {
	x, y := body.X+body.W/2, body.Y+body.H/2
	tt.FingerDown(ui.Point{X: x, Y: y})
	tt.Advance(550 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(ui.Point{X: x, Y: y})
}

func chooseMessageCopy(t *testing.T, tt *ui.Tester, a *app) {
	t.Helper()
	entry, ok := tt.AccessByRole(ui.RoleMenuItem, a.t("Copy message"))
	if !ok {
		t.Fatalf("missing copy menu item: %v", tt.AccessAll())
	}
	tt.ClickAt(ui.Point{X: entry.Bounds.X + entry.Bounds.W/2, Y: entry.Bounds.Y + entry.Bounds.H/2})
}

func TestCopyEntryCopiesOnlyItsOwnMessageOnTouch(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleMenuItem, a.t("Copy message")); ok {
		t.Fatalf("the conversation has an open copy menu: %v", tt.AccessAll())
	}
	holdMessage(tt, copyMessageEntry(t, tt, a, "You"))
	chooseMessageCopy(t, tt, a)
	if got := tt.Clipboard(); got != "The build is broken." {
		t.Fatalf("the sent message copied %q", got)
	}
	holdMessage(tt, copyMessageEntry(t, tt, a, "GCode"))
	chooseMessageCopy(t, tt, a)
	if got := tt.Clipboard(); got != "I fixed the build." {
		t.Fatalf("the reply copied %q", got)
	}
}

func TestCopyEntryOpensFromKeyboardFocus(t *testing.T) {
	for name, tc := range map[string]struct {
		key  ui.Key
		mods ui.Modifiers
	}{
		"context-menu-key": {key: ui.KeyContextMenu},
		"shift-f10":        {key: ui.KeyF10, mods: ui.Shift},
	} {
		t.Run(name, func(t *testing.T) {
			a := twoMessages(t)
			tt := build(t, a)
			for range 16 {
				tt.Key(0, ui.KeyTab)
				node, ok := tt.AccessByRole(ui.RoleGroup, a.t("GCode")+" "+a.t("Message"))
				if ok && node.Focused {
					tt.Key(tc.mods, tc.key)
					tt.Frame()
					chooseMessageCopy(t, tt, a)
					if got := tt.Clipboard(); got != "I fixed the build." {
						t.Fatalf("keyboard copy kept %q on the clipboard", got)
					}
					return
				}
			}
			t.Fatal("Tab did not reach the assistant message")
		})
	}
}

// A tap says what it did, in the place the finger was, and goes back to
// offering the copy: feedback a person can see without leaving the screen.
func TestCopyEntrySaysItCopiedThenOffersItAgain(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	holdMessage(tt, copyMessageEntry(t, tt, a, "GCode"))
	chooseMessageCopy(t, tt, a)
	tt.Frame()
	if !tt.HasText(a.t("Copied")) {
		t.Fatalf("a tap on the copy entry says nothing: %v", tt.Texts())
	}
	// Long enough for the label to be read, short enough not to become state.
	tt.Advance(copyFeedback + 100*time.Millisecond)
	tt.Frame()
	if tt.HasText(a.t("Copied")) {
		t.Fatalf("the copy entry is stuck on %q: %v", a.t("Copied"), tt.Texts())
	}
	holdMessage(tt, copyMessageEntry(t, tt, a, "GCode"))
	chooseMessageCopy(t, tt, a)
}

// A clipboard the system refuses is not reported as a success: the entry says
// the copy failed and copies nothing.
func TestCopyEntryReportsAFailedWrite(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	tt.FailClipboard(errors.New("clipboard: permission denied"))
	holdMessage(tt, copyMessageEntry(t, tt, a, "You"))
	chooseMessageCopy(t, tt, a)
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("a refused write left %q on the clipboard", got)
	}
	if !tt.HasText(a.t("Copy failed. Try again.")) {
		t.Fatalf("a refused write is not reported: %v", tt.Texts())
	}
}
