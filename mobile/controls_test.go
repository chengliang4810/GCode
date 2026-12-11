package main

import (
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
func at(tt *ui.Tester, width int, x, y float32) s.Color {
	img := tt.Image()
	scale := float32(img.Bounds().Dx()) / float32(width)
	c := img.RGBAAt(int(x*scale), int(y*scale))
	return s.RGB(c.R, c.G, c.B)
}

func TestEmptyStateInstructionsHaveReadableContrast(t *testing.T) {
	const detail = "Connect a device to see your conversations."
	for name, theme := range appearances() {
		t.Run(name, func(t *testing.T) {
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			k := phoneTokens()
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Page)).Children(func() {
					emptyState(k, emptyOptions{Heading: "No devices", Detail: detail})
				})
			}, 360, 400)
			tt.SetScale(3)
			tt.Frame()
			bounds, ok := tt.Find(detail)
			if !ok || bounds.W <= 0 || bounds.H <= 0 {
				t.Fatalf("empty-state instructions are missing: %+v", bounds)
			}
			img := tt.Image()
			contrast := 0.0
			for y := int(bounds.Y * 3); y < int((bounds.Y+bounds.H)*3); y++ {
				for x := int(bounds.X * 3); x < int((bounds.X+bounds.W)*3); x++ {
					p := img.RGBAAt(x, y)
					contrast = max(contrast, contrastRatio(s.RGB(p.R, p.G, p.B), k.Page))
				}
			}
			if contrast < 4.5 {
				t.Fatalf("visible instruction ink has %.2f:1 contrast with the page", contrast)
			}
		})
	}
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

