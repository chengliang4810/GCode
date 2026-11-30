package main

import (
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

// The phone draws its own text, so nothing offers the system's selection menu:
// the copy entry on a message is how a reader takes a reply off the screen
// (docs/mobile-client.md §6). These tests hold the two halves that matter, that
// a tap copies that one message and not the page, and that the tap says so.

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

// copyEntries returns the copy entries of the last frame, top to bottom, as
// boxes: one per message that has a body, which is what a person sees.
func copyEntries(t *testing.T, tt *ui.Tester, label string) []ui.Rect {
	t.Helper()
	var boxes []ui.Rect
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton && node.Name == label {
			boxes = append(boxes, node.Bounds)
		}
	}
	sort.Slice(boxes, func(i, j int) bool { return boxes[i].Y < boxes[j].Y })
	return boxes
}

func TestEachMessageOffersOneCopyEntry(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	boxes := copyEntries(t, tt, a.t("Copy"))
	if len(boxes) != 2 {
		t.Fatalf("the conversation shows %d copy entries, want one per message: %v", len(boxes), tt.Texts())
	}
	if boxes[0].Y >= boxes[1].Y {
		t.Fatalf("the copy entries are not one above the other: %v", boxes)
	}
}

// The entry copies that one message's body: not the other message's, and not
// the whole page.
func TestCopyEntryCopiesOnlyItsOwnMessage(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	boxes := copyEntries(t, tt, a.t("Copy"))
	if len(boxes) != 2 {
		t.Fatalf("the conversation shows %d copy entries, want 2", len(boxes))
	}

	for i, want := range []string{"The build is broken.", "I fixed the build."} {
		tt.SetClipboard("")
		box := boxes[i]
		tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
		tt.Frame()
		if got := tt.Clipboard(); got != want {
			t.Fatalf("entry %d copied %q, want only its own body %q", i, got, want)
		}
	}
}

// A tap says what it did, in the place the finger was, and goes back to
// offering the copy: feedback a person can see without leaving the screen.
func TestCopyEntrySaysItCopiedThenOffersItAgain(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	boxes := copyEntries(t, tt, a.t("Copy"))
	if len(boxes) == 0 {
		t.Fatal("the conversation has no copy entry")
	}
	box := boxes[1]
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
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
	if len(copyEntries(t, tt, a.t("Copy"))) != 2 {
		t.Fatalf("the entries do not offer the copy again: %v", tt.Texts())
	}
}

// A copy entry has to be visible, not only nameable. A button whose label names
// it and paints nothing passes every reading of the accessibility tree and is
// a blank strip on the phone: this test looks at the pixels.
func TestCopyEntryPaintsItsLabel(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	boxes := copyEntries(t, tt, a.t("Copy"))
	if len(boxes) == 0 {
		t.Fatal("the conversation has no copy entry")
	}
	// The tester's image is the window in device pixels; the boxes are DIPs.
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / 420
	for i, box := range boxes {
		painted := 0
		for y := int(box.Y * scale); y < int((box.Y+box.H)*scale); y++ {
			for x := int(box.X * scale); x < int((box.X+box.W)*scale); x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
					painted++
				}
			}
		}
		if painted == 0 {
			t.Fatalf("copy entry %d paints nothing inside %v: it is invisible on the phone", i, box)
		}
	}
}

// A clipboard the system refuses is not reported as a success: the entry says
// the copy failed and copies nothing.
func TestCopyEntryReportsAFailedWrite(t *testing.T) {
	a := twoMessages(t)
	tt := build(t, a)
	boxes := copyEntries(t, tt, a.t("Copy"))
	if len(boxes) == 0 {
		t.Fatal("the conversation has no copy entry")
	}
	tt.FailClipboard(errors.New("clipboard: permission denied"))
	box := boxes[0]
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	tt.Frame()
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("a refused write left %q on the clipboard", got)
	}
	if !tt.HasText(a.t("Copy failed. Try again.")) {
		t.Fatalf("a refused write is not reported: %v", tt.Texts())
	}
}
