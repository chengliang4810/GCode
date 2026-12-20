package main

import (
	"gcode/internal/contracts"
	"path/filepath"
	"strings"
	"time"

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
	bar := ui.Column().Style(s.Width(s.Fill), s.Background(k.Page), s.NoShrink(true)).Role(ui.RoleGroup)
	bar.Children(func() {
		ui.Row().Style(s.Height(barHeight), s.Align(s.Center), s.Padding(0, k.BarEdgeInset, 0, k.BarEdgeInset), s.Gap(k.GapSmall)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Width(k.BarSide), s.NoShrink(true)).Children(func() {
				if o.Leading != nil {
					o.Leading()
				}
			})
			ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if o.Center != nil {
					o.Center()
				} else {
					ui.Text(o.Title).Style(s.FontSize(k.BarTitle), s.FontWeight(600), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
				}
			})
			ui.Row().Style(s.Align(s.Center), s.Justify(s.End), s.Width(k.BarSide), s.NoShrink(true)).Children(func() {
				if o.Trailing != nil {
					o.Trailing()
				}
			})
		})
	})
	return bar
}

func sheetOpen(open *ui.Signal[bool]) bool {
	return open != nil && open.Get()
}

func phoneBottomSheet(k tokens, open *ui.Signal[bool], title string, content func()) {
	c := ui.Current()
	viewport, safeArea := c.Size(), c.SafeArea()
	ui.DialogBase(open, func(backdrop, panel ui.Element) {
		backdrop.Style(s.Background(s.RGBA(0, 0, 0, 0.33)))
		panel.Label(title).Style(
			s.Position(s.Absolute), s.Left(0), s.Right(0),
			s.Background(k.Page), s.Radius(k.CardRadius, k.CardRadius, 0, 0),
			s.Dynamic(func() s.Attr {
				height, safe := viewport.Get().Height, safeArea.Get()
				return s.Of(s.Bottom(safe.Bottom), s.Height(max(0, min(height*.92, height-safe.Top-safe.Bottom))))
			}),
		)
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(content)
	})
}

func projectListHeading(k tokens, title string) {
	ui.Text(title).Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ListPadding, 0, k.ListPadding), s.FontSize(k.Title), s.FontWeight(s.Bold), s.MaxLines(1)).Role(ui.RoleHeading).Level(1)
}

func barIcon(k tokens, name, label string, disabled bool, action func()) {
	barIconBase(k, name, label, disabled).OnClick(action)
}

func barIconBase(k tokens, name, label string, disabled bool) ui.Element {
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Radius(k.ButtonRadius)).Label(label).Disabled(disabled)
	button.Style(s.Pressed(s.Background(k.Hit)))
	button.Children(func() {
		ui.Icon(icon(name)).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Text)).AccessHidden(true)
	})
	return button
}

func barIconMenu(k tokens, name, label string, disabled bool, build func(*ui.Menu)) {
	barIconBase(k, name, label, disabled).PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		Placement: ui.Placement{Side: ui.SideBottom, Align: s.End},
		Item:      s.MinHeight(k.TapTarget),
	})
}

type composerActionOptions struct {
	circle, disabled bool
	action           func()
}

func composerAction(k tokens, label, glyph string, options composerActionOptions) ui.Element {
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Group().
		Label(label).Disabled(options.disabled)
	button.Children(func() {
		if !options.circle {
			ui.Icon(icon(glyph)).Style(s.Width(k.ComposerIcon), s.Height(k.ComposerIcon), s.TextColor(k.Text), s.GroupPressed(s.TextColor(k.Muted))).AccessHidden(true)
			return
		}
		fill := k.AccentFill
		if options.disabled {
			fill = k.Muted
		}
		face := ui.Column().Style(s.Width(k.ComposerAction), s.Height(k.ComposerAction), s.Radius(k.ComposerAction/2), s.Background(fill), s.GroupPressed(s.Background(k.Muted)), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true)
		face.Children(func() {
			size := k.ComposerIcon
			if glyph == "stop" {
				size = k.Body
			}
			ui.Icon(icon(glyph)).Style(s.Width(size), s.Height(size), s.TextColor(k.AccentOn))
		})
	})
	return button.OnClick(options.action)
}

