package main

import (
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"gcode/internal/remote"
)

// This file is the phone's shared looks: the frame a screen hangs on (the top
// bar and the bottom navigation), the two things a settings page is made of (a
// card and a row of it), the one thing a page says when it has nothing to show
// (the empty state), the rows of the two lists, one message bubble and one step
// of work. A screen chooses which and what it says; how it is drawn comes from
// tokens (theme.go).
//
// Every one of them shows the states a finger needs to see: pressed, so a tap
// that landed answers before the screen changes, and disabled, so an action that
// cannot run right now says so instead of doing nothing. The face while pressed
// is Material's state layer and Cupertino's highlighted cell in one: a color
// from the theme, not a second drawing of the button.

// barHeight is the top bar's height. The reference's bar is 44 DIP under the
// system's status bar, with its title's ink centered in it: the status bar ends
// at 37.3 DIP and the title's ink runs 52.7…68 on the 02-settings screenshot.
const barHeight = 44

// barOptions are what the phone's top bar shows.
type barOptions struct {
	Title             string
	Leading, Trailing func()
	Center            func()
}

// phoneBar is the phone's own top bar. It is not mobile.TopBar because the
// reference's page title is 20 pt (theme.go Display) and the framework's bar
// fixes its title at 17 on Cupertino and 22 on Material: a page identity that
// changes with the platform is not the phone's one scale. Everything else is the
// framework bar's: the page's own gray under it, a 44 DIP row, a tap target at
// each end, and the title between them.
func phoneBar(k tokens, o barOptions) ui.Element {
	// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bar := ui.Column().Style(s.Width(s.Fill), s.Background(k.Page), s.NoShrink(true)).Role(ui.RoleGroup)
	bar.Children(func() {
		// TODO(mygo 1.0): .PaddingX(k.BarEdgeInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Height(barHeight), s.Align(s.Center), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall)).Children(func() {
			// TODO(mygo 1.0): .Width(k.BarSide) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Align(s.Center), s.Width(k.BarSide), s.NoShrink(true)).Children(func() {
				if o.Leading != nil {
					o.Leading()
				}
			})
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if o.Center != nil {
					o.Center()
				} else {
					// TODO(mygo 1.0): .FontSize(k.BarTitle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(o.Title).Style(s.FontSize(k.BarTitle), s.FontWeight(600), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
				}
			})
			// TODO(mygo 1.0): .Width(k.BarSide) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Align(s.Center), s.Justify(s.End), s.Width(k.BarSide), s.NoShrink(true)).Children(func() {
				if o.Trailing != nil {
					o.Trailing()
				}
			})
		})
	})
	return bar
}

func phoneBottomSheet(k tokens, open *bool, title string, content func()) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
	safeTop, _, safeBottom, _ := c.SafeArea()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, 0.33))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		panel.Label(title).Absolute().Left(0).Right(0).Bottom(safeBottom).
			Height(max(0, min(height*0.92, height-safeTop-safeBottom))).
			Background(k.Page).Radius(k.CardRadius, k.CardRadius, 0, 0)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(content)
	})
}

func projectListHeading(k tokens, title string) {
	// TODO(mygo 1.0): .PaddingX(k.ListPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(title).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ListPadding, 0, k.ListPadding), s.FontSize(k.Title), s.FontWeight(s.Bold), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
}

func barIcon(k tokens, name, label string, disabled bool, action func()) {
	barIconBase(k, name, label, disabled).OnClick(action)
}

func barIconBase(k tokens, name, label string, disabled bool) ui.Element {
	// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Radius(k.ButtonRadius)).Label(label).Disabled(disabled)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(k.Hit)
	}
	button.Children(func() {
		// TODO(mygo 1.0): .Size(k.NavIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon(name)).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Text)).AccessHidden(true)
	})
	return button
}

func barIconMenu(k tokens, name, label string, disabled bool, build func(*ui.Menu)) {
	barIconBase(k, name, label, disabled).PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		At: s.AnchorBottomEnd, Self: s.AnchorTopEnd,
		Item: func(item ui.Element) {
			// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
			item.MinHeight(k.TapTarget)
		},
	})
}

type composerActionOptions struct {
	circle, disabled bool
	action           func()
}

func composerAction(k tokens, label, glyph string, options composerActionOptions) {
	// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().
		Label(label).Disabled(options.disabled)
	button.Children(func() {
		if !options.circle {
			ink := k.Text
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			if button.Pressed() {
				ink = k.Muted
			}
			// TODO(mygo 1.0): .Size(k.ComposerIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon(glyph)).Style(s.Width(k.ComposerIcon), s.Height(k.ComposerIcon), s.TextColor(ink)).AccessHidden(true)
			return
		}
		fill := k.AccentFill
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if button.Pressed() || options.disabled {
			fill = k.Muted
		}
		// TODO(mygo 1.0): .Size(k.ComposerAction) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.ComposerAction / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(fill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		face := ui.Column().Style(s.Width(k.ComposerAction), s.Height(k.ComposerAction), s.Radius(k.ComposerAction/2), s.Background(fill), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true)
		face.Children(func() {
			size := k.ComposerIcon
			if glyph == "stop" {
				size = k.Body
			}
			// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.AccentOn) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon(glyph)).Style(s.Width(size), s.Height(size), s.TextColor(k.AccentOn))
		})
	})
	button.OnClick(options.action)
}

// composerFooterAction shares the touch feedback and geometry of composer
// footer actions. The caller supplies content, layout and behavior.
func composerFooterAction(k tokens, label string) ui.Element {
	// TODO(mygo 1.0): .Height(k.ComposerFooterHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Height(k.ComposerFooterHeight), s.Radius(k.ButtonRadius), s.Align(s.Center), s.Gap(k.GapSmall)).Label(label)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(k.Hit)
	}
	return button
}

func deviceButton(k tokens, label string, online bool, action func()) {
	// TODO(mygo 1.0): .Height(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Shrink(1), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Radius(k.ButtonRadius)).Label(label)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(k.Hit)
	}
	button.Children(func() {
		// TODO(mygo 1.0): .Gap(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Align(s.Center), s.Gap(k.GapMid)).Children(func() {
			color := k.Faint
			if online {
				color = k.Accent
			}
			// TODO(mygo 1.0): .Size(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.Background(color), s.NoShrink(true))
			// TODO(mygo 1.0): .FontSize(k.BarTitle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(label).Style(s.FontSize(k.BarTitle), s.FontWeight(600), s.MaxLines(1), s.MinWidth(0), s.Shrink(1))
			// TODO(mygo 1.0): .Size(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon("alt-arrow-down")).Style(s.Width(k.Label), s.Height(k.Label), s.TextColor(k.Muted), s.NoShrink(true))
		})
	})
	button.OnClick(action)
}

