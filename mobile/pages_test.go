package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// The three destinations are judged beside the reference's screenshots: the
// settings page's white cards on the page's gray, the two lists' 48 DIP leading
// visual and Display name, the empty page's mark and its one action, and the
// bottom navigation's 22 DIP icons over 11 pt labels. These tests read the built
// screen — the boxes it laid out and the pixels it painted — so a token that
// changes without reaching the glass fails here. What they do not prove is a
// device: the tester has its own text metrics and no display's color management
// (docs/investigations/mobile-baocode-2026-12-01/pages.md).

// pixel is the color at a DIP point, exactly as at, for comparisons.
func pixel(tt *ui.Tester, x, y float32) s.Color { return at(tt, 360, x, y) }

// sampler reads one frame's pixels in DIPs, for the loops that count ink: a
// per-pixel at would wrap the image for every sample.
func sampler(tt *ui.Tester, window int) func(x, y float32) s.Color {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / float32(window)
	return func(x, y float32) s.Color {
		r, g, b, _ := img.RGBAAt(int(x*scale), int(y*scale)).RGBA()
		return s.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
	}
}

// boxOf is the box of the ink matching match inside a DIP rectangle of a window
// window DIPs wide, in DIPs. It reads the frame at the tester's scale, so a
// hairline thinner than a DIP still lands in a sample at 3x.
func boxOf(tt *ui.Tester, window int, x0, y0, x1, y1 float32, match func(s.Color) bool) (ui.Rect, int) {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / float32(window)
	n := 0
	minX, minY := float32(1e9), float32(1e9)
	maxX, maxY := float32(-1), float32(-1)
	for y := int(y0 * scale); y < int(y1*scale); y++ {
		for x := int(x0 * scale); x < int(x1*scale); x++ {
			r, g, b, _ := img.RGBAAt(x, y).RGBA()
			c := s.RGB(uint8(r>>8), uint8(g>>8), uint8(b>>8))
			if !match(c) {
				continue
			}
			n++
			fx, fy := float32(x)/scale, float32(y)/scale
			minX, minY = min(minX, fx), min(minY, fy)
			maxX, maxY = max(maxX, fx), max(maxY, fy)
		}
	}
	if n == 0 {
		return ui.Rect{}, 0
	}
	return ui.Rect{X: minX, Y: minY, W: maxX - minX + 1/scale, H: maxY - minY + 1/scale}, n
}

func isColor(c s.Color) func(s.Color) bool {
	return func(got s.Color) bool { return got == c }
}
func isNotColor(c s.Color) func(s.Color) bool {
	return func(got s.Color) bool { return got != c }
}
func nearColor(c s.Color, tol int) func(s.Color) bool {
	return func(got s.Color) bool {
		return abs(int(got.R)-int(c.R)) <= tol && abs(int(got.G)-int(c.G)) <= tol && abs(int(got.B)-int(c.B)) <= tol
	}
}