// composerFooterAction shares the touch feedback and geometry of composer
// footer actions. The caller supplies content, layout and behavior.
func composerFooterAction(k tokens, label string) ui.Element {
	button := ui.ButtonBase().Style(s.Height(k.ComposerFooterHeight), s.MinWidth(k.TapTarget), s.Radius(k.ButtonRadius), s.Align(s.Center), s.Justify(s.Center), s.Gap(k.GapSmall)).Label(label)
	button.Style(s.Pressed(s.Background(k.Hit)))
	return button
}

func deviceButton(k tokens, label string, online bool, action func()) {
	button := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Shrink(1), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Radius(k.ButtonRadius)).Label(label)
	button.Style(s.Pressed(s.Background(k.Hit)))
	button.Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(k.GapMid)).Children(func() {
			color := k.Faint
			if online {
				color = k.Accent
			}
			ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.Background(color), s.NoShrink(true))
			ui.Text(label).Style(s.FontSize(k.BarTitle), s.FontWeight(600), s.MaxLines(1), s.MinWidth(0), s.Shrink(1))
			ui.Icon(icon("alt-arrow-down")).Style(s.Width(k.Label), s.Height(k.Label), s.TextColor(k.Muted), s.NoShrink(true))
		})
	})
	button.OnClick(action)
}

func projectSearch(k tokens, label string, query *ui.Signal[string]) {
	ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(0, k.ListPadding, 0, k.ListPadding)).Children(func() {
		field := ui.TextInputBase(query).Key("input").
			Style(s.Grow(1), s.Basis(0), s.Height(k.SearchHeight), s.Radius(k.CardRadius),
				s.Background(k.Card), s.Padding(0, k.GapMid, 0, k.GapMid), s.FontSize(k.Body)).
			Label(label)
		attrs := s.FontSize(k.Body)
		field.Draw(func(p *ui.Painter, r ui.Rect) {
			if query.Peek() != "" || field.Focused() {
				return
			}
			layout := p.ShapeText(label, attrs, 0)
			x := r.X + (r.W-layout.Width-k.Body-k.GapSmall)/2
			p.Icon(icon("magnifer"), ui.Rect{X: x, Y: r.Y + (r.H-k.Body)/2, W: k.Body, H: k.Body}, k.Muted)
			p.Text(layout, x+k.Body+k.GapSmall, r.Y+(r.H-layout.Height)/2, k.Muted)
		})
		ui.Effect(func() {
			query.Get()
			field.Focused()
			field.Repaint()
		})
	})
}

// card is a group of settings rows: the reference's white face standing on the
// page's gray, one corner for every card (theme.go CardRadius). The caller gives
// it the window's edge (CardMargin, the page's own padding); a card fills what
// it is given and never sets its own width.
func card(k tokens, rows func()) ui.Element {
	face := ui.Column().Style(s.Width(s.Fill), s.Background(k.Card), s.Radius(k.CardRadius))
	face.Children(rows)
	return face
}

// cardDivider is the hairline between two rows of a card. It starts CardPadX
// inside the card, where the row's icon starts and where the reference's line
// starts (measured x 32 on a 360 DIP screen whose card begins at 16), and it
// runs to the card's edge.
func cardDivider(k tokens) ui.Element {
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
	row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(height), s.Align(s.Center), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Gap(k.RowIconGap))
	if o.OnClick != nil {
		role := ui.RoleButton
		if o.Radio {
			role = ui.RoleRadio
		}
		row.Role(role).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label)).Checked(o.Radio && o.Chosen)
		row.Style(s.Pressed(s.Background(k.Hit)))
	} else if o.Status.label != "" || o.Result.label != "" {
		row.Role(ui.RoleStatus).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label))
	}
	row.Disabled(o.Disabled)
	row.Children(func() {
		ui.Row().Style(s.Width(k.RowIcon), s.NoShrink(true)).Children(func() {
			if o.Glyph != nil {
				ui.Icon(o.Glyph).Style(s.Width(k.RowIcon), s.Height(k.RowIcon), s.TextColor(color))
			}
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
			ui.Text(o.Label).Style(s.FontSize(k.CardText), s.TextColor(color), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			if o.Subtitle != "" {
				ui.Text(o.Subtitle).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0))
			}
		})
		if o.Value != "" {
			ui.Text(o.Value).Style(s.FontSize(k.CardText), s.TextColor(k.Muted), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(0), s.TextAlign(s.End))
		}
		statusGlyph(k, o.Status)
		statusGlyph(k, o.Result)
		if o.Chosen {
			ui.Icon(icon("check")).Style(s.Width(k.RowIcon*5/6), s.Height(k.RowIcon*5/6), s.TextColor(k.AccentInk))
		}
		if o.Chevron {
			// The chevron is drawn, not said: six DIP wide and eleven tall
			// on the reference, which a 17 pt › lands on.
			ui.Text("›").Style(s.FontSize(k.Title), s.TextColor(k.Faint), s.NoShrink(true)).AccessHidden(true)
		}
	})
	if o.OnClick != nil {
		row.OnClick(o.OnClick)
	}
	return row
}

