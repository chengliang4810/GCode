package main

import (
	"math"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The phone's faces are the reference's palette, measured off its screenshots
// (the six supplied portrait screenshots), so every
// appearance the system can hand the app has to keep its text readable on them:
// a message in its bubble and on the page alike. These tests are the guard
// on the token file: they say what a face must satisfy, not which gray it is.

// appearances is every theme the app can be given: the system's light and dark.
func appearances() map[string]*ui.Theme {
	return map[string]*ui.Theme{"light": ui.LightTheme(), "dark": ui.DarkTheme()}
}

func TestTranscriptTextStaysReadableInEveryAppearance(t *testing.T) {
	for name, theme := range appearances() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		k := phoneTokens()
		for face, color := range map[string]s.Color{"the reader's bubble": k.BubbleMine, "the reply's page": k.ConversationPage} {
			if got := contrastRatio(k.Text, color); got < 4.5 {
				t.Errorf("%s: text on %s is %g:1, want at least 4.5", name, face, got)
			}
		}
		// Captions and empty-state instructions use Muted on the page.
		if got := contrastRatio(k.Muted, k.Page); got < 4.5 {
			t.Errorf("%s: a caption on the page is %g:1, want at least 4.5", name, got)
		}
		// A green word — the entry at the end of a top bar, the chosen tab —
		// is AccentInk rather than the fill's green, because the fill's green
		// is 2.4:1 on a light page. That is what the ink is for.
		if got := contrastRatio(k.AccentInk, k.Page); got < 4.5 {
			t.Errorf("%s: a green word on the page is %g:1, want at least 4.5", name, got)
		}
		// A primary button's label must remain readable in both its resting and
		// pressed faces. The reference's white label was only 2.34:1/3.50:1 on
		// the current green, so AccentOn is a separate dark ink token. The
		// reference does not override the accessibility floor for an action.
		for state, color := range map[string]s.Color{"at rest": k.AccentFill, "pressed": k.AccentFillHit} {
			if got := contrastRatio(k.AccentOn, color); got < 4.5 {
				t.Errorf("%s: the label of a primary button %s is %g:1, want at least 4.5", name, state, got)
			}
		}
		// The pill has to be visible as a shape on the page: a fill a step
		// from the page under it is not a button.
		if got := channelGap(k.AccentFill, k.Page); got < 32 {
			t.Errorf("%s: a primary fill is %d from the page per channel, want at least 32", name, got)
		}
		// Pressing a primary button has to be visible: a face that barely
		// moves leaves a tap unanswered.
		if d := channelGap(k.AccentFill, k.AccentFillHit); d < 8 {
			t.Errorf("%s: a pressed primary button moves %d per channel, want at least 8", name, d)
		}
		// A card has to stand on the page, and a hairline has to stand on the
		// card: the reference's three faces are #FFFFFF / #F5F5F5 / #E3E3E3,
		// and a pair that collapsed would be one face.
		if d := channelGap(k.Card, k.Page); d < 8 {
			t.Errorf("%s: a card is %d from the page per channel, want at least 8", name, d)
		}
		if d := channelGap(k.Divider, k.Card); d < 8 {
			t.Errorf("%s: a hairline is %d from the card per channel, want at least 8", name, d)
		}
		// The outline of a control, and the face it takes while pressed, both
		// have to be visible against what they sit on.
		if d := channelGap(k.Border, k.Card); d < 8 {
			t.Errorf("%s: a control's outline is %d from the card per channel, want at least 8", name, d)
		}
		if d := channelGap(k.Hit, k.Page); d < 8 {
			t.Errorf("%s: a pressed row is %d from the page per channel, want at least 8", name, d)
		}
		// A folder is drawn, not read: 3:1 is the bar for a graphical object,
		// and the reference's own sky blue is too light for a line.
		if got := contrastRatio(k.Folder, k.Card); got < 3 {
			t.Errorf("%s: a folder icon on a card is %g:1, want at least 3", name, got)
		}
	}
}

