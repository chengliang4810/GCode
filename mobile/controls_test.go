package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// The three base looks of the phone — a button, a row of a list and a message —
// have to show what a finger does and what it cannot do. A headless tester draws
// the real widgets, so these tests read its pixels and its bounds: a state that
// is only in the model is a state nobody sees.

// at samples the tester's last frame at a point in DIPs. The image is in device
// pixels, the boxes are in DIPs.
func at(tt *ui.Tester, width int, x, y float32) ui.Color {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / float32(width)
	c := img.RGBAAt(int(x*scale), int(y*scale))
	return ui.RGB(c.R, c.G, c.B)
}

// buttonBox is the box of the button named name, as assistive technology sees
// it.
func buttonBox(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleButton, name)
	if !ok {
		t.Fatalf("no button named %q: %v", name, tt.Texts())
	}
	return info.Bounds
}

// rowBox is the box of the row a conversation is listed as, found by the name
// it starts with: its whole name carries a model and a time that a test has no
// business restating.
func rowBox(t *testing.T, tt *ui.Tester, prefix string) ui.Rect {
	t.Helper()
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && strings.HasPrefix(info.Name, prefix) {
			return info.Bounds
		}
	}
	t.Fatalf("no row named %q: %v", prefix, tt.Texts())
	return ui.Rect{}
}

func TestAnActionButtonShowsItsPressAndGivesItBack(t *testing.T) {
	for _, primary := range []bool{true, false} {
		tt := ui.NewTester(func(c *ui.Context) {
			actionButton(c, phoneTokens(c.Theme()), actionOptions{
				Label: "Go", Primary: primary, OnClick: func() {},
			})
		}, 240, 120)
		tt.Frame()
		box := buttonBox(t, tt, "Go")
		if box.H < 44 {
			t.Fatalf("primary=%v: the button is %g DIP tall, under the 44 a thumb finds", primary, box.H)
		}
		// Inside the face, at the left padding: not under the label.
		x, y := box.X+6, box.Y+box.H/2
		rest := at(tt, 240, x, y)
		tt.Press(x, y)
		tt.Frame()
		held := at(tt, 240, x, y)
		if held == rest {
			t.Fatalf("primary=%v: the button looks the same while it is held: %v", primary, held)
		}
		tt.Release(x, y)
		tt.Frame()
		if back := at(tt, 240, x, y); back != rest {
			t.Fatalf("primary=%v: the button stayed pressed after the finger lifted: %v, was %v", primary, back, rest)
		}
	}
}

func TestADisabledButtonSaysSoAndDoesNothing(t *testing.T) {
	clicks, off := 0, true
	tt := ui.NewTester(func(c *ui.Context) {
		actionButton(c, phoneTokens(c.Theme()), actionOptions{
			Label: "Go", Primary: true, Disabled: off, OnClick: func() { clicks++ },
		})
	}, 240, 120)
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleButton, "Go")
	if !ok {
		t.Fatalf("no button named %q: %v", "Go", tt.Texts())
	}
	if !info.Disabled {
		t.Fatal("a button that cannot act does not say so to assistive technology")
	}
	box := info.Bounds
	dim := at(tt, 240, box.X+6, box.Y+box.H/2)
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	tt.Frame()
	if clicks != 0 {
		t.Fatalf("a disabled button ran its action %d times", clicks)
	}

	off = false
	tt.Frame()
	live := at(tt, 240, box.X+6, box.Y+box.H/2)
	if dim == live {
		t.Fatalf("a disabled button is drawn exactly as a live one: %v", dim)
	}
	// Disabled is the same face at half opacity: nearer the page it sits on.
	page := at(tt, 240, 2, 2)
	if towards(live, page) <= towards(dim, page) {
		t.Fatalf("the disabled face %v is not nearer the page %v than the live one %v", dim, page, live)
	}
	tt.ClickAt(box.X+box.W/2, box.Y+box.H/2)
	tt.Frame()
	if clicks != 1 {
		t.Fatalf("a live button ran its action %d times, want once", clicks)
	}
}

// towards is how close two colors are, channel by channel.
func towards(a, b ui.Color) int {
	return abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
}

// The words at the ends of a top bar are buttons: a thumb has to find them, so
// their box is a tap target even when the word inside it is short.
func TestATopBarEntryTakesAThumb(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 800)
	tt.Frame()
	for _, name := range []string{a.t("New"), a.t("Disconnect")} {
		box := buttonBox(t, tt, name)
		if box.H < 44 {
			t.Errorf("%q is %g DIP tall, under the 44 a thumb finds", name, box.H)
		}
	}
}