// cardNote is a paragraph inside a card: what a field means, or what the link is
// doing right now. It is not a row: a sentence that wraps does not fit 52 DIP,
// and squeezing it would cut the one thing it says.
func cardNote(k tokens, text string, tone s.Color) ui.Element {
	return ui.Text(text).Style(s.FontSize(k.Body), s.TextColor(tone), s.Padding(k.GapSmall, k.CardPadX, k.GapMid, k.CardPadX))
}

func cardSwitch(k tokens, glyph, label string, enabled bool, changed func(bool)) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Align(s.Center), s.Padding(0, k.CardPadX, 0, k.CardPadX), s.Gap(k.RowIconGap)).Children(func() {
		ui.Icon(icon(glyph)).Style(s.Width(k.RowIcon), s.Height(k.RowIcon), s.TextColor(k.Text)).AccessHidden(true)
		ui.Text(label).Style(s.FontSize(k.CardText), s.Grow(1), s.Basis(0), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		on := ui.NewSignal(enabled)
		toggle := ui.SwitchBase(on).Style(s.Width(k.TapTarget), s.Height(k.TapTarget)).Label(label)
		toggle.OnChange(func() { changed(on.Peek()) }).Draw(func(p *ui.Painter, bounds ui.Rect) {
			height := k.RowIcon
			track := ui.Rect{X: bounds.X, Y: bounds.Y + (bounds.H-height)/2, W: bounds.W, H: height}
			face, knobX := k.Border, track.X+k.GapSmall/2
			if on.Peek() {
				face = k.Accent
				knobX = track.X + track.W - height + k.GapSmall/2
			}
			p.Fill(track, face, height/2)
			diameter := height - k.GapSmall
			p.Fill(ui.Rect{X: knobX, Y: track.Y + k.GapSmall/2, W: diameter, H: diameter}, k.Card, diameter/2)
		})
		ui.Effect(func() { on.Get(); toggle.Repaint() })
	})
}

// cardField is one labelled input inside a card. ui.Field names the input for
// assistive technology and puts the label above it; the description under it is
// the short guidance the field needs (the address's shape, when a code is
// needed).
func cardField(k tokens, label, description string, value *string, placeholder string) ui.Element {
	return cardInput(k, label, description, value, placeholder, false)
}

func cardPassword(k tokens, label string, value *string) ui.Element {
	return cardInput(k, label, "", value, "", true)
}

func cardInput(k tokens, label, description string, draft *string, placeholder string, password bool) ui.Element {
	text := ui.NewSignal(*draft)
	return cardFieldSignal(k, label, description, text, placeholder, password, func() { *draft = text.Peek() })
}

