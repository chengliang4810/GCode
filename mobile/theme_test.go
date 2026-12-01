package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The phone's faces are tints of the window's theme, so every appearance the
// system can hand the app has to keep its text readable on them: a message on
// the accent's tint and on the control surface alike. These tests are the guard
// on the token file: they say what a face must satisfy, not which gray it is.

// appearances is every theme the app can be given: the system's light and dark.
func appearances() map[string]*ui.Theme {
	return map[string]*ui.Theme{"light": ui.LightTheme(), "dark": ui.DarkTheme()}
}

func TestBubbleTextStaysReadableInEveryAppearance(t *testing.T) {
	for name, theme := range appearances() {
		k := phoneTokens(theme)
		for face, color := range map[string]ui.Color{"the reader's": k.BubbleMine, "the host's": k.BubbleTheir} {
			if got := contrastRatio(k.Text, color); got < 4.5 {
				t.Errorf("%s: text on %s bubble is %g:1, want at least 4.5", name, face, got)
			}
		}
		// The caption on the page, not on the bubble: the author line and
		// the list's second line.
		if got := contrastRatio(k.Muted, theme.Background); got < 4.5 {
			t.Errorf("%s: a caption on the page is %g:1, want at least 4.5", name, got)
		}
		// A primary button's label has to read on the face at rest and while
		// the finger holds it.
		for state, color := range map[string]ui.Color{"at rest": k.AccentFill, "pressed": k.AccentFillHit} {
			if got := contrastRatio(k.AccentOn, color); got < 4.5 {
				t.Errorf("%s: the label of a primary button %s is %g:1, want at least 4.5", name, state, got)
			}
		}
		// An entry in a top bar is accent text on the page itself.
		if got := contrastRatio(k.Accent, theme.Background); got < 4.5 {
			t.Errorf("%s: a top bar entry is %g:1 on the page, want at least 4.5", name, got)
		}
		// Pressing a primary button has to be visible: a face that barely
		// moves leaves a tap unanswered.
		if d := channelGap(k.AccentFill, k.AccentFillHit); d < 8 {
			t.Errorf("%s: a pressed primary button moves %d per channel, want at least 8", name, d)
		}
	}
}

// A bubble that is the page's own color is not a bubble: on both appearances
// the two faces have to be apart from the page and from each other, or the
// reader cannot see who said what without reading the author line.
func TestTheTwoBubblesStandApartFromThePageAndEachOther(t *testing.T) {
	for name, theme := range appearances() {
		k := phoneTokens(theme)
		if d := channelGap(k.BubbleMine, theme.Background); d < 8 {
			t.Errorf("%s: the reader's bubble is %d from the page, want at least 8", name, d)
		}
		if d := channelGap(k.BubbleTheir, theme.Background); d < 8 {
			t.Errorf("%s: the host's bubble is %d from the page, want at least 8", name, d)
		}
		if d := channelGap(k.BubbleMine, k.BubbleTheir); d < 8 {
			t.Errorf("%s: the two bubbles are %d apart, want at least 8", name, d)
		}
		// The reader's side leans on the accent, the host's is the neutral
		// control surface: a person reads the side from the hue before the
		// author line.
		if k.BubbleMine.B <= k.BubbleMine.R {
			t.Errorf("%s: the reader's bubble does not carry the accent's blue", name)
		}
		if d := abs(int(k.BubbleTheir.B) - int(k.BubbleTheir.R)); d > 3 {
			t.Errorf("%s: the host's bubble is not neutral: %d channels apart", name, d)
		}
	}
}

