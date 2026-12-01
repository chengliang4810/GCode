package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

// tokens are the phone's own scale: the sizes and the faces a screen draws
// with, in one place. A screen says what it shows and where it goes; how big
// a corner is, and which gray a bubble is, come from here (AGENTS.md §4).
//
// The faces are tints of the window's theme, not a second palette: a light and
// a dark system each get their own, and every pair here keeps the theme's text
// readable (tokens_test.go).
type tokens struct {
	// The window's width ruler, in DIPs. Below WideAt one pane fills the
	// window at a time; from it the list and the open conversation stand side
	// by side. WideAt is Narrowest plus the list's own width, so the
	// conversation pane never gets narrower than the smallest window the
	// phone is built for (Narrowest is the 320 the top bar keeps its title
	// at). The list is a column of the same scale, not a second layout: it
	// keeps PagePadding and the same row and type tokens the narrow list
	// uses, and the seam is its own right border, so it stays inside
	// ListWidth.
	Narrowest float32
	WideAt    float32
	ListWidth float32

	// Layout, in DIPs. The gap ladder is 4/8/12/16/24: GapSmall inside a
	// row, GapMid between a control and its label, Gap between blocks,
	// PagePadding at the screen's edge, Section between the sections of a
	// form. Five steps, no arbitrary numbers in a screen.
	PagePadding  float32
	Gap          float32
	GapSmall     float32
	GapMid       float32
	Section      float32
	TapTarget    float32
	ButtonRadius float32
	ButtonPadX   float32
	BarPadX      float32
	RowPadY      float32
	RowGap       float32
	Hairline     float32
	// NavHeight is the bottom navigation's: one 44 DIP tap target with 4
	// above and below, on the same ladder as the rest.
	NavHeight float32
	// NavIcon is the bottom navigation's glyph: 26 DIP, over the 11 pt
	// label the bar sets in Caption.
	NavIcon float32

	// A card is a group of settings: a white face on the page's own gray,
	// the window's edge as its outside margin, and no margin inside it —
	// a row draws to the card's edge so its hairline can reach it.
	CardRadius float32
	CardMargin float32

	// One row of a card. RowHeight is a row on one line and RowTallHeight
	// one with a subtitle under its label, both measured off the baseline:
	// a group of three rows is 472 device pixels at 3x, which is 52 DIP a
	// row, and the profile group of one two-line row is 72. The icon sits
	// in its own box at the left, RowIconGap from the label, and the
	// hairline under the row starts at the icon's right edge rather than
	// at the window's.
	RowHeight     float32
	RowTallHeight float32
	RowIcon       float32
	RowIconGap    float32

	// The primary action: a green pill the width of the page less
	// PrimaryInset on each side, its label at Title over its own icon.
	PrimaryHeight float32
	PrimaryRadius float32
	PrimaryInset  float32
	PrimaryIcon   float32

	// An empty state's mark: a rounded square painted Faint with the
	// glyph in Card's color at EmptyGlyph, then the heading, the two lines
	// of detail and the primary action under it.
	EmptyMark   float32
	EmptyRadius float32
	EmptyGlyph  float32

	// A message bubble: its corner, its room inside, the room between its
	// parts, and the measure it stops at on a wide screen. Without that last
	// one a line runs 2100 px across a landscape phone
	// (docs/investigations/mobile-visual-2026-12-01/before.md).
	BubbleRadius float32
	BubblePad    float32
	BubbleGap    float32
	BubbleMax    float32

	// Type, in points: captions are the author, the tool summary, the
	// list's second line and the bottom navigation's label; body is a
	// message; label is a paragraph of detail; title is a row's label, a
	// row's value and an empty state's heading; display is a page's own
	// title. Five steps: 11/13/15/17/20.
	Caption float32
	Body    float32
	Label   float32
	Title   float32
	Display float32

	// Faces. Muted is for what the page says about itself, never for text
	// on a bubble; Faint is for what the page draws rather than says — a
	// chevron, the mark of an empty state, the icon a bar did not choose —
	// and is too light to read as a word. Accent is the green a chosen
	// destination and a switch fill with; AccentInk is the deeper step a
	// green *word* needs to stay readable at 11 pt; AccentFill is what a
	// primary button is made of, which a dark theme deepens so that
	// AccentOn reads on it.
	Text          ui.Color
	Muted         ui.Color
	Faint         ui.Color
	Accent        ui.Color
	AccentInk     ui.Color
	AccentFill    ui.Color
	AccentFillHit ui.Color
	AccentOn      ui.Color
	Danger        ui.Color
	Page          ui.Color
	Surface       ui.Color
	Card          ui.Color
	Hit           ui.Color
	Border        ui.Color
	Divider       ui.Color
	BubbleMine    ui.Color
	BubbleTheir   ui.Color
}