func cardFieldSignal(k tokens, label, description string, text *ui.Signal[string], placeholder string, password bool, change func()) ui.Element {
	field := ui.Field(label, func() {
		input := ui.TextInput(text).Placeholder(placeholder).Password(password)
		if change != nil {
			input.OnChange(change)
		}
		input.Style(s.Width(s.Fill))
	})
	field.Description(description).Style(s.Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX))
	return field.Element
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
	entry := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Padding(0, k.BarPadX, 0, k.BarPadX), s.Radius(k.ButtonRadius)).Label(o.Label)
	entry.Style(s.Pressed(s.Background(k.Hit)))
	entry.Children(func() {
		// An entry is a green word at 13 pt, so it takes the ink rather than
		// the fill's green: the fill's is 2.4:1 on a light page (theme.go).
		color := k.AccentInk
		if o.Disabled {
			color = k.Muted
		}
		ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(color))
	})
	entry.Disabled(o.Disabled)
	return entry.OnClick(o.OnClick)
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
	button := ui.ButtonBase().Style(s.Height(k.TapTarget), s.Padding(0, k.ButtonPadX, 0, k.ButtonPadX), s.Radius(k.ButtonRadius), s.Gap(k.GapSmall))
	button.Style(s.Background(face), s.TextColor(label))
	if !o.Primary {
		button.Style(s.BorderWidth(1), s.BorderColor(k.Border))
	}
	button.Style(s.Pressed(s.Background(hit)))
	button.Children(func() {
		ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(label))
	})
	button.Disabled(o.Disabled)
	button.OnClick(o.OnClick)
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
	row := ui.Row().Style(s.Width(s.Fill), s.Padding(0, k.PrimaryInset-k.PagePadding, 0, k.PrimaryInset-k.PagePadding))
	row.Children(func() {
		button := ui.ButtonBase().Style(s.Grow(1), s.Height(k.PrimaryHeight), s.Radius(k.PrimaryRadius), s.Background(k.AccentFill), s.Padding(0, k.ButtonPadX, 0, k.ButtonPadX)).Label(o.Label)
		button.Style(s.Pressed(s.Background(k.AccentFillHit)))
		button.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(k.GapMid)).Children(func() {
				if o.Glyph != nil {
					ui.Icon(o.Glyph).Style(s.Width(k.PrimaryIcon), s.Height(k.PrimaryIcon), s.TextColor(k.AccentOn))
				}
				ui.Text(o.Label).Style(s.FontSize(k.Label), s.FontWeight(600), s.TextColor(k.AccentOn))
			})
		})
		button.Disabled(o.Disabled)
		button.OnClick(o.OnClick)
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
		viewport := c.Size().Get()
		width, height := viewport.Width, viewport.Height
		safe := c.SafeArea().Get()
		top, bottom := safe.Top, safe.Bottom
		if height > width && bottom < keyboardInset {
			// Balance the portrait layout when the system bars have different
			// heights. Controls still fit inside the native safe area.
			padTop += max(0, bottom-top)
			padBottom += max(0, top-bottom)
		}
	}
	wrap := ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(padTop, k.PagePadding, padBottom, k.PagePadding), s.Gap(gap))
	wrap.Children(func() {
		mark := ui.Column().Style(s.Width(k.EmptyMark), s.Height(k.EmptyMark), s.NoShrink(true), s.Radius(k.EmptyRadius), s.Background(k.Muted), s.Align(s.Center), s.Justify(s.Center))
		mark.Children(func() {
			if o.Pairing {
				pairingMark(k)
			} else if o.Glyph != nil {
				ui.Icon(o.Glyph).Style(s.Width(k.EmptyGlyph), s.Height(k.EmptyGlyph), s.TextColor(k.Card))
			}
		})
		ui.Column().Style(s.Align(s.Center), s.MaxWidth(300), s.Gap(k.GapMid)).Children(func() {
			ui.Text(o.Heading).Style(s.FontSize(k.Label), s.TextColor(k.Muted), s.TextAlign(s.Center))
			if o.Detail != "" {
				ui.Text(o.Detail).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.TextAlign(s.Center))
			}
			if o.Note != "" {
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
	slot := ui.Row().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.NoShrink(true))
	if notice == "" {
		return
	}
	slot.Children(func() {
		open := ui.NewSignal(false)
		button := ui.ButtonBase().Key("feedback-details").Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Align(s.Center), s.Justify(s.Center)).KeepFocus().Label(notice).HasPopup(ui.PopupDialog)
		button.Children(func() {
			ui.Icon(icon("danger-triangle")).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(k.Danger)).AccessHidden(true)
		})
		button.OnClick(func() { open.Set(!open.Peek()) })
		ui.PopoverBase(button, open, func(panel ui.Element) {
			panel.Style(s.Width(k.TapTarget*5), s.Background(k.Card), s.Radius(k.CardRadius), s.Padding(k.GapMid))
			ui.ScrollView().Style(s.MaxHeight(k.TapTarget*4), s.Width(s.Fill)).Children(func() {
				ui.Text(notice).Style(s.Width(s.Fill), s.FontSize(k.Body), s.TextColor(k.Text))
			})
		}, ui.Placement{Side: ui.SideBottom, Align: s.End})
	})
}

func homeDeviceStrip(k tokens, all, online, offline string, devices []pairedDevice, selected string, choose func(string)) {
	ui.ScrollView().Style(s.Direction(s.Horizontal), s.Overflow(s.ScrollX), s.Width(s.Fill), s.Height(k.TapTarget), s.NoShrink(true)).Children(func() {
		ui.Row().Style(s.Padding(0, k.ListPadding, 0, k.ListPadding), s.Gap(k.GapSmall)).Children(func() {
			homeDeviceChip(k, all, all, selected == "", false, false, func() { choose("") })
			for _, device := range devices {
				name := joinReading(device.Name, device.Qualifier)
				live := device.Phase == phaseLive
				status := offline
				if live {
					status = online
				}
				homeDeviceChip(k, name, joinReading(name, status), selected == device.ID, true, live, func() { choose(device.ID) })
			}
		})
	})
}