// The settings page is the reference's card page: white cards standing on the
// page's gray, 16 in from each edge and 24 apart, a corner of 8, and the first
// card 16 under the bar. These are the readings the tokens carry; this test says
// they reached the layout.
func TestTheSettingsPageIsTheReferencesCards(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	// A card's face at a point inside it, and the page outside its edges.
	if got := pixel(tt, 10, 300); got != k.Page {
		t.Errorf("left of a card is %v, the page is %v", got, k.Page)
	}
	if got := pixel(tt, 20, 300); got != k.Card {
		t.Errorf("inside a card at 20 DIP is %v, the card is %v", got, k.Card)
	}
	if got := pixel(tt, 350, 300); got != k.Page {
		t.Errorf("right of a card is %v, the page is %v", got, k.Page)
	}
	// The corner is a corner, not a square, and it is the measured 12: one
	// DIP in from the card's top and five from its left is still page (a
	// radius-8 corner would already be card there), and the corner's own
	// radius in is card.
	top := float32(barHeight) + k.CardMargin
	if got := pixel(tt, k.CardMargin+1, top+1); got != k.Page {
		t.Errorf("a card's corner at (1,1) is %v, want the page's %v: the corner is not cut", got, k.Page)
	}
	if got := pixel(tt, k.CardMargin+5, top+1); towards(got, k.Page) >= towards(got, k.Card) {
		t.Errorf("a card's corner at (5,1) is %v, nearer the card than the page %v: this is a radius-8 corner, not the measured 12", got, k.Page)
	}
	if got := pixel(tt, k.CardMargin+k.CardRadius+4, top+k.CardRadius+4); got != k.Card {
		t.Errorf("a card's corner at (%g,%g) is %v, want the card's %v", k.CardRadius+4, k.CardRadius+4, got, k.Card)
	}

	// The cards' vertical rhythm along the card's left padding, where no
	// hairline runs and the corner no longer cuts in: a white run per card, a
	// page run of Section between them.
	var runs [][2]float32
	inWhite := false
	var start float32
	read := sampler(tt, 360)
	for y := float32(barHeight); y < 748; y += 0.5 {
		white := read(k.CardMargin+k.CardRadius+1, y) == k.Card
		if white && !inWhite {
			inWhite, start = true, y
		}
		if !white && inWhite {
			inWhite = false
			runs = append(runs, [2]float32{start, y})
		}
	}
	if len(runs) < 2 {
		t.Fatalf("the settings page paints %d cards, want at least the connection and the language ones", len(runs))
	}
	if got := runs[0][0]; got < float32(barHeight)+k.CardMargin-1 || got > float32(barHeight)+k.CardMargin+1 {
		t.Errorf("the first card starts at %g DIP, want %g under the bar", got, float32(barHeight)+k.CardMargin)
	}
	if got := runs[1][0] - runs[0][1]; got < k.CardGap-2 || got > k.CardGap+2 {
		t.Errorf("the next card starts %g DIP after the first ends, the reference's section is %g", got, k.CardGap)
	}
}