// A narrow phone is where a bar's two ends can eat its title: at 320 DIP the
// entries are still whole words, and the title still has a place between them.
func TestTheTopBarKeepsItsTitleAtNarrowWidths(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		a := newApp()
		a.language = language
		a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
		a.screen = screenSessions
		tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 320, 640)
		tt.Frame()
		title, ok := tt.Find(a.t("Conversations"))
		if !ok {
			t.Fatalf("%s: the bar lost its title: %v", language, tt.Texts())
		}
		for _, name := range []string{a.t("New"), a.t("Disconnect")} {
			box := buttonBox(t, tt, name)
			if title.X < box.X+box.W && box.X < title.X+title.W {
				t.Errorf("%s: %q covers the title: entry %v, title %v", language, name, box, title)
			}
		}
	}
}

// The composer's send entry follows the field: nothing to send is nothing to
// press, and the first character makes it a button again.
func TestSendFollowsTheDraft(t *testing.T) {
	a, _, _ := wideTranscript(t)
	tt := build(t, a)
	send, ok := tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !ok {
		t.Fatalf("the composer has no send entry: %v", tt.Texts())
	}
	if !send.Disabled {
		t.Fatal("send with an empty field is not disabled")
	}
	// The field fills the row to the left of the send entry.
	tt.ClickAt(send.Bounds.X/2, send.Bounds.Y+send.Bounds.H/2)
	tt.Type("hi")
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !ok {
		t.Fatalf("the send entry is gone: %v", tt.Texts())
	}
	if info.Disabled {
		t.Fatalf("send is still disabled with %q typed", a.draft)
	}
}

// The list separates its rows with a hairline that starts where the name does
// — the page's 16 plus the 48 DIP leading tile and its 12 DIP gap, the measured
// 76 — and stops before the last row: a line under it would promise another row.
func TestTheListSeparatesItsRowsWithAnInsetHairline(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "s1", Title: "Fix the build", ModelID: "m", UpdatedAt: time.Now()},
		{ID: "s2", Title: "New conversation", ModelID: "m", UpdatedAt: time.Now().Add(-time.Hour)},
	}}
	a.screen = screenSessions
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 800)
	tt.SetScale(3)
	tt.Frame()

	k := phoneTokens(ui.LightTheme())
	nameInset := k.PagePadding + k.Leading + k.RowIconGap
	first := rowBox(t, tt, "Fix the build")
	second := rowBox(t, tt, "New conversation")
	page := at(tt, 360, 4, first.Y-4)
	line, gutter := ui.Color{}, ui.Color{}
	for _, dy := range []float32{0.1, 0.25, 0.4} {
		y := first.Y + first.H + dy
		line = at(tt, 360, nameInset+24, y)
		gutter = at(tt, 360, nameInset-8, y)
		if line != page {
			break
		}
	}
	if line == page {
		t.Fatal("there is no line between the two rows")
	}
	if gutter != page {
		t.Fatalf("the hairline runs into the leading tile's gutter: %v at %g DIP, the page is %v", gutter, nameInset-8, page)
	}
	if towards(line, page) < 6 {
		t.Fatalf("the hairline %v is too close to the page %v to be seen", line, page)
	}
	if below := at(tt, 360, nameInset+24, second.Y+second.H+2); below != page {
		t.Fatalf("the list draws a line under its last row: %v", below)
	}
}

// A row answers the finger that lands on it, as the buttons do: without a face
// for the press, a tap that has not opened anything yet looks like a screen
// that stopped answering.
func TestARowShowsItsPress(t *testing.T) {
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 800)
	tt.Frame()
	row := rowBox(t, tt, "Fix the build")
	// The row's own left padding, clear of the title.
	x, y := row.X+6, row.Y+row.H/2
	rest := at(tt, 360, x, y)
	tt.Press(x, y)
	tt.Frame()
	if held := at(tt, 360, x, y); held == rest {
		t.Fatalf("the row looks the same while it is held: %v", held)
	}
	// Taken away rather than lifted: a tap would open the conversation and
	// the row would be gone from under the next sample.
	tt.CancelPress()
	tt.Frame()
	if back := at(tt, 360, x, y); back != rest {
		t.Fatalf("the row stayed pressed after the press was taken away: %v, was %v", back, rest)
	}
}