// A conversation's tile is a colored face under a white initial. The reference's
// mosaic draws white on mid-tone colors; every tone has to keep that initial
// readable, or the tile names a conversation in a color it cannot be read in.
func TestEveryTileToneCarriesItsWhiteInitial(t *testing.T) {
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	tileInk := phoneTokens().TileOn
	for i, tone := range tileTones {
		if got := contrastRatio(tileInk, tone); got < 4.5 {
			t.Errorf("tone %d (%v) carries its initial at %g:1, want at least 4.5", i, tone, got)
		}
	}
	// A name keeps its tone across frames, and the ladder is actually used:
	// a hash that lands on one color is a list where every tile looks alike.
	first := tileTone("Fix the build")
	if again := tileTone("Fix the build"); again != first {
		t.Error("the same conversation changed its tile tone between calls")
	}
	seen := map[s.Color]bool{}
	for _, name := range []string{"Fix the build", "New conversation", "游戏", "zeron", "octopus", "Test", "drag"} {
		seen[tileTone(name)] = true
	}
	if len(seen) < 3 {
		t.Errorf("seven names landed on %d tile tones, want a visible spread", len(seen))
	}
}

func TestSentBubbleStandsApartFromThePage(t *testing.T) {
	for name, theme := range appearances() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		k := phoneTokens()
		if d := channelGap(k.BubbleMine, k.ConversationPage); d < 8 {
			t.Errorf("%s: the reader's bubble is %d from the page, want at least 8", name, d)
		}
		if k.BubbleMine != k.Card {
			t.Errorf("%s: the reader's bubble is %v, want the card surface %v", name, k.BubbleMine, k.Card)
		}
	}
}