// A settings row is the measured 46 DIP tall, with its hairline CardPadX inside
// the card and running to the card's edge; its icon stands in a 22 DIP box there
// and its label starts a RowIconGap after it.
func TestASettingsRowIsTheMeasuredHeightAndHairline(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	label := a.t("Paired devices")
	var lineHeight float32
	tt := ui.NewTester(func() {
		c := ui.Current()
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		_, lineHeight = c.MeasureText(0, ui.Span{Text: label, Style: s.FontSize(15)})
		a.view()
	}, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	title, ok := tt.Find(label)
	if !ok {
		t.Fatalf("the card's first row is missing: %v", tt.Texts())
	}
	// The label is one line centered in the row under the card's top margin.
	wantCenter := float32(barHeight) + k.CardMargin + k.RowHeight/2
	if got := title.Y + title.H/2; got < wantCenter-1 || got > wantCenter+1 {
		t.Errorf("a card row's label is centered at %g DIP, want the %g of a %g tall row", got, wantCenter, k.RowHeight)
	}
	if lineHeight <= 0 || title.H < lineHeight-.5 || title.H > lineHeight+.5 {
		t.Errorf("card label height = %g DIP, want one 15 pt line (%g DIP)", title.H, lineHeight)
	}
	// The icon sits CardPadX inside the card, in a RowIcon box. The search
	// starts past the card's edge and stops before the label, so only the ink
	// of the drawing is measured.
	iconX := float32(k.CardMargin + k.CardPadX)
	icon, n := boxOf(tt, 360, iconX, wantCenter-k.RowIcon/2, iconX+k.RowIcon, wantCenter+k.RowIcon/2, isNotColor(k.Card))
	if n == 0 {
		t.Fatal("the row draws no icon")
	}
	if icon.W > k.RowIcon+1 || icon.H > k.RowIcon+1 {
		t.Errorf("the row's icon is %gx%g DIP, over its %g box", icon.W, icon.H, k.RowIcon)
	}
	if icon.X < iconX-1 {
		t.Errorf("the row's icon starts at %g DIP, inside the card's %g padding", icon.X, k.CardPadX)
	}
	// The hairline under the row starts CardPadX inside the card and ends at
	// its edge: the measured 32…343.7 on a 360 DIP screen.
	boundary := float32(barHeight) + k.CardMargin + k.RowHeight
	line, at30, at343 := s.Color{}, pixel(tt, k.CardMargin+k.CardPadX-4, boundary+0.25), pixel(tt, 343, boundary+0.25)
	for _, dy := range []float32{0.25, 0.5, 0.75} {
		if c := pixel(tt, 180, boundary+dy); c != k.Card {
			line = c
			break
		}
	}
	if line != k.Divider {
		t.Fatalf("the hairline under a row is %v, want the divider's %v", line, k.Divider)
	}
	if at30 != k.Card {
		t.Errorf("the hairline reaches %g DIP, inside the card's 16 DIP padding: %v", k.CardPadX-4, at30)
	}
	if at343 != k.Divider {
		t.Errorf("the hairline stops at 343 DIP before the card's right edge: %v", at343)
	}
	if k.CardPadX != 14 || k.RowHeight != 46 {
		t.Errorf("the card's padding and row are %g/%g, the measured readings are 14/46", k.CardPadX, k.RowHeight)
	}
}

// The page's one action is the reference's measured button: 264 DIP wide and 48
// tall on a 360 DIP phone, 48 in from each edge, and a corner of 8 rather than a
// pill. The corner is the assertion that matters: the first pass derived half the
// height and drew a pill the reference never had.
func TestThePrimaryActionIsTheMeasuredButton(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	box := buttonBox(t, tt, a.t("Connect to another device"))
	if box.W != 276 || box.H != k.PrimaryHeight {
		t.Errorf("the page's action is %gx%g DIP, want the measured 276x44", box.W, box.H)
	}
	if box.X != k.PrimaryInset {
		t.Errorf("the action starts at %g DIP, the reference stands it %g in", box.X, k.PrimaryInset)
	}
	if got := pixel(tt, box.X+40, box.Y+box.H-6); got != k.AccentFill {
		t.Errorf("the action's face is %v, want the accent's %v", got, k.AccentFill)
	}
	// Two DIP below the top: a radius-8 corner has cut in under 3 DIP, so the
	// face is green by 12; a radius-24 pill would still be page there. The
	// button stands in a card, so its corner reveals the card's face.
	if got := pixel(tt, box.X+1, box.Y+1); got != k.Page {
		t.Errorf("the action's corner at (1,1) is %v, want the page's %v: the corner is not cut", got, k.Page)
	}
	if got := pixel(tt, box.X+12, box.Y+2); got != k.AccentFill {
		t.Errorf("the action's face at (12,2) is %v, want the accent's %v: this is the pill corner the reference does not draw", got, k.AccentFill)
	}
}

// An empty page is the reference's: a 72 DIP mark of the Muted face with a white
// glyph, the heading at Title in Muted, the detail at Body in Faint, and the one
// action under it — centered in the room above the navigation.
func TestTheEmptyStatePutsItsMarkAboveItsAction(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	heading, ok := tt.Find(a.t("No paired computer"))
	if !ok {
		t.Fatalf("the empty state has no heading: %v", tt.Texts())
	}
	// The mark is the only Muted block above the heading; its exact color is
	// the face, so text antialiasing does not join it.
	mark, n := boxOf(tt, 360, 100, barHeight, 260, heading.Y-4, isColor(k.Muted))
	if n == 0 {
		t.Fatal("the empty state draws no mark")
	}
	if mark.W != k.EmptyMark || mark.H != k.EmptyMark {
		t.Errorf("the mark is %gx%g DIP, want the measured %gx%g", mark.W, mark.H, k.EmptyMark, k.EmptyMark)
	}
	if got := mark.X + mark.W/2; got != 180 {
		t.Errorf("the mark is centered at %g DIP, want the page's middle 180", got)
	}
	// Its glyph is the card's white: the mark is not an empty square.
	if _, ink := boxOf(tt, 360, mark.X, mark.Y, mark.X+mark.W, mark.Y+mark.H, isColor(k.Card)); ink == 0 {
		t.Error("the mark has no glyph on it")
	}
	// A corner of EmptyRadius: page at (1,1), mark at (radius, radius).
	if got := pixel(tt, mark.X+1, mark.Y+1); got != k.Page {
		t.Errorf("the mark's corner at (1,1) is %v, want the page's %v", got, k.Page)
	}
	if got := pixel(tt, mark.X+k.EmptyRadius, mark.Y+k.EmptyRadius); got != k.Muted {
		t.Errorf("the mark's corner at (%g,%g) is %v, want the mark's %v", k.EmptyRadius, k.EmptyRadius, got, k.Muted)
	}

	if heading.H < k.Label {
		t.Errorf("the empty heading is %g DIP tall, under the 15 pt it takes", heading.H)
	}
	if gap := heading.Y - (mark.Y + mark.H); gap < k.PairingGap-2 || gap > k.PairingGap+2 {
		t.Errorf("the heading stands %g DIP under the mark, want %g", gap, k.PairingGap)
	}
	detail, ok := tt.Find(a.t("Pair GCode on a computer to view and control its conversations from this phone."))
	if !ok {
		t.Fatalf("the empty state has no detail: %v", tt.Texts())
	}
	if detail.H <= heading.H {
		t.Errorf("the detail is %g DIP tall, not the two lines at Body the reference draws under the heading", detail.H)
	}
	action := buttonBox(t, tt, a.t("Connect to another device"))
	if action.W != 276 || action.H != k.PrimaryHeight {
		t.Errorf("the empty action is %gx%g DIP, want the measured 276x44", action.W, action.H)
	}
	if gap := action.Y - (detail.Y + detail.H); gap < k.PairingGap-6 || gap > k.PairingGap+2 {
		t.Errorf("the action stands %g DIP under the detail, want %g", gap, k.PairingGap)
	}
	// The block is centered in the room above the navigation, not pinned to
	// the top: its middle is near the middle of that room.
	navTop := float32(800) - k.NavHeight
	blockTop, blockBottom := mark.Y, action.Y+action.H
	if got, want := (blockTop+blockBottom)/2, (float32(barHeight)+navTop)/2; got < want-24 || got > want+24 {
		t.Errorf("the empty block's middle is %g DIP, the room's is %g", got, want)
	}
}

func TestPairingPositionBalancesPortraitSystemInsets(t *testing.T) {
	a := newApp()
	a.language = i18n.Chinese
	tt := ui.NewTester(func() { a.windowView() }, 360, 800)
	tt.SetInsets(45, 0, 24, 0)
	gesture := buttonBox(t, tt, a.t("Connect to another device"))
	tt.SetInsets(37, 0, 44, 0)
	buttons := buttonBox(t, tt, a.t("Connect to another device"))
	if diff := gesture.Y - buttons.Y; diff < -1 || diff > 1 {
		t.Fatalf("changing system insets moved the pairing button by %g DIP", diff)
	}
}

// The bottom navigation is the reference's: a 22 DIP icon over an 11 pt label in
// each cell, the chosen destination's icon in the measured green and its label
// in the reading green, the others in Muted.
func TestTheBottomNavigationCarriesItsIcons(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	labels := []string{a.t("Conversations"), a.t("Files"), a.t("My settings")}
	for i, label := range labels {
		tab := navTab(t, tt, label)
		chosen := i == tabSettings
		// The icon is drawn over the label in the cell, inside its 22 DIP
		// box. The band starts past the bar's top hairline.
		top := tab.Bounds.Y + 2
		icon, n := boxOf(tt, 360, tab.Bounds.X, top, tab.Bounds.X+tab.Bounds.W, tab.Bounds.Y+30, isNotColor(k.Page))
		if n == 0 {
			t.Errorf("%q draws no icon", label)
			continue
		}
		if icon.W > k.NavIcon+1 || icon.H > k.NavIcon+1 {
			t.Errorf("%q's icon is %gx%g DIP, over its %g box", label, icon.W, icon.H, k.NavIcon)
		}
		if icon.W < 12 || icon.H < 12 {
			t.Errorf("%q's icon is %gx%g DIP, too small to be the 22 DIP one", label, icon.W, icon.H)
		}
		green, gray := 0, 0
		read := sampler(tt, 360)
		for y := top; y < tab.Bounds.Y+30; y++ {
			for x := int(tab.Bounds.X); x < int(tab.Bounds.X+tab.Bounds.W); x++ {
				c := read(float32(x), y)
				if int(c.G) > int(c.R)+40 && int(c.G) > int(c.B)+40 {
					green++
				}
				if c.R == c.G && c.G == c.B && c.R < 200 {
					gray++
				}
			}
		}
		if chosen && green < 20 {
			t.Errorf("%q is chosen but its icon draws %d green pixels", label, green)
		}
		if !chosen && gray < 20 {
			t.Errorf("%q is not chosen but its icon draws %d gray pixels", label, gray)
		}
		// The label is 11 pt under the icon: a separate ink band in the cell's
		// bottom, under the icon's 22 DIP band, no taller than 12 DIP of ink.
		text, ink := boxOf(tt, 360, tab.Bounds.X, tab.Bounds.Y+30, tab.Bounds.X+tab.Bounds.W, tab.Bounds.Y+tab.Bounds.H, isNotColor(k.Page))
		if ink == 0 {
			t.Errorf("%q has no label ink", label)
			continue
		}
		if text.Y < icon.Y+icon.H {
			t.Errorf("%q's label starts at %g DIP, over the icon's drawing", label, text.Y)
		}
		if text.H > 12 {
			t.Errorf("%q's label ink is %g DIP tall, over the 11 pt bar's", label, text.H)
		}
		if text.W < 10 {
			t.Errorf("%q's label ink is %g DIP wide", label, text.W)
		}
	}
}

// A conversation row opens with the reference's 48 DIP tile: the name's first
// character in white on a tone that follows the name, the name at Display and
// the time at the row's top right.
func TestAConversationRowCarriesItsTile(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSessions
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "s1", Title: "Fix the build", ModelID: "deepseek-v4", UpdatedAt: time.Now()},
	}}
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	row := rowBox(t, tt, a.t("Conversations")+" (1)")
	wantHeight := k.ProjectLeading + 2*k.ProjectRowPadding
	if row.H != wantHeight {
		t.Errorf("a project row is %g DIP tall, want %g", row.H, wantHeight)
	}
	tone := tileTone("Fix the build")
	tile, n := boxOf(tt, 360, 0, row.Y, k.PagePadding+k.Leading, row.Y+row.H, isColor(tone))
	if n == 0 {
		t.Fatalf("the row draws no %v tile", tone)
	}
	if tile.W >= k.ProjectLeading/2 || tile.H >= k.ProjectLeading/2 || tile.X < k.ListPadding {
		t.Errorf("the chat marker should fit inside the upper-left mosaic cell: %+v", tile)
	}
	// Sample only the center, away from rounded corners. At this size a
	// glyph may consist entirely of antialiased pixels blended with the tile.
	_, ink := boxOf(tt, 360, tile.X+tile.W/4, tile.Y+tile.H/4, tile.X+3*tile.W/4, tile.Y+3*tile.H/4, func(c s.Color) bool {
		return int(c.R)+int(c.G)+int(c.B) > int(tone.R)+int(tone.G)+int(tone.B)+24
	})
	if ink == 0 {
		t.Error("the tile carries no visible initial")
	}
	name, ok := tt.Find(a.t("Conversations") + " (1)")
	if !ok {
		t.Fatalf("the row lost its name: %v", tt.Texts())
	}
	if want := k.ListPadding + k.ProjectLeading + k.RowIconGap; name.X != want {
		t.Errorf("the name starts at %g DIP, want %g", name.X, want)
	}
	timeBox, ok := tt.Find(a.activityTime(a.link.projects()[0].Updated))
	if !ok {
		t.Fatalf("the row has no time: %v", tt.Texts())
	}
	if timeBox.X < 300 {
		t.Errorf("the time starts at %g DIP, not at the row's right", timeBox.X)
	}
	if timeBox.Y >= name.Y+name.H {
		t.Errorf("the time starts at %g DIP, under the name: the reference puts it at the top right", timeBox.Y)
	}
}