func homeNewMenuBox(t *testing.T, tt *ui.Tester, a *app) ui.Rect {
	t.Helper()
	info, ok := tt.AccessByRole(ui.RoleMenuButton, a.t("New"))
	if !ok {
		t.Fatalf("missing home creation menu: %v", tt.Texts())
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
		tt := ui.NewTester(func() {
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			actionButton(phoneTokens(), actionOptions{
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

func TestComposerFooterActionShowsPressAndRunsOnce(t *testing.T) {
	for name, theme := range map[string]*ui.Theme{"light": ui.LightTheme(), "dark": ui.DarkTheme()} {
		t.Run(name, func(t *testing.T) {
			clicks := 0
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(theme)
				// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
				k := phoneTokens()
				// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(k.Page)).Children(func() {
					// TODO(mygo 1.0): composerFooterAction no longer takes a context: give the key to the element it makes with .Key
					composerFooterAction(k, "Context usage").Style(s.Width(160)).
						OnClick(func() { clicks++ })
				})
			}, 240, 100)
			tt.Frame()
			box := buttonBox(t, tt, "Context usage")
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			if box.H != phoneTokens().ComposerFooterHeight {
				// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
				t.Fatalf("footer height = %g, want %g", box.H, phoneTokens().ComposerFooterHeight)
			}
			x, y := box.X+box.W/2, box.Y+box.H/2
			rest := at(tt, 240, x, y)
			tt.Press(x, y)
			tt.Frame()
			if held := at(tt, 240, x, y); held == rest {
				t.Fatalf("footer action has no pressed feedback: %v", held)
			}
			tt.Release(x, y)
			tt.Frame()
			if clicks != 1 || at(tt, 240, x, y) != rest {
				t.Fatalf("clicks = %d; pressed feedback did not return to rest", clicks)
			}
		})
	}
}

func TestADisabledButtonSaysSoAndDoesNothing(t *testing.T) {
	clicks, off := 0, true
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		actionButton(phoneTokens(), actionOptions{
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
func towards(a, b s.Color) int {
	return abs(int(a.R)-int(b.R)) + abs(int(a.G)-int(b.G)) + abs(int(a.B)-int(b.B))
}

// The words at the ends of a top bar are buttons: a thumb has to find them, so
// their box is a tap target even when the word inside it is short.
func TestATopBarEntryTakesAThumb(t *testing.T) {
	a := newApp()
	a.link.phase = phaseLive
	a.link.host = "wss://example.test#workstation"
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.Frame()
	for _, box := range []ui.Rect{homeNewMenuBox(t, tt, a), buttonBox(t, tt, a.t("Search conversations"))} {
		if box.H < 44 {
			t.Errorf("%v is under the 44 DIP tap target", box)
		}
	}
}

func TestHomeTopBarHasNoDeviceSelectorAtNarrowWidths(t *testing.T) {
	for _, language := range []string{i18n.Chinese, i18n.English} {
		a := newApp()
		a.language = language
		a.link.phase = phaseLive
		a.link.host = "wss://example.test#workstation"
		a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
		a.screen = screenSessions
		tt := ui.NewTester(func() { a.view() }, 320, 640)
		tt.Frame()
		homeNewMenuBox(t, tt, a)
		if _, found := tt.AccessByRole(ui.RoleButton, "workstation"); found {
			t.Errorf("%s: unexpected top bar device selector", language)
		}
	}
}

// The composer's send entry follows the field: nothing to send is nothing to
// press, and the first character makes it a button again.
func TestComposerStaysAboveKeyboard(t *testing.T) {
	a, _, _ := wideTranscript(t)
	a.conversationNavigation(a.openSession).draftSignal().Set("Hello")
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	const keyboardHeight = 264
	tt.SetInsets(38, 0, keyboardHeight, 0)
	input, ok := tt.AccessByRole(ui.RoleTextField, a.t("Message the host"))
	if !ok {
		t.Fatal("composer input is missing")
	}
	send := buttonBox(t, tt, a.t("Send"))
	for _, box := range []ui.Rect{input.Bounds, send} {
		if box.H == 0 || box.Y+box.H > 800-keyboardHeight {
			t.Fatalf("composer control lies behind the keyboard: %+v", box)
		}
	}
}

func TestPhoneSheetKeepsItsActionAboveKeyboard(t *testing.T) {
	open := true
	tt := ui.NewTester(func() {
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		k := phoneTokens()
		phoneBottomSheet(k, &open, "Edit model", func() {
			ui.ScrollView().Style(s.Grow(1), s.Basis(0)).Children(func() {
				ui.Box().Style(s.Height(1000))
			})
			primaryRow(k, actionOptions{Label: "Save", Primary: true, OnClick: func() { open = false }})
		})
	}, 360, 800)
	const keyboardTop = 470
	tt.SetInsets(38, 0, 800-keyboardTop, 0)
	save := buttonBox(t, tt, "Save")
	if save.H == 0 || save.Y+save.H > keyboardTop {
		t.Fatalf("sheet action lies behind the keyboard: %+v", save)
	}
	if err := tt.Click("Save"); err != nil || open {
		t.Fatalf("sheet action did not close the form: %v", err)
	}
}

func TestSendFollowsTheDraft(t *testing.T) {
	a, _, _ := wideTranscript(t)
	tt := build(t, a)
	if _, ok := tt.AccessByRole(ui.RoleButton, a.t("Send")); ok {
		t.Fatal("send is visible with an empty field")
	}
	input, ok := tt.AccessByRole(ui.RoleTextField, a.t("Message the host"))
	if !ok {
		t.Fatal("composer input is missing")
	}
	tt.ClickAt(input.Bounds.X+input.Bounds.W/2, input.Bounds.Y+input.Bounds.H/2)
	tt.Type("hi")
	tt.Frame()
	info, ok := tt.AccessByRole(ui.RoleButton, a.t("Send"))
	if !ok {
		t.Fatalf("the send entry is gone: %v", tt.Texts())
	}
	if info.Disabled {
		t.Fatalf("send is still disabled with %q typed", a.conversationNavigation(a.openSession).draftSignal().Peek())
	}
	if active, _ := tt.TextInputActive(); !active {
		t.Fatal("the field lost focus when the send glyph appeared")
	}
}

// The list separates its rows with a hairline that starts where the name does
// — the page's 16 plus the 48 DIP leading tile and its 12 DIP gap, the measured
// 76 — and stops before the last row: a line under it would promise another row.
func TestTheListSeparatesItsRowsWithAnInsetHairline(t *testing.T) {
	a := newApp()
	a.projectID = unassignedProjectID
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "s1", Title: "Fix the build", ModelID: "m", UpdatedAt: time.Now()},
		{ID: "s2", Title: "New conversation", ModelID: "m", UpdatedAt: time.Now().Add(-time.Hour)},
	}}
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
	tt.SetScale(3)
	tt.Frame()

	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	nameInset := k.PagePadding + k.Leading + k.RowIconGap
	first := rowBox(t, tt, "Fix the build")
	second := rowBox(t, tt, "New conversation")
	page := at(tt, 360, 4, first.Y-4)
	line, gutter := s.Color{}, s.Color{}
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
	a.projectID = unassignedProjectID
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{{ID: "s1", Title: "Fix the build", UpdatedAt: time.Now()}}}
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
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
	a.projectID = unassignedProjectID
	a.link.mirror.state = contracts.Snapshot{Sessions: []contracts.Session{
		{ID: "s1", Title: short, ModelID: "m", UpdatedAt: time.Now()},
		{ID: "s2", Title: long, ModelID: "m", UpdatedAt: time.Now()},
	}}
	a.screen = screenSessions
	tt := ui.NewTester(func() { a.view() }, 360, 800)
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
	tt := ui.NewTester(func() { a.view() }, 1000, 800)
	tt.Frame()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	paneLeft := k.ListWidth

	one, ok := tt.Find(short)
	if !ok {
		t.Fatalf("the short message is missing: %v", tt.Texts())
	}
	box, ok := tt.Find(long)
	if !ok {
		t.Fatalf("the long message is missing: %v", tt.Texts())
	}
	if got := box.W; got > k.TranscriptMeasure+1 {
		t.Fatalf("a reply is %g DIP wide, over its measure of %g", got, k.TranscriptMeasure)
	}
	if box.X < paneLeft+k.TranscriptInset {
		t.Fatalf("a message starts at %g DIP, left of the conversation pane %g", box.X, paneLeft)
	}
	if box.H <= 1.5*one.H {
		t.Fatalf("the long message takes %g DIP, the same as one line: it was cut, not wrapped", box.H)
	}
	if box.X+box.W > paneLeft+k.TranscriptInset+k.TranscriptMeasure+1 {
		t.Fatalf("a message ends at %g DIP, past its measure in the pane", box.X+box.W)
	}
}

func TestOnlyTheSentMessageHasABubble(t *testing.T) {
	a, short, long := wideTranscript(t)
	tt := ui.NewTester(func() { a.view() }, 360, 800)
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
		// Sample beside each body, outside the text.
		onMine := at(tt, 360, mine.X-6, mine.Y+mine.H/2)
		onTheirs := at(tt, 360, theirs.X-6, theirs.Y+theirs.H/2)
		page := at(tt, 360, 2, 2)
		theme := ui.LightTheme()
		if dark {
			theme = ui.DarkTheme()
		}
		// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
		if want := phoneTokens().BubbleMine; onMine != want {
			t.Errorf("dark=%v: the reader's bubble is %v, want %v", dark, onMine, want)
		}
		if onTheirs != page {
			t.Errorf("dark=%v: the host's reply is on %v, want the page's %v", dark, onTheirs, page)
		}
		if onMine == page {
			t.Errorf("dark=%v: a bubble is drawn as the page itself", dark)
		}
	}
}