// The tokens are the one scale of the phone: a later edit must not quietly
// shrink the tap target under a thumb or set a caption bigger than the body it
// belongs to.
func TestThePhoneKeepsOneScale(t *testing.T) {
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	if k.TapTarget < 44 {
		t.Errorf("the tap target is %g DIP, want at least 44", k.TapTarget)
	}
	if !(k.Hairline > 0 && k.Hairline <= 1) {
		t.Errorf("the hairline is %g DIP, want above 0 and at most 1", k.Hairline)
	}
	if !(k.Caption < k.Body && k.Body < k.Label && k.Label < k.Title && k.Title < k.Display) {
		t.Errorf("the type ladder is out of order: %g %g %g %g %g", k.Caption, k.Body, k.Label, k.Title, k.Display)
	}
	// A card's row is taller than the tap target it holds, and a two-line row
	// taller than a one-line row: the reference measures 52 and 72.
	if k.RowHeight < k.TapTarget {
		t.Errorf("a card row is %g DIP, under the %g DIP tap target inside it", k.RowHeight, k.TapTarget)
	}
	if k.RowTallHeight <= k.RowHeight {
		t.Errorf("a two-line row is %g DIP, not taller than the %g DIP one-line row", k.RowTallHeight, k.RowHeight)
	}
	if k.CardMargin != k.CardPadX {
		t.Errorf("settings card margin %g and padding %g should match", k.CardMargin, k.CardPadX)
	}
	// The primary action's corner is the measured 8, not half its height:
	// the first pass guessed a pill and the reference's corner trace says
	// otherwise (theme.go). The card's own corner is 12 and the mark's 16;
	// the reference draws each measure, so they are not one token.
	if k.PrimaryRadius >= k.PrimaryHeight/2 {
		t.Errorf("a primary button's corner is %g DIP, half its %g DIP height or more: that is the pill the reference does not draw", k.PrimaryRadius, k.PrimaryHeight)
	}
	if k.PrimaryRadius >= k.CardRadius {
		t.Errorf("a primary button's corner is %g DIP, the cards' is %g: the reference's button corner is the tighter one", k.PrimaryRadius, k.CardRadius)
	}
	if k.PrimaryIcon >= k.PrimaryHeight {
		t.Errorf("a primary button's icon is %g DIP, as tall as the %g DIP button", k.PrimaryIcon, k.PrimaryHeight)
	}
	// A list row's leading visual holds the tile's initial, and the row's
	// title starts a RowIconGap after it.
	if k.Leading < k.RowIcon {
		t.Errorf("a list's leading visual is %g DIP, smaller than a row's %g DIP icon", k.Leading, k.RowIcon)
	}
	if k.CardRadius > k.Leading/2 {
		t.Errorf("a tile's corner %g does not fit its %g DIP side", k.CardRadius, k.Leading)
	}
	// An empty state's mark holds its glyph, and its detail lines fit under it.
	if k.EmptyGlyph >= k.EmptyMark {
		t.Errorf("an empty state's glyph is %g DIP, as big as the %g DIP mark", k.EmptyGlyph, k.EmptyMark)
	}
	if k.EmptyRadius > k.EmptyMark/2 {
		t.Errorf("an empty state's corner %g does not fit its %g DIP mark", k.EmptyRadius, k.EmptyMark)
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
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	grid := map[string]float32{
		"PagePadding": k.PagePadding, "Gap": k.Gap, "GapSmall": k.GapSmall, "GapMid": k.GapMid, "Section": k.Section,
		"TapTarget": k.TapTarget, "ButtonRadius": k.ButtonRadius, "ButtonPadX": k.ButtonPadX,
		"BarPadX": k.BarPadX, "RowPadY": k.RowPadY, "RowGap": k.RowGap,
		"NavHeight": k.NavHeight, "NavIcon": k.NavIcon,
		"CardRadius": k.CardRadius, "CardMargin": k.CardMargin, "CardPadX": k.CardPadX,
		"RowHeight": k.RowHeight, "RowTallHeight": k.RowTallHeight, "RowIcon": k.RowIcon, "RowIconGap": k.RowIconGap,
		"Leading":       k.Leading,
		"PrimaryHeight": k.PrimaryHeight, "PrimaryRadius": k.PrimaryRadius,
		"PrimaryInset": k.PrimaryInset, "PrimaryIcon": k.PrimaryIcon,
		"EmptyMark": k.EmptyMark, "EmptyRadius": k.EmptyRadius, "EmptyGlyph": k.EmptyGlyph,
		"BubbleRadius": k.BubbleRadius, "BubblePad": k.BubblePad, "BubbleMax": k.BubbleMax,
		"TranscriptInset": k.TranscriptInset, "TranscriptMeasure": k.TranscriptMeasure, "MessageActionIcon": k.MessageActionIcon,
		"Narrowest": k.Narrowest, "WideAt": k.WideAt, "ListWidth": k.ListWidth,
	}
	for name, value := range grid {
		if math.Mod(float64(value), 2) != 0 {
			t.Errorf("%s is %g DIP, off the phone's 2 DIP grid", name, value)
		}
	}
	// Type is whole points and never below the phone's floor. The phone's
	// floor is 11, one point under the desktop's (internal/design.
	// MinTextSize, typography.md): the five-step ladder the phone uses is
	// 11/13/15/17/20, and the 11 is the author line, the tool summary and the
	// bottom navigation's label, never a message body.
	for name, value := range map[string]float32{"Caption": k.Caption, "Body": k.Body, "Label": k.Label, "Title": k.Title, "Display": k.Display} {
		if value < 11 {
			t.Errorf("%s is %g pt, under the phone's 11 pt floor", name, value)
		}
		if value != float32(int(value)) {
			t.Errorf("%s is %g pt, not a whole point", name, value)
		}
	}
}

// The three sizes the reference was measured down to (reference.md §7, "尺寸
// 结论") are the tokens themselves, not numbers a screen re-derives: a later
// edit that "simplifies" the page padding, the section gap or the row height
// takes the phone off the reference it is judged against. The row height in
// particular has its own token: RowPadY's 10 is a list row's, not this one's.
func TestTheMeasuredReadingsAreTheTokens(t *testing.T) {
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	for _, reading := range []struct {
		name      string
		got, want float32
	}{
		{"PagePadding", k.PagePadding, 16},
		{"CardPadX", k.CardPadX, 14},
		{"CardMargin", k.CardMargin, 14},
		{"CardGap", k.CardGap, 22},
		{"CardText", k.CardText, 15},
		{"Section", k.Section, 24},
		{"RowHeight", k.RowHeight, 46},
		{"RowTallHeight", k.RowTallHeight, 72},
		{"Leading", k.Leading, 48},
		{"PrimaryHeight", k.PrimaryHeight, 44},
		{"PrimaryInset", k.PrimaryInset, 42},
		{"PrimaryRadius", k.PrimaryRadius, 8},
		{"CardRadius", k.CardRadius, 12},
		{"EmptyMark", k.EmptyMark, 64},
		{"EmptyRadius", k.EmptyRadius, 14},
		{"NavHeight", k.NavHeight, 52},
		{"NavIcon", k.NavIcon, 22},
		{"Display", k.Display, 20},
	} {
		if reading.got != reading.want {
			t.Errorf("%s is %g DIP, the measured reading is %g (the six supplied portrait screenshots)", reading.name, reading.got, reading.want)
		}
	}
	if got := 2*k.RowPadY + k.RowGap; got == k.RowHeight {
		t.Errorf("a card row is RowPadY's sum (%g DIP): the reference's 52 needs its own token", got)
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// channelGap is how far apart two colors are on their widest channel.
func channelGap(a, b s.Color) int {
	return max(abs(int(a.R)-int(b.R)), abs(int(a.G)-int(b.G)), abs(int(a.B)-int(b.B)))
}