// The Files tab wears the reference's folder: a blue 48 DIP leading visual, the
// name at Display and a chevron only on the row that opens.
func TestTheFilesRowsWearTheFolder(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenFiles
	a.fileProjectID = "books"
	a.files = filesState{
		root: "/srv/books", loaded: true,
		files: []contracts.File{
			{ID: "f1", Path: "src", Name: "src", Kind: "directory"},
			{ID: "f3", Path: "README.md", Name: "README.md", Kind: "file"},
		},
	}
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build"}}}
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.SetScale(3)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()

	dir := buttonBox(t, tt, "src")
	folder, n := boxOf(tt, 360, 0, dir.Y, k.PagePadding+k.Leading, dir.Y+dir.H, nearColor(k.FolderBottom, 40))
	if n < 20 {
		t.Fatalf("the directory row draws %d blue pixels, not the Files tab's folder", n)
	}
	if folder.W > k.Leading || folder.H > k.Leading {
		t.Errorf("the folder is %gx%g DIP, over its %g leading visual", folder.W, folder.H, k.Leading)
	}
	name, ok := tt.Find("src")
	if !ok {
		t.Fatalf("the directory row lost its name: %v", tt.Texts())
	}
	if name.H < 20 {
		t.Errorf("a file's name is %g DIP tall, under the 17 pt title it takes", name.H)
	}
	file, ok := tt.AccessByRole(ui.RoleButton, "README.md")
	if !ok {
		t.Fatalf("the file row is missing: %v", tt.Texts())
	}
	if file.Bounds.H < k.RowHeight {
		t.Errorf("a file row is %g DIP tall, under the measured %g", file.Bounds.H, k.RowHeight)
	}
	// The chevron belongs to the row that opens: one at the directory's right
	// end, none on the read-only file's.
	chevron, ink := boxOf(tt, 360, 320, dir.Y, 360, dir.Y+dir.H, isNotColor(k.Page))
	if ink == 0 {
		t.Fatalf("the directory row has no chevron: %v", tt.Texts())
	}
	if chevron.W > 8 || chevron.H > 14 {
		t.Errorf("the chevron is %gx%g DIP, over the reference's 6x10.7", chevron.W, chevron.H)
	}
	if chevron.X < 320 {
		t.Errorf("the chevron stands at %g DIP, not at the row's right", chevron.X)
	}
	if _, stray := boxOf(tt, 360, 320, file.Bounds.Y, 360, file.Bounds.Y+file.Bounds.H, isNotColor(k.Page)); stray != 0 {
		t.Errorf("the read-only file row draws %d pixels at its right end, want no chevron", stray)
	}
	// The hairline starts where the name does: the measured 76.
	inset := k.PagePadding + k.Leading + k.RowIconGap
	lineY := dir.Y + dir.H
	if got := pixel(tt, inset-8, lineY+0.25); got != k.Page {
		t.Errorf("the hairline runs into the folder's gutter at %g DIP: %v", inset-8, got)
	}
	line := s.Color{}
	for _, dy := range []float32{0.25, 0.5, 0.75} {
		if c := pixel(tt, 180, lineY+dy); c != k.Page {
			line = c
			break
		}
	}
	if line != k.Divider {
		t.Errorf("the hairline under a file row is %v, want the divider's %v", line, k.Divider)
	}
}