func projectSearch(k tokens, label string, value *string) {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
	input := ui.Local(c.Root(), "mobile-project-search", func() ui.Handle { return ui.Handle{} })
	centerHint := *value == "" && !input.Focused()
	// TODO(mygo 1.0): .PaddingX(k.ListPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ListPadding, 0, k.ListPadding)).Children(func() {
		// TODO(mygo 1.0): .Height(k.SearchHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.CardRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingX(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		field := ui.TextInputBase(value).Key("input").Style(s.Grow(1), s.Basis(0), s.Height(k.SearchHeight), s.Radius(k.CardRadius), s.Background(k.Card), s.Padding(0, k.GapMid, 0, k.GapMid), s.FontSize(k.Body)).Label(label).Bind(input)
		if centerHint {
			span := ui.Span{Text: label, Style: s.Of(s.FontSize(k.Body), s.TextColor(k.Muted))}
			field.Draw(func(p *ui.Painter, r ui.Rect) {
				// TODO(mygo 1.0): MeasureText is gone: lay the text out with ui.ShapeText (p.ShapeText in a Draw), or its spans with ui.ShapeRichText, and read its Width and Height
				width, height := p.MeasureText(0, span)
				x := r.X + (r.W-width-k.Body-k.GapSmall)/2
				p.Icon(icon("magnifer"), ui.Rect{X: x, Y: r.Y + (r.H-k.Body)/2, W: k.Body, H: k.Body}, k.Muted)
				p.RichText(x+k.Body+k.GapSmall, r.Y+(r.H-height)/2, 0, span)
			})
		}
	})
}

// card is a group of settings rows: the reference's white face standing on the
// page's gray, one corner for every card (theme.go CardRadius). The caller gives
// it the window's edge (CardMargin, the page's own padding); a card fills what
// it is given and never sets its own width.
func card(k tokens, rows func()) ui.Element {
	// TODO(mygo 1.0): .Background(k.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.CardRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	face := ui.Column().Style(s.Width(s.Fill), s.Background(k.Card), s.Radius(k.CardRadius))
	face.Children(rows)
	return face
}

// cardDivider is the hairline between two rows of a card. It starts CardPadX
// inside the card, where the row's icon starts and where the reference's line
// starts (measured x 32 on a 360 DIP screen whose card begins at 16), and it
// runs to the card's edge.
func cardDivider(k tokens) ui.Element {
	// TODO(mygo 1.0): .Height(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(k.Divider) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(k.CardPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Box().Style(s.Height(k.Hairline), s.Background(k.Divider), s.Margin(0, 0, 0, k.CardPadX))
}

// cardRowOptions are what one row of a card shows.
type cardRowOptions struct {
	// Glyph is the row's line icon at the left. A row without one leaves the
	// column empty rather than shifting its label: the reference's language
	// choices line up with the rows above them.
	Glyph *ui.SVG
	// Label is the row's own word, and Value what it currently says. A value
	// is a reading, never an instruction: it stands at the row's right in
	// Muted, as the reference's "跟随系统" does.
	Label, Value   string
	Subtitle       string
	Status, Result statusIndicator
	// Chevron marks a row that opens something. A row that acts in place
	// (disconnect) has none: the chevron is a promise about what a tap does.
	Chevron bool
	// Chosen marks the row as the chosen one of a set, with a green check
	// where a value would stand.
	Chosen bool
	// Radio makes a row that chooses one of a set read as a radio button
	// rather than as a button: assistive technology then says which one is
	// chosen, not just that the row can be pressed.
	Radio    bool
	Disabled bool
	OnClick  func()
}

// cardRow is one row of a settings card: a line icon, the label at Title, the
// value at Title in Muted and a Faint chevron, 52 DIP tall (the measured row),
// the icon CardPadX from the card's edge. The whole row is the tap target of a
// row that acts, so a thumb never has to find a word inside it.
func cardRow(k tokens, o cardRowOptions) ui.Element {
	color := k.Text
	if o.Disabled {
		color = k.Muted
	}
	height := k.RowHeight
	if o.Subtitle != "" {
		height = k.RowTallHeight
	}
	// TODO(mygo 1.0): .MinHeight(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.CardPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.RowIconGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(height), s.Align(s.Center), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Gap(k.RowIconGap))
	if o.OnClick != nil {
		role := ui.RoleButton
		if o.Radio {
			role = ui.RoleRadio
		}
		row.Role(role).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label)).Checked(o.Radio && o.Chosen)
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if row.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(k.Hit)
		}
	} else if o.Status.label != "" || o.Result.label != "" {
		row.Role(ui.RoleStatus).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label))
	}
	row.Disabled(o.Disabled)
	row.Children(func() {
		// TODO(mygo 1.0): .Width(k.RowIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(k.RowIcon), s.NoShrink(true)).Children(func() {
			if o.Glyph != nil {
				// TODO(mygo 1.0): .Size(k.RowIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(o.Glyph).Style(s.Width(k.RowIcon), s.Height(k.RowIcon), s.TextColor(color))
			}
		})
		// TODO(mygo 1.0): .Gap(k.RowGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.CardText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(o.Label).Style(s.FontSize(k.CardText), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			if o.Subtitle != "" {
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(o.Subtitle).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			}
		})
		if o.Value != "" {
			// TODO(mygo 1.0): .FontSize(k.CardText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(o.Value).Style(s.FontSize(k.CardText), s.TextColor(k.Muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0), s.TextAlign(s.End))
		}
		statusGlyph(k, o.Status)
		statusGlyph(k, o.Result)
		if o.Chosen {
			// TODO(mygo 1.0): .Size(k.RowIcon * 5 / 6) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon("check")).Style(s.Width(k.RowIcon*5/6), s.Height(k.RowIcon*5/6), s.TextColor(k.AccentInk))
		}
		if o.Chevron {
			// The chevron is drawn, not said: six DIP wide and eleven tall
			// on the reference, which a 17 pt › lands on.
			// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text("›").Style(s.FontSize(k.Title), s.TextColor(k.Faint), s.NoShrink(true)).AccessHidden(true)
		}
	})
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if o.OnClick != nil && !o.Disabled && row.Clicked() {
		o.OnClick()
	}
	return row
}

// cardNote is a paragraph inside a card: what a field means, or what the link is
// doing right now. It is not a row: a sentence that wraps does not fit 52 DIP,
// and squeezing it would cut the one thing it says.
func cardNote(k tokens, text string, tone s.Color) ui.Element {
	// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(text).Style(s.FontSize(k.Body), s.TextColor(tone), s.Padding(k.GapSmall, k.CardPadX, k.GapMid, k.CardPadX))
}