func homeDeviceChip(k tokens, name, label string, selected, presence, live bool, choose func()) {
	chip := ui.ButtonBase().Style(s.Height(k.TapTarget), s.NoShrink(true), s.Padding(0, k.BarPadX, 0, k.BarPadX), s.Radius(k.ButtonRadius), s.Gap(k.GapSmall), s.Align(s.Center)).Label(label).Checked(selected)
	chip.Style(s.Pressed(s.Background(k.Hit)))
	if selected {
		chip.Style(s.Background(k.Hit))
	}
	chip.Children(func() {
		if presence {
			dot := ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.NoShrink(true)).AccessHidden(true)
			if live {
				dot.Style(s.Background(k.AccentInk))
			} else {
				dot.Style(s.BorderWidth(2*k.Hairline), s.BorderColor(k.Muted))
			}
		}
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

// Limit names to two lines to keep rows aligned when subtitles wrap.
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
		row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.Leading+2*k.RowPadY), s.Align(s.Center), s.Padding(k.RowPadY, k.PagePadding, k.RowPadY, k.PagePadding), s.Gap(k.RowIconGap)).
			Role(ui.RoleButton).Label(label)
		if o.Selected {
			// The open conversation sits on the card's face, the same
			// neutral a selected row has everywhere else; the press goes a
			// step deeper, so a finger on the open row still answers.
			row.Style(s.Background(k.Surface)).Checked(true)
		}
		row.Style(s.Pressed(s.Background(k.Hit)))
		row.Children(func() {
			conversationTile(k, o.Title, o.Tiles, o.Project)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(k.GapSmall)).Children(func() {
					lines := 2
					if o.Project {
						lines = 1
					}
					conversationStatusGlyph(k, o)
					ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
						ui.Text(o.Title).Style(s.FontSize(k.Title), s.MaxLines(lines), s.MinWidth(0), s.Shrink(1))
						if o.Tag != "" {
							ui.Text(o.Tag).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(1), s.MaxWidth(k.ListWidth/4), s.Padding(0, k.GapSmall, 0, k.GapSmall), s.Radius(k.GapSmall), s.Background(k.Hit))
						}
					})
					if o.Time != "" {
						ui.Text(o.Time).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoWrap(true))
					}
				})
				if o.Subtitle != "" {
					ui.Text(o.Subtitle).Style(s.FontSize(k.Label), s.TextColor(k.Muted), s.MaxLines(1))
				}
			})
		})
		if o.OnClick != nil {
			row.OnClick(o.OnClick)
		}
		if o.Separator {
			// The line starts where the name does: the page's edge plus the
			// leading visual and its gap, the measured 76 on a 360 DIP phone.
			inset := k.PagePadding + k.Leading + k.RowIconGap
			ui.Box().Style(s.Height(k.Hairline), s.Background(k.Divider), s.Margin(0, 0, 0, inset))
		}
	})
	return block
}