// The tokens are the one scale of the phone: a later edit must not quietly
// shrink the tap target under a thumb or set a caption bigger than the body it
// belongs to.
func TestThePhoneKeepsOneScale(t *testing.T) {
	k := phoneTokens(ui.LightTheme())
	if k.TapTarget < 44 {
		t.Errorf("the tap target is %g DIP, want at least 44", k.TapTarget)
	}
	if !(k.Hairline > 0 && k.Hairline <= 1) {
		t.Errorf("the hairline is %g DIP, want above 0 and at most 1", k.Hairline)
	}
	if !(k.Caption < k.Body && k.Body < k.Label && k.Label < k.Title) {
		t.Errorf("the type ladder is out of order: %g %g %g %g", k.Caption, k.Body, k.Label, k.Title)
	}
	if !(k.BubbleMax > 2*k.BubblePad) {
		t.Errorf("a bubble stops at %g DIP, too narrow to hold its own padding", k.BubbleMax)
	}
	if k.BubbleRadius > k.BubblePad*2 {
		t.Errorf("a bubble's corner %g does not fit its padding %g", k.BubbleRadius, k.BubblePad)
	}
	// The width ruler is one scale too: the wide layout may not squeeze the
	// conversation under the narrowest window the app is built for, and the
	// breakpoint has to sit between the three shapes the acceptance run
	// covers — a portrait phone (360) stays one pane, a landscape phone and
	// the tablet (both 800) get two (layout_test.go).
	if k.Narrowest <= 0 || k.ListWidth <= 0 || k.WideAt <= 0 {
		t.Fatalf("the width ruler is not filled in: narrowest %g, list %g, wide %g", k.Narrowest, k.ListWidth, k.WideAt)
	}
	if got := k.WideAt - k.ListWidth; got < k.Narrowest {
		t.Errorf("at %g DIP the conversation pane gets %g DIP, under the narrowest window of %g", k.WideAt, got, k.Narrowest)
	}
	if k.WideAt <= 360 {
		t.Errorf("the wide layout starts at %g DIP, on the portrait phone it must stay one pane", k.WideAt)
	}
	if k.WideAt > 800 {
		t.Errorf("the wide layout starts at %g DIP, past the tablet it is meant for", k.WideAt)
	}
	if k.ListWidth < 2*k.PagePadding+k.TapTarget {
		t.Errorf("the list's column %g is narrower than its own padding and a tap target", k.ListWidth)
	}
}

// The phone's layout is one ruler: every size and gap is a whole number of 2
// DIP steps, so the list column, the page padding and the controls line up with
// each other in either shape. The hairline is the one sub-pixel line: a seam
// that is drawn, not a size that is laid out.
func TestTheLayoutSitsOnOneGrid(t *testing.T) {
	k := phoneTokens(ui.LightTheme())
	grid := map[string]float32{
		"PagePadding": k.PagePadding, "Gap": k.Gap, "GapSmall": k.GapSmall, "GapMid": k.GapMid, "Section": k.Section,
		"TapTarget": k.TapTarget, "ButtonRadius": k.ButtonRadius, "ButtonPadX": k.ButtonPadX,
		"BarPadX": k.BarPadX, "RowPadY": k.RowPadY, "RowGap": k.RowGap,
		"BubbleRadius": k.BubbleRadius, "BubblePad": k.BubblePad, "BubbleGap": k.BubbleGap,
		"BubbleMax": k.BubbleMax,
		"Narrowest": k.Narrowest, "WideAt": k.WideAt, "ListWidth": k.ListWidth,
	}
	for name, value := range grid {
		if math.Mod(float64(value), 2) != 0 {
			t.Errorf("%s is %g DIP, off the phone's 2 DIP grid", name, value)
		}
	}
	// Type is whole points and never below the phone's floor. The phone's
	// floor is 11, one point under the desktop's (internal/design.
	// MinTextSize, typography.md): the four-step ladder the phone uses is
	// 11/13/15/17, and the 11 is the author line and the tool summary, never
	// a message body.
	for name, value := range map[string]float32{"Caption": k.Caption, "Body": k.Body, "Label": k.Label, "Title": k.Title} {
		if value < 11 {
			t.Errorf("%s is %g pt, under the phone's 11 pt floor", name, value)
		}
		if value != float32(int(value)) {
			t.Errorf("%s is %g pt, not a whole point", name, value)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// channelGap is how far apart two colors are on their widest channel.
func channelGap(a, b ui.Color) int {
	return max(abs(int(a.R)-int(b.R)), abs(int(a.G)-int(b.G)), abs(int(a.B)-int(b.B)))
}