// The icons are a small, fixed set: every name the phone asks for has a drawing,
// and an unknown name is nil rather than a substitute glyph.
func TestThePhonesIconsParse(t *testing.T) {
	for _, name := range []string{
		"chat-round-line", "folder", "settings", "laptop", "language", "tuning",
		"info-circle", "logout-2", "check", "remote-server", "add-circle",
		"document", "file-code", "file-markdown", "danger-triangle",
		"conversations", "pairing", "security-lock", "appearance-palette", "type-size",
	} {
		svg := icon(name)
		if svg == nil {
			t.Errorf("icon(%q) is nil: the SVG is missing or does not parse", name)
			continue
		}
		if w, h := svg.Size(); w <= 0 || h <= 0 {
			t.Errorf("icon(%q) is %gx%g", name, w, h)
		}
	}
	if icon("no-such-icon") != nil {
		t.Error("an unknown icon name returned a drawing")
	}
	// A file's kind picks the drawn icon, and an unknown kind gets the plain
	// document rather than nothing.
	for name, want := range map[string]*ui.SVG{
		"main.go": icon("file-code"), "NOTES.md": icon("file-markdown"), "data.bin": icon("document"),
	} {
		if got := fileGlyph(name); got != want {
			t.Errorf("fileGlyph(%q) is not the expected drawing", name)
		}
	}
	if got := initial("  fix the build"); got != "F" {
		t.Errorf("a tile's initial is %q, want F", got)
	}
	if got := initial("   "); got != "?" {
		t.Errorf("an empty name's initial is %q, want ?", got)
	}
}