func cardSwitch(k tokens, glyph, label string, enabled bool, changed func(bool)) {
	// TODO(mygo 1.0): .MinHeight(k.RowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.CardPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.RowIconGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Align(s.Center), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Gap(k.RowIconGap)).Children(func() {
		// TODO(mygo 1.0): .Size(k.RowIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon(glyph)).Style(s.Width(k.RowIcon), s.Height(k.RowIcon), s.TextColor(k.Text)).AccessHidden(true)
		// TODO(mygo 1.0): .FontSize(k.CardText) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(k.CardText), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		// TODO(mygo 1.0): ui.SwitchBase takes a signal in 1.0, not a pointer: keep enabled in a *ui.Signal and pass it
		// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.SwitchBase(&enabled).Style(s.Width(k.TapTarget), s.Height(k.TapTarget)).Label(label).
			OnClick(func() { changed(enabled) }).Draw(func(p *ui.Painter, bounds ui.Rect) {
			height := k.RowIcon
			track := ui.Rect{X: bounds.X, Y: bounds.Y + (bounds.H-height)/2, W: bounds.W, H: height}
			face, knobX := k.Border, track.X+k.GapSmall/2
			if enabled {
				face = k.Accent
				knobX = track.X + track.W - height + k.GapSmall/2
			}
			p.Fill(track, face, height/2)
			diameter := height - k.GapSmall
			p.Fill(ui.Rect{X: knobX, Y: track.Y + k.GapSmall/2, W: diameter, H: diameter}, k.Card, diameter/2)
		})
	})
}

// cardField is one labelled input inside a card. ui.Field names the input for
// assistive technology and puts the label above it; the description under it is
// the short guidance the field needs (the address's shape, when a code is
// needed).
func cardField(k tokens, label, description string, value *string, placeholder string) ui.Element {
	// TODO(mygo 1.0): .Padding(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Field(label, func() {
		ui.TextInput(value).Placeholder(placeholder).Style(s.Width(s.Fill))
	}).Description(description).Style(s.Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX))
}

func cardPassword(k tokens, label string, value *string) ui.Element {
	// TODO(mygo 1.0): .Padding(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Field(label, func() {
		ui.TextInput(value).Password(true).Style(s.Width(s.Fill))
	}).Style(s.Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX))
}

// barEntryOptions are what a top bar entry shows.
type barEntryOptions struct {
	Label    string
	Disabled bool
	OnClick  func()
}

// barEntry is one of the words at the ends of a top bar ("New", "Back",
// "Disconnect"): the accent color on its label, and a face while it is pressed.
// A plain Text with OnClick takes the tap and shows nothing when it does, so a
// person cannot tell a missed tap from a slow screen — and its box is the height
// of the text, well under the 44 DIP a thumb is said to find.
func barEntry(k tokens, o barEntryOptions) ui.Element {
	// TODO(mygo 1.0): .Height(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.BarPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	entry := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Padding(0, k.BarPadX, 0, k.BarPadX), s.Radius(k.ButtonRadius)).Label(o.Label)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if entry.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		entry.Background(k.Hit)
	}
	entry.Children(func() {
		// An entry is a green word at 13 pt, so it takes the ink rather than
		// the fill's green: the fill's is 2.4:1 on a light page (theme.go).
		color := k.AccentInk
		if o.Disabled {
			color = k.Muted
		}
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(color))
	})
	entry.Disabled(o.Disabled)
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if !o.Disabled && entry.Clicked() && o.OnClick != nil {
		o.OnClick()
	}
	return entry
}

// actionOptions are what an action button shows.
type actionOptions struct {
	Label string
	// Glyph is the button's own icon, left of its label. The reference's
	// primary action carries one (the QR code of "配对新电脑").
	Glyph *ui.SVG
	// Primary is the one action of the screen (Send, Connect): the accent
	// fill. The others sit on the control surface.
	Primary  bool
	Disabled bool
	OnClick  func()
}

// actionButton is the phone's inline button: a 44 DIP tap target, the radius of
// the phone's controls, and a face for the rest and the pressed state. It is for
// a control inside a row (Send, Stop), not for the page's one action: that is
// primaryRow, which is the reference's measured 48 DIP button.
func actionButton(k tokens, o actionOptions) ui.Element {
	face, hit, label := k.Surface, k.Hit, k.Text
	if o.Primary {
		face, hit, label = k.AccentFill, k.AccentFillHit, k.AccentOn
	}
	// TODO(mygo 1.0): .Height(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.ButtonPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Padding(0, k.ButtonPadX, 0, k.ButtonPadX), s.Radius(k.ButtonRadius), s.Gap(k.GapSmall))
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	button.Background(face).TextColor(label)
	if !o.Primary {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		button.Border(1, k.Border)
	}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(hit)
	}
	button.Children(func() {
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(label))
	})
	button.Disabled(o.Disabled)
	// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
	if !o.Disabled && button.Clicked() && o.OnClick != nil {
		o.OnClick()
	}
	return button
}

// primaryRow is the page's one action at the reference's measure: a green button
// 48 DIP tall, its own corner (PrimaryRadius, the measured 8), its width the page
// less PrimaryInset on each side. Call it inside the page's 16 DIP padding or
// inside a card that already stands 16 from the page: the row adds the remaining
// 32, so the button stands 48 from the page's edge on a 360 DIP phone.
//
// The first pass drew this as a pill (radius half the height). The reference's
// corner trace says 8: a rounded rectangle, tighter than its cards' 12.
func primaryRow(k tokens, o actionOptions) ui.Element {
	// TODO(mygo 1.0): .PaddingX(k.PrimaryInset - k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(0, k.PrimaryInset-k.PagePadding, 0, k.PrimaryInset-k.PagePadding))
	row.Children(func() {
		// TODO(mygo 1.0): .Height(k.PrimaryHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.PrimaryRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.AccentFill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingX(k.ButtonPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button := ui.ButtonBase().Style(s.Grow(1), s.Height(k.PrimaryHeight), s.Radius(k.PrimaryRadius), s.Background(k.AccentFill), s.Padding(0, k.ButtonPadX, 0, k.ButtonPadX)).Label(o.Label)
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if button.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			button.Background(k.AccentFillHit)
		}
		button.Children(func() {
			// TODO(mygo 1.0): .Gap(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(k.GapMid)).Children(func() {
				if o.Glyph != nil {
					// TODO(mygo 1.0): .Size(k.PrimaryIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.AccentOn) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(o.Glyph).Style(s.Width(k.PrimaryIcon), s.Height(k.PrimaryIcon), s.TextColor(k.AccentOn))
				}
				// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.AccentOn) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(o.Label).Style(s.FontSize(k.Label), s.FontWeight(600), s.TextColor(k.AccentOn))
			})
		})
		button.Disabled(o.Disabled)
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if !o.Disabled && button.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
	})
	return row
}