// bubbleTint is how much of the accent colors a message the reader sent. 14%
// reads as a different surface on both appearances while the theme's text keeps
// its contrast (tokens_test.go).
const bubbleTint = 0.14

// phoneTokens returns the phone's scale for one theme. The bubbles are tints of
// that theme's own background and surface: the reader's messages lean on the
// accent, the host's sit on the control surface, so a person can tell who said
// what before reading a word of it.
func phoneTokens(t *ui.Theme) tokens {
	accent, accentHit, accentOn := accentFace(t)
	return tokens{
		Narrowest: 320, WideAt: 600, ListWidth: 280,
		PagePadding: 16, Gap: 12, GapSmall: 4, GapMid: 8, Section: 24,
		TapTarget: 44, ButtonRadius: 10, ButtonPadX: 16, BarPadX: 8,
		RowPadY: 10, RowGap: 2, Hairline: 0.5, NavHeight: 52,
		BubbleRadius: 16, BubblePad: 12, BubbleGap: 8, BubbleMax: 560,
		Caption: 11, Body: 13, Label: 15, Title: 17,
		Text: t.Text, Muted: t.TextMuted, Accent: t.Accent,
		AccentFill: accent, AccentFillHit: accentHit, AccentOn: accentOn, Danger: t.Danger,
		Surface: t.Surface, Hit: t.SurfacePressed, Border: t.Border,
		BubbleMine:  t.Background.Mix(t.Accent, bubbleTint),
		BubbleTheir: t.Surface,
	}
}

// accentFace is the accent fill, the face while it is pressed, and the color of
// its label, chosen so that the label reads at 4.5:1 at rest and while the
// finger holds it (tokens_test.go).
//
// The light theme's accent takes its white label as it is. A dark theme's is
// light enough that white reads at only 3.7:1, so the fill is the deeper blue
// the theme already carries as its pressed face, and the press goes deeper
// still. A theme where neither works keeps its accent and takes the dark
// background as its label, with the press moving away from it.
func accentFace(t *ui.Theme) (face, hit, label ui.Color) {
	if contrastRatio(t.AccentText, t.Accent) >= 4.5 {
		return t.Accent, t.AccentPressed, t.AccentText
	}
	if contrastRatio(t.AccentText, t.AccentPressed) >= 4.5 {
		return t.AccentPressed, t.AccentPressed.Mix(t.Background, 0.4), t.AccentText
	}
	return t.Accent, t.Accent.Mix(t.Text, 0.16), t.Background
}

// contrastRatio is the WCAG ratio between two colors, from 1 to 21: how far
// apart two faces are for a person reading them.
func contrastRatio(a, b ui.Color) float64 {
	lum := func(c ui.Color) float64 {
		channel := func(v uint8) float64 {
			s := float64(v) / 255
			if s <= 0.03928 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*channel(c.R) + 0.7152*channel(c.G) + 0.0722*channel(c.B)
	}
	la, lb := lum(a), lum(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
