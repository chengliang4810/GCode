package main

import (
	"math"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// tokens are the phone's own scale: the sizes and the faces a screen draws
// with, in one place. A screen says what it shows and where it goes; how big
// a corner is, and which gray a bubble is, come from here (AGENTS.md §4).
//
// The faces are the reference's palette, measured rather than eyeballed: three
// device pixels are one DIP at 1080×2400
// (docs/investigations/baocode-reference-2026-12-01/reference.md §7, and the
// per-widget readings in .../mobile-baocode-2026-12-01/resume.md §4). The
// reference only has a light screen, so the dark appearance is the same ladder
// one step down: the page under the card, the text over it. Every pair a reader
// has to read keeps its contrast (theme_test.go).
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
	PagePadding                                                  float32
	Gap                                                          float32
	GapSmall                                                     float32
	GapMid                                                       float32
	Section                                                      float32
	TapTarget                                                    float32
	ButtonRadius                                                 float32
	ButtonPadX                                                   float32
	BarPadX                                                      float32
	BarEdgeInset                                                 float32
	BarSide                                                      float32
	BarTitle                                                     float32
	ChatHeaderHeight                                             float32
	SearchHeight                                                 float32
	ListPadding, ProjectLeading, ProjectRowPadding, ProjectTitle float32
	ProjectTileInset, ProjectTileGap                             float32
	RowPadY                                                      float32
	RowGap                                                       float32
	Hairline                                                     float32
	// NavHeight is the bottom navigation's: one 44 DIP tap target with 4
	// above and below, on the same ladder as the rest.
	NavHeight float32
	// NavIcon is the bottom navigation's glyph: 22 DIP, over the 11 pt label
	// the bar sets in Caption (22 and 11 are the measured readings; the
	// bottom bar is 52 DIP tall, as NavHeight already was).
	NavIcon float32

	// A card is a group of settings: a white face on the page's own gray,
	// the window's edge as its outside margin, and no margin inside it —
	// a row draws to the card's edge so its hairline can reach it.
	// CardMargin is the measured 16, the same as PagePadding. CardRadius is
	// the measured 12: the corner trace of the reference's second card runs
	// 7.3 DIP in at 1 below its top, 5.3 at 2, 3.0 at 4 and 1.0 at 7, which
	// is a radius of 12. The first pass guessed 8 by the ladder; that corner
	// is the primary button's, not the card's.
	CardRadius float32
	CardMargin float32
	CardGap    float32
	CardText   float32

	// One row of a card. RowHeight is a row on one line and RowTallHeight
	// one with a subtitle under its label, both measured off the baseline:
	// a group of three rows is 472 device pixels at 3x, which is 52 DIP a
	// row, and the profile group of one two-line row is 72. The icon sits
	// in its own box at the left, RowIconGap from the label. RowIcon is the
	// box the reference's 22×18 DIP ink is drawn in, measured 24 wide with
	// 16 inside the card; RowIconGap is the measured 12.
	//
	// CardPadX is the measured 16 a card keeps inside its own edge: the
	// icon starts there and the hairline under a row starts at the icon
	// rather than at the card's edge (measured x 32…343.7 on a 360 DIP
	// screen, the card itself standing at 16…344).
	RowHeight     float32
	RowTallHeight float32
	RowIcon       float32
	RowIconGap    float32
	CardPadX      float32

	// A list row opens with a 48 DIP leading visual: a colored tile with
	// the conversation's first character, or a folder's line icon. The
	// reference's rows are 67 DIP apart with the leading visual 16…64, the
	// name at 76 and the hairline starting where the name does; the row is
	// RowPadY above and below the visual, which lands within a DIP of that
	// pitch. The tile takes the card's corner: the reference uses one 12
	// DIP corner for its white groups and its colored tiles.
	Leading float32

	// The primary action: a green button the width of the page less
	// PrimaryInset on each side, its label at Title over its own icon. The
	// readings: 48.3 DIP tall and 264 wide on a 360 DIP phone, so the button
	// stands 48 in from each edge. PrimaryRadius is the measured 8, not half
	// the height: the corner trace of the reference's button runs 4.3 DIP in
	// at 1 below its top and reaches the edge by 8 — a tighter corner than
	// the cards' 12. The first pass derived a pill from "half the height" and
	// was wrong. PrimaryIcon is 20 by the ladder, unmeasured.
	PrimaryHeight float32
	PrimaryRadius float32
	PrimaryInset  float32
	PrimaryIcon   float32

	// An empty state's mark: a rounded square painted Muted with the glyph
	// in Card's color at EmptyGlyph, then the heading, the two lines of
	// detail and the primary action under it. The mark measured 72×72 DIP
	// of #757575, which is the Muted step rather than the lighter Faint
	// one (the drawn face uses Muted, 7 steps off). EmptyRadius is the
	// measured 16 off the corner trace; EmptyGlyph is the ladder's 32.
	EmptyMark   float32
	EmptyRadius float32
	EmptyGlyph  float32
	PairingGap  float32

	ComposerInset, ComposerHeight, ComposerAction, ComposerIcon, ComposerFooterHeight float32

	// A sent message's corner, padding and maximum width in DIPs and as a
	// percentage. The reply's line height is a multiple of the body size.
	BubbleRadius         float32
	BubblePad            float32
	BubbleMax            float32
	BubbleWidth          float32
	TranscriptInset      float32
	TranscriptLineHeight float32
	TranscriptMeasure    float32
	MessageActionIcon    float32
	ActivityTrunk        float32
	ActivityBend         float32
	ActivityIconInset    float32
	ActivityIcon         float32
	ActivityRowHeight    float32
	ActivityRowPad       float32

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
	// chevron, the icon a bar did not choose — and is too light to read as
	// a word. Accent is the green a chosen destination, a switch and an
	// icon fill with; a green *word* needs AccentInk instead, the deeper
	// step that stays readable at 11 pt. AccentFill is what a primary
	// button is made of and AccentFillHit the face it takes under the
	// finger, both carrying AccentOn as their label. Page is the gray a
	// screen sits on, Card the white a group of rows stands on, Divider the
	// hairline between two rows.
	Text          style.Color
	Muted         style.Color
	Faint         style.Color
	Accent        style.Color
	AccentInk     style.Color
	AccentFill    style.Color
	AccentFillHit style.Color
	AccentOn      style.Color
	// TileOn is the ink on the colored initials in the conversation list. It is
	// deliberately separate from AccentOn: the green action fill uses dark ink
	// for readable button labels, while the darker conversation tiles use white.
	TileOn           style.Color
	Danger           style.Color
	Page             style.Color
	ConversationPage style.Color
	Surface          style.Color
	Card             style.Color
	Hit              style.Color
	Border           style.Color
	Divider          style.Color
	BubbleMine       style.Color
	// Folder is the Files tab's own blue. The reference draws its folders
	// as a filled sky blue (#84C7F9 measured at the body), which a 1.75
	// stroke cannot carry on a white card: at that lightness the line is
	// 1.9:1 and reads as a smudge. The token is the same hue taken deep
	// enough for a line to stand on the page (theme_test.go) — derived, not
	// measured, and only ever used for a drawn icon.
	Folder                             style.Color
	FolderTop, FolderBottom, FolderTab style.Color
}