// emptyOptions are what a page says instead of its content.
type emptyOptions struct {
	// Glyph is the white mark's own glyph: a computer when no host is known,
	// a folder for an empty directory, the danger triangle for a failure.
	Glyph   *ui.SVG
	Pairing bool
	// Heading names the empty state, Detail explains what to do next, and
	// Note reports a separate page notice.
	Heading, Detail, Note string
	// Action is the page's one action, or nil when there is nothing to do
	// from here.
	Action *actionOptions
}

// emptyState centers an illustration and its action in the area above navigation.
func emptyState(k tokens, o emptyOptions) ui.Element {
	c := ui.Current()
	gap := k.Section
	padTop, padBottom := k.PagePadding, k.PagePadding
	if o.Pairing {
		gap = k.PairingGap
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, height := c.Size()
		// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
		top, _, bottom, _ := c.SafeArea()
		if height > width && bottom < keyboardInset {
			// Balance the portrait layout when the system bars have different
			// heights. Controls still fit inside the native safe area.
			padTop += max(0, bottom-top)
			padBottom += max(0, top-bottom)
		}
	}
	// TODO(mygo 1.0): .Padding(padTop) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	wrap := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(padTop, k.PagePadding, padBottom, k.PagePadding), s.Gap(gap))
	wrap.Children(func() {
		// TODO(mygo 1.0): .Width(k.EmptyMark) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Height(k.EmptyMark) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.EmptyRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		mark := ui.Column().Style(s.Width(k.EmptyMark), s.Height(k.EmptyMark), s.NoShrink(true), s.Radius(k.EmptyRadius), s.Background(k.Muted), s.Align(s.Center), s.Justify(s.Center))
		mark.Children(func() {
			if o.Pairing {
				pairingMark(k)
			} else if o.Glyph != nil {
				// TODO(mygo 1.0): .Size(k.EmptyGlyph) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(o.Glyph).Style(s.Width(k.EmptyGlyph), s.Height(k.EmptyGlyph), s.TextColor(k.Card))
			}
		})
		// TODO(mygo 1.0): .Gap(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Align(s.Center), s.MaxWidth(300), s.Gap(k.GapMid)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(o.Heading).Style(s.FontSize(k.Label), s.TextColor(k.Muted), s.TextAlign(s.Center))
			if o.Detail != "" {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(o.Detail).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.TextAlign(s.Center))
			}
			if o.Note != "" {
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(o.Note).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.TextAlign(s.Center))
			}
		})
		if o.Action != nil {
			primaryRow(k, *o.Action)
		}
	})
	return wrap
}

func pairingMark(k tokens) {
	// TODO(mygo 1.0): .Size(k.EmptyGlyph) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Width(k.EmptyGlyph), s.Height(k.EmptyGlyph)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		unit := r.W / 8
		x, y := r.X, r.Y+unit
		for _, part := range [][4]float32{
			{2, 0, 4, 1}, {1, 1, 1, 1}, {6, 1, 1, 1},
			{0, 2, 1, 3}, {7, 2, 1, 3}, {2, 3, 1, 1}, {5, 3, 1, 1},
			{1, 5, 6, 1},
		} {
			p.Fill(ui.Rect{X: x + part[0]*unit, Y: y + part[1]*unit, W: part[2] * unit, H: part[3] * unit}, k.Card, 0)
		}
	})
}

// feedbackSlot reserves space for the indicator in both states.
func feedbackSlot(k tokens, notice string) {
	// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	slot := ui.Row().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.NoShrink(true))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(slot, "feedback-open", func() bool { return false })
	if notice == "" {
		*open = false
		return
	}
	slot.Children(func() {
		// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		button := ui.ButtonBase().Key("feedback-details").Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Label(notice).HasPopup(ui.PopupDialog)
		button.Children(func() {
			// TODO(mygo 1.0): .Size(k.NavIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon("danger-triangle")).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Danger)).AccessHidden(true)
		})
		button.OnClick(func() { *open = !*open })
		ui.PopoverBase(button, open, func(panel ui.Element) {
			// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
			panel.AttachTo(button, s.AnchorBottomEnd, s.AnchorTopEnd).
				Width(k.TapTarget * 5).Background(k.Card).Radius(k.CardRadius).Padding(k.GapMid)
			// TODO(mygo 1.0): .MaxHeight(k.TapTarget * 4) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.MaxHeight(k.TapTarget*4), s.Width(s.Fill)).Children(func() {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(notice).Style(s.Width(s.Fill), s.FontSize(k.Body), s.TextColor(k.Text))
			})
		})
	})
}

func homeDeviceStrip(k tokens, all, online, offline string, devices []pairedDevice, selected string, choose func(string)) {
	// TODO(mygo 1.0): .Height(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(k.TapTarget), s.NoShrink(true)).Children(func() {
		// TODO(mygo 1.0): .PaddingX(k.ListPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Padding(0, k.ListPadding, 0, k.ListPadding), s.Gap(k.GapSmall)).Children(func() {
			// TODO(mygo 1.0): homeDeviceChip no longer takes a context: give the key to the element it makes with .Key
			homeDeviceChip(k, all, all, selected == "", false, false, func() { choose("") })
			for _, device := range devices {
				name := joinReading(device.Name, device.Qualifier)
				live := device.Phase == phaseLive
				status := offline
				if live {
					status = online
				}
				// TODO(mygo 1.0): homeDeviceChip no longer takes a context: give the key to the element it makes with .Key
				homeDeviceChip(k, name, joinReading(name, status), selected == device.ID, true, live, func() { choose(device.ID) })
			}
		})
	})
}

func homeDeviceChip(k tokens, name, label string, selected, presence, live bool, choose func()) {
	// TODO(mygo 1.0): .Height(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .PaddingX(k.BarPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	chip := ui.ButtonBase().Style(s.Height(k.TapTarget), s.NoShrink(true), s.Padding(0, k.BarPadX, 0, k.BarPadX), s.Radius(k.ButtonRadius), s.Gap(k.GapSmall), s.Align(s.Center)).Label(label).Checked(selected)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if selected || chip.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		chip.Background(k.Hit)
	}
	chip.Children(func() {
		if presence {
			// TODO(mygo 1.0): .Size(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Radius(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			dot := ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.NoShrink(true)).AccessHidden(true)
			if live {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				dot.Background(k.AccentInk)
			} else {
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .BorderWidth is an attribute now: put s.BorderWidth(…) in the element's Style, given a signal or a function of the state
				dot.BorderWidth(2 * k.Hairline).BorderColor(k.Muted)
			}
		}
		// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(name).Style(s.FontSize(k.Body), s.NoWrap(true))
	})
	chip.OnClick(choose)
}