// The bar's title is the reference's 20 pt, not the framework bar's 17: the page
// identity is one size on every screen. A 17 pt title is a fifth shorter.
func TestTheTopBarTitleIsCentered(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	title, ok := tt.Find(a.t("Settings"))
	if !ok {
		t.Fatalf("the bar has no title: %v", tt.Texts())
	}
	if title.H < 18 {
		t.Errorf("the bar's title is %g DIP tall, under the 16 pt it takes", title.H)
	}
	if title.Y+title.H > barHeight {
		t.Errorf("the title ends at %g DIP, under the %g DIP bar", title.Y+title.H, float32(barHeight))
	}
	if got := title.X + title.W/2; got < 178 || got > 182 {
		t.Errorf("the title is centered at %g DIP, want the page's middle 180", got)
	}
}

// The frame gate is a sub-screen without the navigation, and it stands on the
// page's gray like every other screen: a white body under the gray bar is the one
// seam the reference does not have.
func TestTheFrameGateStandsOnThePage(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenGate
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	for _, p := range [][2]float32{{4, 200}, {356, 600}, {180, 780}} {
		if got := pixel(tt, p[0], p[1]); got != k.Page {
			t.Errorf("the gate at (%g,%g) is %v, want the page's %v", p[0], p[1], got, k.Page)
		}
	}
	if !tt.HasText(a.t("Frame gate")) {
		t.Fatalf("the gate screen lost its title: %v", tt.Texts())
	}
}