// The palette, measured off the reference's screenshots (theme.go's header says
// where). Light is the reference read literally: #07C160 is its green, not
// GCode's blue, and #F5F5F5 is its page, not #F2F2F2 — the eyeballed values the
// first pass used were both a step off. The grays that follow are the ones the
// screenshot counts as its own dominant colors: #191919 for what a row says,
// #6E6E6E for its value, #A8A8A8 for what it draws, #E3E3E3 for the hairline
// and #B8B8B8 for a control's outline.
//
// Dark is the same ladder one step down, because the reference has no dark
// screen to measure: the page under the card, the card under the text, and the
// same green for a fill, with AccentInk lightened so that a green word still
// reads on a near-black page.
var (
	lightPage             = style.Hex("#f5f5f5")
	lightConversationPage = style.Hex("#ededed")
	lightCard             = style.Hex("#ffffff")
	lightHit              = style.Hex("#e8e8e8")
	lightText             = style.Hex("#191919")
	lightMuted            = style.Hex("#6e6e6e")
	lightFaint            = style.Hex("#a8a8a8")
	lightDivider          = style.Hex("#e3e3e3")
	lightBorder           = style.Hex("#b8b8b8")
	lightInk              = style.Hex("#077a3c")
	lightFolder           = style.Hex("#1570ef")

	darkPage    = style.Hex("#121212")
	darkCard    = style.Hex("#1e1e1e")
	darkSurface = style.Hex("#262626")
	darkHit     = style.Hex("#2e2e2e")
	darkText    = style.Hex("#ededed")
	darkMuted   = style.Hex("#a8a8a8")
	darkFaint   = style.Hex("#6e6e6e")
	darkDivider = style.Hex("#2c2c2c")
	darkBorder  = style.Hex("#3a3a3a")
	darkInk     = style.Hex("#3dd68c")
	darkFolder  = style.Hex("#4d9bff")

	// The green both appearances share, and the two faces a primary button
	// takes. The button uses dark ink rather than the reference's white label:
	// white on the measured green is only 2.34:1 at rest and 3.50:1 pressed,
	// below the ordinary-text contrast floor. Conversation tiles keep their own
	// white ink (TileOn), because those tones are dark enough for it.
	accentGreen   = style.Hex("#58be6a")
	accentPress   = style.Hex("#459a54")
	accentOnGreen = style.Hex("#191919")
	tileOn        = style.Hex("#ffffff")
)

// palette is one appearance's faces, before the tokens name them: what a screen
// sits on, what a card stands on, and the green every chosen thing is.
type palette struct {
	page, card, surface, hit   style.Color
	text, muted, faint         style.Color
	divider, border            style.Color
	accent, ink, fill, fillHit style.Color
	on, folder                 style.Color
}