// rowOptions are what a conversation row shows.
type rowOptions struct {
	Title, Subtitle              string
	Tag, Status                  string
	StatusReading, UnreadReading string
	Online, Unread               bool
	Tiles                        []string
	Project                      bool
	// Time is how long ago the conversation moved, at the row's top right
	// where the reference puts the last activity. It stays on one line: a
	// duration that wraps would take the title's room.
	Time string
	// Separator draws the hairline under it: every row but the last of a list.
	Separator bool
	// Selected marks the conversation the transcript pane is showing. In the
	// wide layout the list never goes away, so the row is the only thing that
	// says which conversation the right-hand pane belongs to.
	Selected bool
	OnClick  func()
}

// conversationRow is one conversation in the list: a colored tile with the
// conversation's first character, its name at Display over its model and the
// time it last moved, and a hairline under it that starts where the name does.
//
// The tile is one face per conversation, not the reference's mosaic of a
// project's conversations: the host lists conversations, and a mosaic would
// claim a grouping it never sent. Its tone comes from the name (theme.go), so a
// row keeps its color across refreshes without the host sending one.
//
// The name stops at two lines. Without that cap a long name wraps the subtitle
// onto a second line too, so two rows that say the same kind of thing stand at
// different heights and the list reads as ragged
// (docs/investigations/mobile-visual-2026-12-01/before.md).
func conversationRow(k tokens, o rowOptions) ui.Element {
	if o.Project {
		k.PagePadding = k.ListPadding
		k.Leading = k.ProjectLeading
		k.RowPadY = k.ProjectRowPadding
		k.Title = k.ProjectTitle
		k.Label = k.Body
	}
	label := joinReading(o.Title, o.Tag, o.StatusReading)
	if o.Unread {
		label = joinReading(label, o.UnreadReading)
	}
	if o.Subtitle != "" {
		// Screen readers read the row as one: its two lines are one thing.
		label += ", " + o.Subtitle
	}
	if o.Time != "" {
		label += ", " + o.Time
	}
	block := ui.Column().Style(s.Width(s.Fill))
	block.Children(func() {
		// TODO(mygo 1.0): .MinHeight(k.Leading + 2*k.RowPadY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingY(k.RowPadY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.RowIconGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.Leading+2*k.RowPadY), s.Align(s.Center), s.Padding(k.RowPadY, k.PagePadding, k.RowPadY, k.PagePadding), s.Gap(k.RowIconGap)).
			Role(ui.RoleButton).Label(label)
		if o.Selected {
			// The open conversation sits on the card's face, the same
			// neutral a selected row has everywhere else; the press goes a
			// step deeper, so a finger on the open row still answers.
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(k.Surface).Checked(true)
		}
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if row.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(k.Hit)
		}
		row.Children(func() {
			conversationTile(k, o.Title, o.Tiles, o.Project)
			// TODO(mygo 1.0): .Gap(k.RowGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(k.GapSmall)).Children(func() {
					lines := 2
					if o.Project {
						lines = 1
					}
					conversationStatusGlyph(k, o)
					// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
						// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(o.Title).Style(s.FontSize(k.Title), s.MaxLines(lines), s.MinWidth(0), s.Shrink(1))
						if o.Tag != "" {
							// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .MaxWidth(k.ListWidth / 4) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .PaddingX(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Radius(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Background(k.Hit) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(o.Tag).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(1), s.MaxWidth(k.ListWidth/4), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Radius(k.GapSmall), s.Background(k.Hit))
						}
					})
					if o.Time != "" {
						// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(o.Time).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoWrap(true))
					}
				})
				if o.Subtitle != "" {
					// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(o.Subtitle).Style(s.FontSize(k.Label), s.TextColor(k.Muted), s.MaxLines(1))
				}
			})
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			// The line starts where the name does: the page's edge plus the
			// leading visual and its gap, the measured 76 on a 360 DIP phone.
			inset := k.PagePadding + k.Leading + k.RowIconGap
			// TODO(mygo 1.0): .Height(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(k.Divider) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Margin(inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Height(k.Hairline), s.Background(k.Divider), s.Margin(0, 0, 0, inset))
		}
	})
	return block
}

func conversationStatusGlyph(k tokens, o rowOptions) {
	switch o.Status {
	case "Running", "Stopping…":
		if o.Online {
			// TODO(mygo 1.0): .Size(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Spinner().Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
		}
	case "Awaiting input":
		// TODO(mygo 1.0): .Size(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon("chat-round-line")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
	case "Failed":
		// TODO(mygo 1.0): .Size(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon("danger-triangle")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.Danger), s.NoShrink(true)).AccessHidden(true)
	case "Completed":
		// TODO(mygo 1.0): .Size(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon("check")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
	}
	if o.Unread {
		// TODO(mygo 1.0): .Size(k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.AccentInk) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.Background(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
	}
}

// initial is the character a conversation's tile carries: the first letter of
// its name, upper-cased where the script has case, and a question mark for a
// name that is only space. The tile is decorative; the row names it in words.
func conversationTile(k tokens, title string, names []string, project bool) {
	// TODO(mygo 1.0): .Size(k.Leading) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.CardRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	tile := ui.Column().Style(s.Width(k.Leading), s.Height(k.Leading), s.NoShrink(true), s.Radius(k.CardRadius), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true)
	if !project || len(names) == 0 {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		tile.Background(tileTone(title)).Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Display) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.TileOn) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(initial(title)).Style(s.FontSize(k.Display), s.FontWeight(s.Bold), s.TextColor(k.TileOn))
		})
		return
	}
	columns := 3
	if len(names) <= 4 {
		columns = 2
	}
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	tile.Background(k.Hit).Padding(k.ProjectTileInset).Gap(k.ProjectTileGap).
		AlignItems(s.Start).Justify(s.Start).Children(func() {
		side := (k.Leading - 2*k.ProjectTileInset - float32(columns-1)*k.ProjectTileGap) / float32(columns)
		for start := 0; start < len(names); start += columns {
			// TODO(mygo 1.0): .Gap(k.ProjectTileGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Gap(k.ProjectTileGap)).Children(func() {
				for _, name := range names[start:min(start+columns, len(names))] {
					// TODO(mygo 1.0): .Size(side) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Radius(k.GapSmall / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .Background(tileTone(name)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Column().Style(s.Width(side), s.Height(side), s.Radius(k.GapSmall/2), s.Background(tileTone(name)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						// TODO(mygo 1.0): .FontSize(k.Caption * 0.8) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(k.TileOn) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(initial(name)).Style(s.FontSize(k.Caption*0.8), s.TextColor(k.TileOn))
					})
				}
			})
		}
	})
}

func initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "?"
}