func conversationStatusGlyph(k tokens, o rowOptions) {
	switch o.Status {
	case "Running", "Stopping…":
		if o.Online {
			ui.Spinner().Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
		}
	case "Awaiting input":
		ui.Icon(icon("chat-round-line")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
	case "Failed":
		ui.Icon(icon("danger-triangle")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.Danger), s.NoShrink(true)).AccessHidden(true)
	case "Completed":
		ui.Icon(icon("check")).Style(s.Width(k.Body), s.Height(k.Body), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
	}
	if o.Unread {
		ui.Box().Style(s.Width(k.GapMid), s.Height(k.GapMid), s.Radius(k.GapSmall), s.Background(k.AccentInk), s.NoShrink(true)).AccessHidden(true)
	}
}

// initial is the character a conversation's tile carries: the first letter of
// its name, upper-cased where the script has case, and a question mark for a
// name that is only space. The tile is decorative; the row names it in words.
func conversationTile(k tokens, title string, names []string, project bool) {
	tile := ui.Column().Style(s.Width(k.Leading), s.Height(k.Leading), s.NoShrink(true), s.Radius(k.CardRadius), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true)
	if !project || len(names) == 0 {
		tile.Style(s.Background(tileTone(title))).Children(func() {
			ui.Text(initial(title)).Style(s.FontSize(k.Display), s.FontWeight(s.Bold), s.TextColor(k.TileOn))
		})
		return
	}
	columns := 3
	if len(names) <= 4 {
		columns = 2
	}
	tile.Style(s.Background(k.Hit), s.Padding(k.ProjectTileInset), s.Gap(k.ProjectTileGap), s.Align(s.Start), s.Justify(s.Start)).Children(func() {
		side := (k.Leading - 2*k.ProjectTileInset - float32(columns-1)*k.ProjectTileGap) / float32(columns)
		for start := 0; start < len(names); start += columns {
			ui.Row().Style(s.Gap(k.ProjectTileGap)).Children(func() {
				for _, name := range names[start:min(start+columns, len(names))] {
					ui.Column().Style(s.Width(side), s.Height(side), s.Radius(k.GapSmall/2), s.Background(tileTone(name)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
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
		bubble = ui.Column().Style(s.MaxWidth(k.BubbleMax), s.Background(k.BubbleMine), s.BorderWidth(k.Hairline), s.BorderColor(k.Divider), s.Radius(k.BubbleRadius), s.Padding(k.BubblePad))
		bubble.Children(func() {
			ui.Text(body).Style(s.FontSize(k.Label), s.TextColor(k.Text))
		})
	})
	return bubble
}

var immediateTranscriptReveal = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

func assistantMessage(k tokens, body string, streaming bool, openPreview, openFile func(string), loadImage func(string) (ui.ImageSource, error)) ui.Element {
	c := ui.Current()
	section := ui.Column().Style(s.Width(s.Fill), s.MaxWidth(k.TranscriptMeasure))
	look := markdown.Theme{
		FontSize: k.Label, LineHeight: k.TranscriptLineHeight,
		Text: k.Text, Muted: k.Muted, Link: k.AccentInk, Strong: k.Text,
		CodeBlockBackground: k.Surface, CodeBlockBorder: k.Divider, Rule: k.Divider,
	}
	options := &markdown.Options{Theme: &look, Reveal: &immediateTranscriptReveal, ShareSelection: true}
	var rendered *markdown.ViewElement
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
			rendered.ScrollToAnchor(dest)
		case remote.IsLoopbackPreviewLink(dest):
			openPreview(dest)
		case ui.SafeToOpen(dest) && !strings.ContainsAny(dest, "\\\x00"):
			c.OpenURL(dest)
		}
	}
	section.Children(func() {
		rendered = markdown.Stream(body, !streaming, options)
		rendered.Style(s.Width(s.Fill))
	})
	return rendered.Element
}

func touchMenuItem(k tokens, menu *ui.MenuParts, label, glyph string, choose func()) {
	entry := menu.Item().Style(s.MinHeight(k.TapTarget), s.Padding(k.GapSmall, k.GapMid),
		s.Radius(k.ButtonRadius), s.Align(s.Center), s.Gap(k.GapMid), s.Pressed(s.Background(k.Hit))).Label(label).OnClick(choose)
	entry.Children(func() {
		if glyph != "" {
			ui.Icon(icon(glyph)).Style(s.Width(k.MessageActionIcon), s.Height(k.MessageActionIcon), s.TextColor(k.Text)).AccessHidden(true)
		}
		ui.Text(label).Style(s.FontSize(k.Label), s.TextColor(k.Text))
	})
}

func sendMenu(k tokens, button ui.Element, steer, queue string, send func(string)) {
	menu := ui.ContextMenuBase(button.HasPopup(ui.PopupMenu), ui.NewSignal(false))
	menu.Popup(func(panel ui.Element) {
		panel.Style(s.Background(k.Card), s.Radius(k.CardRadius), s.Padding(k.GapSmall))
		touchMenuItem(k, menu, steer, "", func() { send(contracts.DeliverySteer) })
		touchMenuItem(k, menu, queue, "", func() { send(contracts.DeliveryFollowUp) })
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: k.TapTarget})
}

func messageCopyMenu(k tokens, body ui.Element, accessible, label string, copyMessage func()) {
	open := ui.NewSignal(false)
	body.Role(ui.RoleGroup).Label(accessible).Description(label).Focusable().HasPopup(ui.PopupMenu).
		OnLongPress(func() { open.Set(true) })
	menu := ui.ContextMenuBase(body, open)
	menu.Popup(func(panel ui.Element) {
		panel.Style(s.Background(k.Card), s.Radius(k.CardRadius), s.Padding(k.GapSmall))
		touchMenuItem(k, menu, label, "copy", copyMessage)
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
		ui.Text(label).Style(s.FontSize(k.Caption), s.TextColor(color))
	})
}

func replyFooterIcon(k tokens, glyph, label string, action func()) {
	button := ui.ButtonBase().Style(s.Width(k.TapTarget), s.Height(k.TapTarget), s.Radius(k.ButtonRadius), s.Align(s.Center), s.Justify(s.Center)).Label(label)
	button.Style(s.Pressed(s.Background(k.Hit)))
	button.Children(func() {
		ui.Icon(icon(glyph)).Style(s.Width(k.MessageActionIcon), s.Height(k.MessageActionIcon), s.TextColor(k.Muted)).AccessHidden(true)
	})
	button.OnClick(action)
}

func replyDuration(k tokens, label, reading string) {
	ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(k.GapSmall)).Children(func() {
		ui.Icon(icon("clock-circle")).Style(s.Width(k.Caption), s.Height(k.Caption), s.TextColor(k.Muted)).AccessHidden(true)
		replyReading(k, reading).Label(label)
	})
}

func replyReading(k tokens, reading string) ui.Element {
	return ui.Text(reading).Style(s.FontSize(k.Caption), s.FontFeatures("tnum"), s.TextColor(k.Muted), s.NoWrap(true), s.NoShrink(true))
}

func replySourceText(k tokens, source string) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(k.PagePadding)).Selectable().Children(func() {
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
	safe := c.SafeArea()
	selection := ui.NewSignal(selected)
	bar := ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Background(k.Page), s.Dynamic(func() s.Attr {
		bottom := safe.Get().Bottom
		return s.Of(s.Padding(0, 0, bottom, 0), s.Margin(0, 0, -bottom, 0))
	}), s.BorderColor(k.Divider), s.BorderWidth(k.Hairline, 0, 0, 0)).Role(ui.RoleTabList)
	bar.Hidden(func() bool { return safe.Get().Bottom >= keyboardInset })
	bar.Children(func() {
		for i, item := range items {
			i, item := i, item
			on := func() bool { return i == selection.Get() }
			color := func(active s.Color) func() s.Color {
				return func() s.Color {
					if on() {
						return active
					}
					return k.Muted
				}
			}
			tab := ui.ButtonBase().Key("nav:"+item.Key).Style(s.Direction(s.Vertical), s.Grow(1), s.Basis(0), s.Height(k.NavHeight), s.Align(s.Center), s.Justify(s.Center), s.Gap(k.GapSmall)).
				Focusable().FocusRing(true).Role(ui.RoleTab).Label(item.Label).AccessSelected(on).
				OnClick(func() {
					if !on() && onSelect != nil {
						selection.Set(i)
						onSelect(i)
					}
				})
			tab.Style(s.Pressed(s.Background(k.Hit)))
			tab.Children(func() {
				if item.Glyph != nil {
					ui.Icon(item.Glyph).Style(s.Width(k.NavIcon), s.Height(k.NavIcon), s.TextColor(color(k.Accent)))
				}
				ui.Text(item.Label).Style(s.Width(s.Fill), s.FontSize(k.Caption), s.TextColor(color(k.AccentInk)), s.SingleLine(true), s.Ellipsis("…"), s.TextAlign(s.Center))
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
		row := ui.Row().Style(s.Width(s.Fill), s.MinHeight(k.RowHeight), s.Align(s.Center), s.Padding(rowPadY, k.PagePadding, rowPadY, k.PagePadding), s.Gap(k.RowIconGap))
		if o.OnClick != nil {
			row.Role(ui.RoleButton).Label(name).Disabled(o.Disabled)
			row.Style(s.Pressed(s.Background(k.Hit)))
		} else {
			row.Role(ui.RoleText).Label(name)
		}
		if o.Project && o.Subtitle != "" {
			row.Description(o.Subtitle)
		}
		row.Children(func() {
			glyph, color := fileGlyph(o.Name), k.Muted
			ui.Row().Style(s.Width(k.Leading), s.NoShrink(true)).Children(func() {
				if o.Directory {
					fileFolder(k, o.Project)
					return
				}
				ui.Icon(glyph).Style(s.Width(k.Leading), s.Height(k.Leading), s.TextColor(color))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				ui.Text(name).Style(s.FontSize(k.Title), s.MaxLines(1))
				if o.Subtitle != "" {
					subtitle := ui.Text(o.Subtitle).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MaxLines(1))
					if o.Project {
						// Keep the distinguishing directory and its nearest
						// parents when the complete host path does not fit.
						subtitle.Style(s.SingleLine(true)).TruncateStart()
					}
				}
			})
			if o.Note != "" {
				ui.Text(o.Note).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoWrap(true))
			}
			if o.Directory {
				ui.Text("›").Style(s.FontSize(k.Title), s.TextColor(k.Faint), s.NoShrink(true)).AccessHidden(true)
			}
		})
		if o.OnClick != nil {
			row.OnClick(o.OnClick)
		}
		if o.Separator {
			inset := k.PagePadding + k.Leading + k.RowIconGap
			ui.Box().Style(s.Height(k.Hairline), s.Background(k.Divider), s.Margin(0, 0, 0, inset))
		}
	})
	return block
}

func fileFolder(k tokens, project bool) {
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
	Expanded bool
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
	// Start anchors a running step's motion to when its work began: the
	// pending indicator, the terminal cursor and the writing glyph show the
	// phase of that time, so a row rebuilt while its run streams goes on
	// instead of beginning again. Zero starts when drawn.
	Start time.Time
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
	open := ui.NewSignal(o.Expanded)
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
		trigger := parts.Trigger.Style(s.Width(s.Fill), s.MinHeight(height), s.Align(s.Center),
			s.Padding(padding, 0), s.Pressed(s.Background(k.Hit))).Label(o.Accessible)
		if o.Rail != stepStandalone {
			trigger.Draw(func(p *ui.Painter, r ui.Rect) {
				base := k.ConversationPage
				if p.Pressed() {
					base = k.Hit
				}
				paintStepBranch(p, r, k, base.Mix(k.Text, 0.12), o.Rail == stepRailContinues)
			})
		}
		trigger.Children(func() {
			if o.Rail != stepStandalone || o.Motion != stepMotionNone || o.Glyph != nil {
				glyphColor := k.Muted
				if o.Failed {
					glyphColor = color
				}
				ui.Row().Style(s.Width(k.ActivityIconInset+k.ActivityIcon+k.GapMid), s.NoShrink(true), s.PaddingStart(k.ActivityIconInset), s.Align(s.Center)).AccessHidden(true).Children(func() {
					stepGlyph(k, o, glyphColor)
				})
			}
			ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(k.RowGap)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(k.GapSmall), s.Align(s.Center)).Children(func() {
					if o.Label != "" {
						ui.Text(o.Label).Style(s.FontSize(k.Body), s.TextColor(color), s.NoShrink(true))
					}
					if o.Detail != "" {
						// One line: the object is what a person recognises, and
						// a wrapped command pushes every later row down.
						detail := ui.Text(o.Detail).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.MaxLines(1))
						if o.DetailSuffix == "" {
							detail.Style(s.Grow(1), s.Basis(0))
						} else {
							detail.Style(s.MinWidth(0), s.Shrink(1))
						}
					}
					if o.DetailSuffix != "" {
						ui.Text(o.DetailSuffix).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true))
					}
				})
				if o.Meta != "" {
					ui.Text(o.Meta).Style(s.FontSize(k.Caption), s.TextColor(k.Muted), s.MaxLines(2))
				}
			})
			if o.ResultGlyph != nil {
				ui.Icon(o.ResultGlyph).Style(s.Width(k.ActivityIcon), s.Height(k.ActivityIcon), s.TextColor(k.Muted), s.NoShrink(true)).AccessHidden(true)
			}
			if o.Body != "" {
				ui.Text(func() string {
					if open.Get() {
						return "⌄"
					}
					return "›"
				}).Style(s.FontSize(k.Body), s.TextColor(k.Muted), s.NoShrink(true))
			}
		})
		if o.Body == "" {
			return
		}
		parts.Panel(func(_ ui.Element) {
			frame := ui.Column().Style(s.Width(s.Fill))
			if o.Rail != stepStandalone {
				frame.Style(s.PaddingStart(k.ActivityIconInset + k.ActivityIcon + k.GapMid))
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
				ui.Column().Style(s.Width(s.Fill), s.Background(k.Surface), s.Radius(k.ButtonRadius), s.BorderWidth(k.Hairline), s.BorderColor(k.Divider), s.Padding(k.BubblePad)).Children(func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(stepBodyHeight)).Children(func() {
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