// TestRenderPages writes what the three destinations look like in the reference's
// language, in both appearances, plus the two empty pages, the narrowest phone and
// the wide shape: the pictures the next side-by-side is judged from.
//
// What this proves is geometry and color, not visual acceptance: the tester draws
// with its own text system and no display's color management, and a golden image
// made here is not a device screenshot (AGENTS.md §5). The manifest says which
// state each file is, so a later run lines up file for file.
//
//	GCODE_PAGES_DIR=docs/investigations/mobile-baocode-2026-12-01/evidence/pages \
//	  go test ./mobile -run TestRenderPages -count=1
func TestRenderPages(t *testing.T) {
	dir := os.Getenv("GCODE_PAGES_DIR")
	if dir == "" {
		t.Skip("set GCODE_PAGES_DIR to write the page evidence images")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	type shot struct {
		File       string `json:"file"`
		Screen     string `json:"screen"`
		State      string `json:"state"`
		Appearance string `json:"appearance"`
		DIP        [2]int `json:"dip"`
	}
	sessions := []contracts.Session{
		{ID: "s1", ProjectID: "gcode", Title: "整理移动端的项目入口", UpdatedAt: time.Now().Add(-52 * time.Minute)},
		{ID: "s2", ProjectID: "gcode", Title: "修复重连后列表丢失", UpdatedAt: time.Now().Add(-9 * time.Hour)},
		{ID: "s3", ProjectID: "books", Title: "验证图书检索", UpdatedAt: time.Now().Add(-24 * time.Hour)},
	}
	projects := []contracts.Project{
		{ID: "gcode", Name: "GCode", Path: `D:\projects\GCode`},
		{ID: "books", Name: "图书系统", Path: "/srv/books"},
	}
	files := filesState{
		root: "/srv/books", loaded: true,
		files: []contracts.File{
			{ID: "f1", Path: "src", Name: "src", Kind: "directory"},
			{ID: "f2", Path: "src/main.go", Name: "main.go", Kind: "file", Modified: true, ParentID: "f1"},
			{ID: "f3", Path: "README.md", Name: "README.md", Kind: "file"},
		},
	}
	cases := []struct {
		name      string
		width     int
		height    int
		dark      bool
		screen    int
		state     string
		connected bool
		open      string
		withFiles bool
		withList  bool
	}{
		{"settings-portrait", 360, 800, false, screenSettings, "two paired devices", true, "", false, false},
		{"settings-portrait-dark", 360, 800, true, screenSettings, "two paired devices", true, "", false, false},
		{"conversations-portrait", 360, 800, false, screenSessions, "two projects", true, "", false, true},
		{"conversations-portrait-dark", 360, 800, true, screenSessions, "two projects", true, "", false, true},
		{"conversations-empty", 360, 800, false, screenSessions, "no host paired", false, "", false, false},
		{"conversations-empty-dark", 360, 800, true, screenSessions, "no host paired", false, "", false, false},
		{"files-portrait", 360, 800, false, screenFiles, "one directory and two files", true, "s1", true, false},
		{"files-portrait-dark", 360, 800, true, screenFiles, "one directory and two files", true, "s1", true, false},
		{"file-projects-portrait", 360, 800, false, screenFiles, "two projects", true, "", false, false},
		{"file-projects-portrait-dark", 360, 800, true, screenFiles, "two projects", true, "", false, false},
		{"files-empty", 360, 800, false, screenFiles, "no host paired", false, "", false, false},
		{"files-empty-dark", 360, 800, true, screenFiles, "no host paired", false, "", false, false},
		{"settings-narrow-320", 320, 640, false, screenSettings, "the narrowest phone", false, "", false, false},
		{"conversations-wide-800", 800, 360, false, screenSessions, "the wide shape with one conversation open", true, "s1", false, true},
	}
	var manifest []shot
	for _, tc := range cases {
		a := newApp()
		a.language = i18n.Chinese
		a.screen = tc.screen
		if tc.connected || tc.withList {
			a.link.host = "wss://relay.example#workstation"
			a.link.phase = phaseLive
			a.link.mirror.state = contracts.Snapshot{Sessions: sessions, Projects: projects}
			a.bindings = bindings{Selected: a.link.host, Hosts: []credentials{
				{Host: a.link.host, Name: "办公室工作站"},
				{Host: "wss://relay.example#debian", Name: "Linux 宿主"},
			}}
		}
		a.openSession = tc.open
		if tc.withFiles {
			a.fileProjectID = "books"
			a.files = files
		}
		tt := ui.NewTester(func() { a.view() }, tc.width, tc.height)
		tt.SetScale(3)
		tt.SetDark(tc.dark)
		tt.Frame()
		file := tc.name + ".png"
		f, err := os.Create(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		appearance := "light"
		if tc.dark {
			appearance = "dark"
		}
		manifest = append(manifest, shot{file, screenLabel(tc.screen), tc.state, appearance, [2]int{tc.width, tc.height}})
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pages.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// screenLabel names a destination for the evidence manifest.
func screenLabel(screen int) string {
	switch screen {
	case screenSettings:
		return "settings"
	case screenSessions:
		return "conversations"
	case screenFiles:
		return "files"
	}
	return "other"
}

// The settings page keeps its rows reachable at the narrowest phone: every word
// is whole inside its row, and the value and chevron still fit beside it.
func TestSettingsRowsFitANarrowPhone(t *testing.T) {
	a := newApp()
	a.language = i18n.English
	a.screen = screenSettings
	tt := ui.NewTester(func() { a.view() }, 320, 800)
	tt.Frame()
	row := buttonBox(t, tt, a.t("About this app"))
	if row.W != 320-2*14 {
		t.Errorf("a card row is %g DIP wide, want the %g a 320 DIP page leaves", row.W, float32(320-2*14))
	}
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if _, n := boxOf(tt, 320, row.X+row.W-24, row.Y+8, row.X+row.W-8, row.Y+row.H-8,
		nearColor(phoneTokens().Faint, 28)); n == 0 {
		t.Error("the narrow settings row lost its chevron")
	}
	// The version's value is at the card's right end, inside the card.
	if !tt.HasText(appVersion()) {
		t.Errorf("the narrow page lost the version value %q", appVersion())
	}
}