func messageBubble(k tokens, body string) ui.Element {
	line := ui.Row().Style(s.Width(s.Fill), s.Justify(s.End))
	var bubble ui.Element
	line.Children(func() {
		// TODO(mygo 1.0): .MaxWidthPercent(k.BubbleWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .MaxWidth(k.BubbleMax) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Background(k.BubbleMine) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(k.BubbleRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Padding(k.BubblePad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		bubble = ui.Column().Style(s.MaxWidth(k.BubbleMax), s.Background(k.BubbleMine), s.BorderWidth(k.Hairline), s.BorderColor(k.Divider), s.Radius(k.BubbleRadius), s.Padding(k.BubblePad))
		bubble.Children(func() {
			// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(body).Style(s.FontSize(k.Label), s.TextColor(k.Text))
		})
	})
	return bubble
}

var immediateTranscriptReveal = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

func assistantMessage(k tokens, body string, streaming bool, openPreview, openFile func(string), loadImage func(string) (ui.ImageSource, error)) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): .MaxWidth(k.TranscriptMeasure) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	section := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(k.TranscriptMeasure))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	look := ui.Local(section, "markdown-theme", func() markdown.Theme { return markdown.Theme{} })
	options := ui.Local(section, "markdown-options", func() markdown.Options {
		return markdown.Options{Theme: look, Reveal: &immediateTranscriptReveal, ShareSelection: true}
	})
	options.LoadImage = loadImage
	options.CodeLink = func(code string) (string, bool) {
		_, ok := hostFileLink(code)
		return code, ok
	}
	options.OnLink = func(dest string) {
		if path, ok := hostFileLink(dest); ok {
			openFile(path)
			return
		}
		switch {
		case strings.HasPrefix(dest, "#"):
			options.Anchor = dest
			options.AnchorVersion++
		case remote.IsLoopbackPreviewLink(dest):
			openPreview(dest)
		case ui.SafeToOpen(dest) && !strings.ContainsAny(dest, "\\\x00"):
			c.OpenURL(dest)
		}
	}
	*look = markdown.Theme{
		FontSize: k.Label, LineHeight: k.TranscriptLineHeight,
		Text: k.Text, Muted: k.Muted, Link: k.AccentInk, Strong: k.Text,
		CodeBlockBackground: k.Surface, CodeBlockBorder: k.Divider, Rule: k.Divider,
	}
	var rendered ui.Element
	section.Children(func() {
		if streaming {
			rendered = markdown.Stream(body, options).FillWidth()
		} else {
			rendered = markdown.View(body, options).FillWidth()
		}
	})
	return rendered
}

func messageCopyMenu(k tokens, body ui.Element, accessible, label string, open *bool, copyMessage func()) {
	body.Role(ui.RoleGroup).Label(accessible).Description(label).Focusable().HasPopup(ui.PopupMenu)
	// TODO(mygo 1.0): LongPressed() is gone: use .OnLongPress(func() { … })
	if body.LongPressed() {
		*open = true
	}
	menu := ui.ContextMenuBase(body, open)
	menu.Popup(func(panel ui.Element) {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		panel.Background(k.Card).Radius(k.CardRadius).Padding(k.GapSmall)
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .PaddingX is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		entry := menu.Item().Height(k.TapTarget).PaddingX(k.GapMid).
			Radius(k.ButtonRadius).AlignItems(s.Center).Gap(k.GapMid).Label(label)
		entry.Children(func() {
			// TODO(mygo 1.0): .Size(k.MessageActionIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Icon(icon("copy")).Style(s.Width(k.MessageActionIcon), s.Height(k.MessageActionIcon), s.TextColor(k.Text)).AccessHidden(true)
			// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(label).Style(s.FontSize(k.Label), s.TextColor(k.Text))
		})
		if entry.Clicked() {
			copyMessage()
		}
	})
}

func messageCopyFeedback(k tokens, label string, failed, mine bool) {
	color, justify := k.AccentInk, s.Start
	if failed {
		color = k.Danger
	}
	if mine {
		justify = s.End
	}
	ui.Row().Style(s.Width(s.Fill), s.Justify(justify)).Children(func() {
		// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(k.Caption), s.TextColor(color))
	})
}

func replyFooterIcon(k tokens, glyph, label string, action func()) {
	// TODO(mygo 1.0): .Size(k.TapTarget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Radius(k.ButtonRadius), s.Align(s.Center), s.Justify(s.Center)).Label(label)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if button.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(k.Hit)
	}
	button.Children(func() {
		// TODO(mygo 1.0): .Size(k.MessageActionIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon(glyph)).Style(s.Width(k.MessageActionIcon), s.Height(k.MessageActionIcon), s.TextColor(k.Muted)).AccessHidden(true)
	})
	button.OnClick(action)
}

func replyDuration(k tokens, label, reading string) {
	// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
		// TODO(mygo 1.0): .Size(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Icon(icon("clock-circle")).Style(s.Width(k.Caption), s.Height(k.Caption), s.TextColor(k.Muted)).AccessHidden(true)
		replyReading(k, reading).Label(label)
	})
}

func replyReading(k tokens, reading string) ui.Element {
	// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(reading).Style(s.FontSize(k.Caption), s.FontFeatures("tnum"), s.TextColor(k.Muted), s.NoWrap(true), s.NoShrink(true))
}

func replySourceText(k tokens, source string) {
	// TODO(mygo 1.0): .Padding(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding)).Selectable().Children(func() {
		// TODO(mygo 1.0): .FontSize(k.Label) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(k.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(source).Style(s.Width(s.Fill), s.FontSize(k.Label), s.TextColor(k.Text))
	})
}

// navItem is one destination of the phone's bottom navigation. Key is the
// destination's identity, not its label: the label is in the interface's
// language and changes under the reader's finger, while the element has to stay
// the same element across that change. Glyph is the destination's line icon, 22
// DIP over the label, as the reference's bar draws its four.
type navItem struct {
	Key   string
	Label string
	Glyph *ui.SVG
}

// keyboardInset is the window's bottom inset from which the system's keyboard is
// up rather than its own bar. The framework's bottom bar judges it the same way
// (mobile/bars.go, keyboardAtLeast).
const keyboardInset = 120