// A long name stops at two lines and its subtitle at one, so every row of the
// list is the same shape however long the conversation's name is.
func TestTheRowsNameStopsAtTwoLines(t *testing.T) {
	short := "Fix the build"
	long := strings.TrimSpace(strings.Repeat("conversation about the relay ", 6))
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "s1", Title: short, ModelID: "m", UpdatedAt: time.Now()},
		{ID: "s2", Title: long, ModelID: "m", UpdatedAt: time.Now()},
	}}
	a.screen = screenSessions
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 800)
	tt.Frame()

	one, ok := tt.Find(short)
	if !ok {
		t.Fatalf("the short name is missing: %v", tt.Texts())
	}
	box, ok := tt.Find(long)
	if !ok {
		t.Fatalf("the long name is missing: %v", tt.Texts())
	}
	if box.H > 2.2*one.H {
		t.Fatalf("the long name takes %g DIP, a %.1f-line name: the cap is not applied", box.H, box.H/one.H)
	}
	if box.H <= one.H {
		t.Fatalf("the long name takes %g DIP, the same as a short one: it was cut instead of wrapped", box.H)
	}
	// The subtitle under it keeps its own line: it is read with the name, and
	// a second line of it would push the next row down.
	for _, text := range tt.Texts() {
		if !strings.HasPrefix(text, "m, ") {
			continue
		}
		if r, ok := tt.Find(text); ok && r.H > 1.2*one.H {
			t.Fatalf("a subtitle takes %g DIP, more than one line: %q", r.H, text)
		}
	}
}

// wideTranscript is one conversation with a short message and a long one, the
// shape a phone shows when a host pastes a log.
func wideTranscript(t *testing.T) (*app, string, string) {
	t.Helper()
	short, long := "list the books", strings.TrimSpace(strings.Repeat("The relay forwards encrypted bytes and cannot read your conversations. ", 4))
	a := newApp()
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}},
		Messages: map[string][]contracts.Message{"s1": {
			{ID: "m1", SessionID: "s1", Role: "user", Blocks: []contracts.Block{{ID: "b1", Kind: "text", Text: short}}},
			{ID: "m2", SessionID: "s1", Role: "assistant", Blocks: []contracts.Block{{ID: "b2", Kind: "text", Text: long}}},
		}},
	}
	a.screen = screenTranscript
	a.openSession = "s1"
	return a, short, long
}

// On a wide window a message stops at its measure instead of running the width
// of the glass: 2100 px a line is not a paragraph a person can read. The wide
// shape puts the conversation in the right-hand pane, so the measure starts at
// the pane's own left edge, not at the window's.
func TestAMessageStopsAtItsMeasure(t *testing.T) {
	a, short, long := wideTranscript(t)
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 1000, 800)
	tt.Frame()
	k := phoneTokens(ui.LightTheme())
	paneLeft := k.ListWidth

	one, ok := tt.Find(short)
	if !ok {
		t.Fatalf("the short message is missing: %v", tt.Texts())
	}
	box, ok := tt.Find(long)
	if !ok {
		t.Fatalf("the long message is missing: %v", tt.Texts())
	}
	if got, want := box.W, k.BubbleMax-2*k.BubblePad; got > want+1 {
		t.Fatalf("a message is %g DIP wide, over its measure of %g", got, want)
	}
	if box.X < paneLeft+k.PagePadding {
		t.Fatalf("a message starts at %g DIP, left of the conversation pane %g", box.X, paneLeft)
	}
	if box.H <= 1.5*one.H {
		t.Fatalf("the long message takes %g DIP, the same as one line: it was cut, not wrapped", box.H)
	}
	// The bubble holds the text: its own box ends where the measure does,
	// counted from the pane it sits in.
	if box.X+box.W > paneLeft+k.PagePadding+k.BubbleMax {
		t.Fatalf("a message ends at %g DIP, past its measure in the pane", box.X+box.W)
	}
}

// The reader's messages sit on the green's tint and the host's on the card:
// who said what reads before the author line does.
func TestTheReadersMessageSitsOnTheAccentsTint(t *testing.T) {
	a, short, long := wideTranscript(t)
	tt := ui.NewTester(func(c *ui.Context) { a.view(c) }, 360, 800)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Frame()
		mine, ok := tt.Find(short)
		if !ok {
			t.Fatalf("the reader's message is missing: %v", tt.Texts())
		}
		theirs, ok := tt.Find(long)
		if !ok {
			t.Fatalf("the host's message is missing: %v", tt.Texts())
		}
		// Inside each bubble's own padding, beside its text.
		onMine := at(tt, 360, mine.X-6, mine.Y+mine.H/2)
		onTheirs := at(tt, 360, theirs.X-6, theirs.Y+theirs.H/2)
		if onMine == onTheirs {
			t.Fatalf("dark=%v: both sides of the conversation sit on %v", dark, onMine)
		}
		if onMine.G <= onMine.R || onMine.G <= onMine.B {
			t.Errorf("dark=%v: the reader's bubble %v does not carry the accent's green", dark, onMine)
		}
		if abs(int(onTheirs.B)-int(onTheirs.R)) > 3 {
			t.Errorf("dark=%v: the host's bubble %v is not the neutral card", dark, onTheirs)
		}
		if onMine == onTheirs || onMine == at(tt, 360, 2, 2) {
			t.Errorf("dark=%v: a bubble is drawn as the page itself", dark)
		}
	}
}