// phonePalette is the reference's palette for one appearance: the measured
// light one, or the dark ladder that mirrors it.
func phonePalette(t *ui.Theme) palette {
	if t.Dark {
		return palette{
			page: darkPage, card: darkCard, surface: darkSurface, hit: darkHit,
			text: darkText, muted: darkMuted, faint: darkFaint,
			divider: darkDivider, border: darkBorder,
			accent: accentGreen, ink: darkInk,
			fill: accentGreen, fillHit: accentPress, on: accentOnGreen,
			folder: darkFolder,
		}
	}
	return palette{
		page: lightPage, card: lightCard, surface: lightCard, hit: lightHit,
		text: lightText, muted: lightMuted, faint: lightFaint,
		divider: lightDivider, border: lightBorder,
		accent: accentGreen, ink: lightInk,
		fill: accentGreen, fillHit: accentPress, on: accentOnGreen,
		folder: lightFolder,
	}
}

// phoneTokens returns the phone's scale for one theme.
func phoneTokens(t *ui.Theme) tokens {
	p := phonePalette(t)
	conversationPage := lightConversationPage
	if t.Dark {
		conversationPage = p.page
	}
	return tokens{
		Narrowest: 320, WideAt: 600, ListWidth: 280,
		PagePadding: 16, Gap: 12, GapSmall: 4, GapMid: 8, Section: 24,
		TapTarget: 44, ButtonRadius: 10, ButtonPadX: 16, BarPadX: 8, BarEdgeInset: 12,
		BarSide: 56, BarTitle: 16, ChatHeaderHeight: 54, SearchHeight: 44,
		ListPadding: 12, ProjectLeading: 42, ProjectRowPadding: 7, ProjectTitle: 15,
		ProjectTileInset: 2.5, ProjectTileGap: 1.75,
		RowPadY: 10, RowGap: 2, Hairline: 0.5, NavHeight: 52, NavIcon: 22,
		CardRadius: 12, CardMargin: 14, CardPadX: 14, CardGap: 22, CardText: 15,
		RowHeight: 46, RowTallHeight: 72, RowIcon: 22, RowIconGap: 10,
		Leading:       48,
		PrimaryHeight: 44, PrimaryRadius: 8, PrimaryInset: 42, PrimaryIcon: 18,
		EmptyMark: 64, EmptyRadius: 14, EmptyGlyph: 46, PairingGap: 18,
		ComposerInset: 12, ComposerHeight: 46, ComposerAction: 34, ComposerIcon: 24, ComposerFooterHeight: 36,
		BubbleRadius: 16, BubblePad: 12, BubbleMax: 560, BubbleWidth: 84,
		TranscriptInset: 20, TranscriptLineHeight: 1.65, TranscriptMeasure: 560, MessageActionIcon: 16,
		ActivityTrunk: 5.5, ActivityBend: 6, ActivityIconInset: 24, ActivityIcon: 16,
		ActivityRowHeight: 34, ActivityRowPad: 4,
		Caption: 11, Body: 13, Label: 15, Title: 17, Display: 20,
		Text: p.text, Muted: p.muted, Faint: p.faint,
		Accent: p.accent, AccentInk: p.ink,
		AccentFill: p.fill, AccentFillHit: p.fillHit, AccentOn: p.on,
		Danger: t.Danger,
		Page:   p.page, ConversationPage: conversationPage, Surface: p.surface, Card: p.card,
		Hit: p.hit, Border: p.border, Divider: p.divider,
		Folder:       p.folder,
		FolderTop:    style.Hex("#a1d5fa"),
		FolderBottom: style.Hex("#78b5e4"),
		FolderTab:    style.Hex("#6aa5d8"),
		BubbleMine:   p.card,
		TileOn:       tileOn,
	}
}

// tileTones are the colored initials the conversation list opens its rows with.
// The reference's list draws each project as a mosaic of small colored tiles
// under white initials; the hues below are that mosaic's families (brown, olive,
// teal, purple, indigo, slate), each taken deep enough for white to read at 4.5:1
// (theme_test.go). One tile per conversation instead of a mosaic of a project's
// conversations: this list is conversations, and a mosaic would claim a grouping
// the host does not send.
var tileTones = []style.Color{
	style.Hex("#6d4c41"),
	style.Hex("#827717"),
	style.Hex("#00695c"),
	style.Hex("#6a1b9a"),
	style.Hex("#303f9f"),
	style.Hex("#455a64"),
}

// tileTone is the tone a conversation's tile takes: the same name always lands
// on the same color, so a row keeps its identity across refreshes without the
// host sending one. FNV-1a over the name, folded into the ladder's length.
func tileTone(name string) style.Color {
	var h uint32 = 2166136261
	for _, r := range name {
		h ^= uint32(r)
		h *= 16777619
	}
	return tileTones[int(h%uint32(len(tileTones)))]
}

// contrastRatio is the WCAG ratio between two colors, from 1 to 21: how far
// apart two faces are for a person reading them.
func contrastRatio(a, b style.Color) float64 {
	lum := func(c style.Color) float64 {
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