// bottomNav is the phone's three destinations across the bottom of the window:
// one tap target each, the chosen one with a green icon and a green ink label,
// marked as chosen for assistive technology.
//
// It keeps the two obligations a bar at the bottom of a phone has
// (mobile.BottomBar): it stands above the system's own bar through the window's
// bottom inset, and it gives the keyboard the room instead of sitting under it.
// It is made to shrink so the screen above it keeps the rest of the height.
//
// The reference draws the chosen icon in #07C160, its fill green, and the chosen
// word in the same green. The word takes AccentInk here because 11 pt of #07C160
// on the page is 2.4:1; the icon keeps the measured green because it is a shape
// rather than a word (theme.go). Both stay green, so the choice reads as one.
func bottomNav(k tokens, items []navItem, selected int, onSelect func(int)) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
	_, _, bottom, _ := c.SafeArea()
	// TODO(mygo 1.0): .Background(k.Page) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(bottom) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(-bottom) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderWidth(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .BorderColor(k.Divider) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	bar := ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(k.Page), s.Padding(0, 0, bottom, 0), s.Margin(0, 0, -bottom, 0), s.BorderColor(k.Divider), s.BorderWidth(k.Hairline, 0, 0, 0)).Role(ui.RoleTabList)
	if bottom >= keyboardInset {
		return bar.Hidden(true)
	}
	bar.Children(func() {
		for i, item := range items {
			i, item := i, item
			on := i == selected
			color, glyph := k.Muted, k.Muted
			if on {
				color, glyph = k.AccentInk, k.Accent
			}
			// TODO(mygo 1.0): .Height(k.NavHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			tab := ui.Column().Key("nav:"+item.Key).Style(s.Grow(1), s.Basis(0), s.Height(k.NavHeight), s.Align(s.Center), s.Justify(s.Center), s.Gap(k.GapSmall)).
				Focusable().FocusRing(true).Role(ui.RoleTab).Label(item.Label).AccessSelected(on).
				OnClick(func() {
					if !on && onSelect != nil {
						onSelect(i)
					}
				})
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			if tab.Pressed() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				tab.Background(k.Hit)
			}
			tab.Children(func() {
				if item.Glyph != nil {
					// TODO(mygo 1.0): .Size(k.NavIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(glyph) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Icon(item.Glyph).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(glyph))
				}
				// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(item.Label).Style(s.Width(s.Fill), s.FontSize(k.Caption), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"), s.TextAlign(s.Center))
			})
		}
	})
	return bar
}

// fileRowOptions are what one entry of a working directory shows.
type fileRowOptions struct {
	// Name is the entry's own name, not its path: at 360 DIP a path takes the
	// whole line, and the name is what a person recognises.
	Name     string
	Subtitle string
	// Directory marks a folder, which the tab opens and which wears the
	// Files tab's blue. A file is not opened in this version, so its row
	// carries no tap.
	Directory bool
	Project   bool
	// Note is the already translated remark at the row's end, as "changed".
	// Empty shows none. The protocol carries no modification time, so this is
	// as much as the host can say about a file's state.
	Note      string
	Separator bool
	Disabled  bool
	OnClick   func()
}

// fileRow is one entry of the conversation's working directory under the Files
// tab: a 48 DIP leading visual (the reference's folder, or the file's own kind),
// the name at Display, the note at its end and a chevron for a folder that
// opens. It wears the conversation row's measure — the same 16 at the edge, the
// same 12 to the name, the same hairline starting at the name — so the phone's
// two lists read as one list.
func fileRow(k tokens, o fileRowOptions) ui.Element {
	rowPadY := k.GapMid
	if o.Project {
		k.PagePadding = k.ListPadding
		k.Leading = k.ProjectLeading
		k.Title = k.ProjectTitle
		rowPadY = k.ProjectRowPadding
	}
	name := o.Name
	block := ui.Column().Style(s.Width(s.Fill))
	block.Children(func() {
		// TODO(mygo 1.0): .MinHeight(k.RowHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingY(rowPadY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PaddingX(k.PagePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.RowIconGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Align(s.Center), s.Padding(rowPadY, k.PagePadding, rowPadY, k.PagePadding), s.Gap(k.RowIconGap))
		if o.OnClick != nil {
			row.Role(ui.RoleButton).Label(name).Disabled(o.Disabled)
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			if row.Pressed() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				row.Background(k.Hit)
			}
		} else {
			row.Role(ui.RoleText).Label(name)
		}
		if o.Project && o.Subtitle != "" {
			row.Description(o.Subtitle)
		}
		row.Children(func() {
			glyph, color := fileGlyph(o.Name), k.Muted
			// TODO(mygo 1.0): .Width(k.Leading) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Width(k.Leading), s.NoShrink(true)).Children(func() {
				if o.Directory {
					fileFolder(k, o.Project)
					return
				}
				// TODO(mygo 1.0): .Size(k.Leading) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(glyph).Style(s.Width(k.Leading), s.Height(k.Leading), s.TextColor(color))
			})
			// TODO(mygo 1.0): .Gap(k.RowGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(name).Style(s.FontSize(k.Title), s.MaxLines(1))
				if o.Subtitle != "" {
					// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					subtitle := ui.Text(o.Subtitle).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MaxLines(1))
					if o.Project {
						// Keep the distinguishing directory and its nearest
						// parents when the complete host path does not fit.
						// TODO(mygo 1.0): .SingleLine is an attribute now: put s.SingleLine(true) in the element's Style, given a signal or a function of the state
						subtitle.SingleLine().TruncateStart()
					}
				}
			})
			if o.Note != "" {
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(o.Note).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoWrap(true))
			}
			if o.Directory {
				// TODO(mygo 1.0): .FontSize(k.Title) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text("›").Style(s.FontSize(k.Title), s.TextColor(k.Faint), s.NoShrink(true)).AccessHidden(true)
			}
		})
		// TODO(mygo 1.0): Clicked() is gone: run the code in .OnClick(func() { … })
		if row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			inset := k.PagePadding + k.Leading + k.RowIconGap
			// TODO(mygo 1.0): .Height(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(k.Divider) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Margin(inset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Height(k.Hairline), s.Background(k.Divider), s.Margin(0, 0, 0, inset))
		}
	})
	return block
}

func fileFolder(k tokens, project bool) {
	// TODO(mygo 1.0): .Size(k.Leading) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Width(k.Leading), s.Height(k.Leading)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		unit := r.W / 48
		x, y := r.X+4*unit, r.Y+9*unit
		w, h := unit, unit
		if project {
			// The shorter project tile needs a fuller folder silhouette
			// without expanding its box or moving the start of the text.
			x, y = r.X+3.5*unit, r.Y+6.5*unit
			w, h = 1.045*unit, 1.2*unit
		}
		var back ui.Path
		back.MoveTo(x+3*w, y).LineTo(x+14*w, y).
			LineTo(x+20*w, y+5*h).LineTo(x+33*w, y+5*h).
			QuadTo(x+36*w, y+5*h, x+36*w, y+8*h).
			LineTo(x+36*w, y+22*h).LineTo(x, y+22*h).
			LineTo(x, y+3*h).QuadTo(x, y, x+3*w, y).Close()
		p.FillPath(&back, k.FolderTab)
		p.FillGradient(ui.Rect{X: x, Y: y + 7*h, W: 36 * w, H: 18 * h}, ui.LinearGradient{
			From: k.FolderTop, To: k.FolderBottom, Angle: 180,
		}, 2*unit)
	})
}

// fileGlyph is the icon a file wears: its kind's own when the name says one, and
// a plain document otherwise. A folder never comes here; it has the tab's blue.
func fileGlyph(name string) *ui.SVG {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown":
		return icon("file-markdown")
	case ".go", ".rs", ".py", ".js", ".ts", ".tsx", ".jsx", ".c", ".h", ".cc", ".cpp",
		".java", ".rb", ".sh", ".ps1", ".sql", ".json", ".yaml", ".yml", ".toml", ".css", ".html":
		return icon("file-code")
	}
	return icon("document")
}

// stepOptions are what one step of work shows on the phone.
type stepOptions struct {
	// Label is the action word, already translated; it is empty for a command
	// whose own description is the line.
	Label string
	// Detail is the object the step touched: a file name, a command, a
	// summary. It stays on one line and the whole value goes in Accessible.
	Detail string
	// DetailSuffix follows the detail on the same line, even when it truncates.
	DetailSuffix string
	// Meta is the optional status or result detail beneath the title.
	Meta string
	// Failed paints the line in the danger ink.
	Failed bool
	// Body is what the row unfolds into. Empty means the row has nothing to
	// show and takes no tap.
	Body string
	// Accessible is the whole row as one sentence, including what the short
	// line left out.
	Accessible  string
	Rail        stepRail
	Glyph       *ui.SVG
	ResultGlyph *ui.SVG
	Motion      stepMotion
}

type stepRail int

const (
	stepStandalone stepRail = iota
	stepRailContinues
	stepRailEnds
)

// How much of a body a shut-then-opened row shows: about eight caption lines,
// which is a screenful of command output without pushing the conversation off
// the glass. The rest scrolls inside the panel.
const (
	stepBodyLines  = 8
	stepBodyHeight = 132
)

// stepRow is one step of work: a line that says what happened, a second line
// that says how it ended, and a body that stays shut until the row is tapped.
//
// The phone uses the same row for the steps inside an activity group and for
// standalone items such as a question or an error.
func stepRow(k tokens, o stepOptions) ui.Element {
	root := ui.Column().Style(s.Width(s.Fill))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(root, "open", func() bool { return false })
	color := k.Text
	if o.Failed {
		color = k.Danger
	}
	root.Children(func() {
		parts := ui.CollapsibleBase(open)
		height, padding := k.TapTarget, k.RowPadY
		if o.Rail != stepStandalone {
			height, padding = k.ActivityRowHeight, k.ActivityRowPad
		}
		// TODO(mygo 1.0): .PaddingY is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
		trigger := parts.Trigger.FillWidth().MinHeight(height).AlignItems(s.Center).
			PaddingY(padding).Label(o.Accessible)
		if trigger.Pressed() {
			trigger.Background(k.Hit)
		}
		if o.Rail != stepStandalone {
			base := k.ConversationPage
			if trigger.Pressed() {
				base = k.Hit
			}
			ink := base.Mix(k.Text, 0.12)
			trigger.Draw(func(p *ui.Painter, r ui.Rect) {
				paintStepBranch(p, r, k, ink, o.Rail == stepRailContinues)
			})
		}
		trigger.Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if o.Rail != stepStandalone || o.Motion != stepMotionNone || o.Glyph != nil {
				glyphColor := k.Muted
				if o.Failed {
					glyphColor = color
				}
				// TODO(mygo 1.0): .Width(k.ActivityIconInset + k.ActivityIcon + k.GapMid) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .PaddingStart(k.ActivityIconInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PaddingStart(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Width(k.ActivityIconInset+k.ActivityIcon+k.GapMid), s.NoShrink(true), s.PaddingStart(k.ActivityIconInset), s.Align(s.Center)).AccessHidden(true).Children(func() {
					// TODO(mygo 1.0): stepGlyph no longer takes a context: give the key to the element it makes with .Key
					stepGlyph(k, o, glyphColor)
				})
			}
			// TODO(mygo 1.0): .Gap(k.RowGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Width(s.Fill), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
					if o.Label != "" {
						// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(color), s.NoShrink(true))
					}
					if o.Detail != "" {
						// One line: the object is what a person recognises, and
						// a wrapped command pushes every later row down.
						// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						detail := ui.Text(o.Detail).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MaxLines(1))
						if o.DetailSuffix == "" {
							// TODO(mygo 1.0): .Basis is an attribute now: put s.Basis(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
							detail.Grow(1).Basis(0)
						} else {
							// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
							// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
							detail.MinWidth(0).Shrink(1)
						}
					}
					if o.DetailSuffix != "" {
						// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(o.DetailSuffix).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true))
					}
				})
				if o.Meta != "" {
					// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(o.Meta).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(2))
				}
			})
			if o.ResultGlyph != nil {
				// TODO(mygo 1.0): .Size(k.ActivityIcon) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Icon(o.ResultGlyph).Style(s.Width(k.ActivityIcon), s.Height(k.ActivityIcon), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
			}
			if o.Body != "" {
				arrow := "›"
				if *open {
					arrow = "⌄"
				}
				// TODO(mygo 1.0): .FontSize(k.Body) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(k.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(arrow).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true))
			}
		})
		if o.Body == "" {
			return
		}
		parts.Panel(func() {
			frame := ui.Column().Style(s.Width(s.Fill))
			if o.Rail != stepStandalone {
				// TODO(mygo 1.0): .PaddingStart is an attribute now: put s.PaddingStart(…) in the element's Style, given a signal or a function of the state
				frame.PaddingStart(k.ActivityIconInset + k.ActivityIcon + k.GapMid)
			}
			if o.Rail == stepRailContinues {
				frame.Draw(func(p *ui.Painter, r ui.Rect) {
					x := r.X + k.ActivityTrunk
					var stem ui.Path
					stem.MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
					p.StrokePath(&stem, 1, k.ConversationPage.Mix(k.Text, 0.12))
				})
			}
			frame.Children(func() {
				// TODO(mygo 1.0): .Background(k.Surface) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Radius(k.ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Border(k.Hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Padding(k.BubblePad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Background(k.Surface), s.Radius(k.ButtonRadius), s.BorderWidth(k.Hairline), s.BorderColor(k.Divider), s.Padding(k.BubblePad)).Children(func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(stepBodyHeight)).Children(func() {
						// TODO(mygo 1.0): .FontSize(k.Caption) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(o.Body).Style(s.FontSize(k.Caption), s.TextColor(color)).Selectable()
					})
				})
			})
		})
	})
	return root
}

func paintStepBranch(p *ui.Painter, r ui.Rect, k tokens, ink s.Color, continues bool) {
	x := r.X + k.ActivityTrunk
	y := r.Y + r.H/2
	var rail ui.Path
	if continues {
		rail.MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
		rail.MoveTo(x, y-k.ActivityBend)
	} else {
		rail.MoveTo(x, r.Y).LineTo(x, y-k.ActivityBend)
	}
	rail.QuadTo(x, y, x+k.ActivityBend, y).LineTo(r.X+k.ActivityIconInset-k.GapSmall, y)
	p.StrokePath(&rail, 1, ink)
}
