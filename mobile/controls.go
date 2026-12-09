package main

import (
	"path/filepath"
	"strings"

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
func phoneBar(c *ui.Context, k tokens, o barOptions) ui.Element {
	bar := ui.Column(c).FillWidth().Background(k.Page).Shrink(0).Role(ui.RoleGroup)
	bar.Children(func() {
		ui.Row(c).Height(barHeight).AlignItems(ui.Center).PaddingX(k.BarEdgeInset).Gap(k.GapSmall).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Width(k.BarSide).Shrink(0).Children(func() {
				if o.Leading != nil {
					o.Leading()
				}
			})
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				if o.Center != nil {
					o.Center()
				} else {
					ui.Text(c, o.Title).FontSize(k.BarTitle).FontWeight(600).MaxLines(1).Role(ui.RoleHeading).Level(1)
				}
			})
			ui.Row(c).AlignItems(ui.Center).Justify(ui.End).Width(k.BarSide).Shrink(0).Children(func() {
				if o.Trailing != nil {
					o.Trailing()
				}
			})
		})
	})
	return bar
}

func phoneBottomSheet(c *ui.Context, k tokens, open *bool, title string, content func()) {
	_, height := c.Size()
	safeTop, _, safeBottom, _ := c.SafeArea()
	ui.DialogBase(c, open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, 0.33))
		panel.Label(title).Absolute().Left(0).Right(0).Bottom(safeBottom).
			Height(max(0, min(height*0.92, height-safeTop-safeBottom))).
			Background(k.Page).Radius(k.CardRadius, k.CardRadius, 0, 0)
		ui.Column(c).Fill().Children(content)
	})
}

func projectListHeading(c *ui.Context, k tokens, title string) {
	ui.Text(c, title).FillWidth().Shrink(0).PaddingX(k.ListPadding).
		FontSize(k.Title).Bold().MaxLines(1).Role(ui.RoleHeading).Level(1)
}

func barIcon(c *ui.Context, k tokens, name, label string, disabled bool, action func()) {
	barIconBase(c, k, name, label, disabled).OnClick(action)
}

func barIconBase(c *ui.Context, k tokens, name, label string, disabled bool) ui.Element {
	button := ui.ButtonBase(c).Size(k.TapTarget, k.TapTarget).
		Radius(k.ButtonRadius).Label(label).Disabled(disabled)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	button.Children(func() {
		ui.Icon(c, icon(name)).Size(k.NavIcon, k.NavIcon).TextColor(k.Text).AccessHidden(true)
	})
	return button
}

func barIconMenu(c *ui.Context, k tokens, name, label string, disabled bool, build func(*ui.Menu)) {
	barIconBase(c, k, name, label, disabled).PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Item: func(item ui.Element) { item.MinHeight(k.TapTarget) },
	})
}

type composerActionOptions struct {
	circle, disabled bool
	action           func()
}

func composerAction(c *ui.Context, k tokens, label, glyph string, options composerActionOptions) {
	button := ui.ButtonBase(c).Size(k.TapTarget, k.TapTarget).Shrink(0).KeepFocus().
		AlignItems(ui.Center).Justify(ui.Center).Label(label).Disabled(options.disabled)
	button.Children(func() {
		if !options.circle {
			ink := k.Text
			if button.Pressed() {
				ink = k.Muted
			}
			ui.Icon(c, icon(glyph)).Size(k.ComposerIcon, k.ComposerIcon).TextColor(ink).AccessHidden(true)
			return
		}
		fill := k.AccentFill
		if button.Pressed() || options.disabled {
			fill = k.Muted
		}
		face := ui.Column(c).Size(k.ComposerAction, k.ComposerAction).Radius(k.ComposerAction / 2).
			Background(fill).AlignItems(ui.Center).Justify(ui.Center).AccessHidden(true)
		face.Children(func() {
			size := k.ComposerIcon
			if glyph == "stop" {
				size = k.Body
			}
			ui.Icon(c, icon(glyph)).Size(size, size).TextColor(k.AccentOn)
		})
	})
	button.OnClick(options.action)
}

// composerFooterAction shares the touch feedback and geometry of composer
// footer actions. The caller supplies content, layout and behavior.
func composerFooterAction(c *ui.Context, k tokens, label string) ui.Element {
	button := ui.ButtonBase(c).Height(k.ComposerFooterHeight).Radius(k.ButtonRadius).
		AlignItems(ui.Center).Gap(k.GapSmall).Label(label)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	return button
}

func deviceButton(c *ui.Context, k tokens, label string, online bool, action func()) {
	button := ui.ButtonBase(c).Height(k.TapTarget).Shrink(1).
		PaddingX(k.GapSmall).Radius(k.ButtonRadius).Label(label)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	button.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(k.GapMid).Children(func() {
			color := k.Faint
			if online {
				color = k.Accent
			}
			ui.Box(c).Size(k.GapMid, k.GapMid).Radius(k.GapSmall).Background(color).Shrink(0)
			ui.Text(c, label).FontSize(k.BarTitle).FontWeight(600).MaxLines(1).MinWidth(0).Shrink(1)
			ui.Icon(c, icon("alt-arrow-down")).Size(k.Label, k.Label).TextColor(k.Muted).Shrink(0)
		})
	})
	button.OnClick(action)
}

func projectSearch(c *ui.Context, k tokens, label string, value *string) {
	input := ui.Local(c.Root(), "mobile-project-search", func() ui.Handle { return ui.Handle{} })
	centerHint := *value == "" && !input.Focused(c)
	ui.Row(c).FillWidth().Shrink(0).PaddingX(k.ListPadding).Children(func() {
		field := ui.TextInputBase(c.Key("input"), value).Grow(1).Basis(0).Height(k.SearchHeight).
			Radius(k.CardRadius).Background(k.Card).PaddingX(k.GapMid).
			Label(label).FontSize(k.Body).Bind(input)
		if centerHint {
			span := ui.Span{Text: label, Size: k.Body, Color: k.Muted}
			field.Draw(func(p *ui.Painter, r ui.Rect) {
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
func card(c *ui.Context, k tokens, rows func()) ui.Element {
	face := ui.Column(c).FillWidth().Background(k.Card).Radius(k.CardRadius)
	face.Children(rows)
	return face
}

// cardDivider is the hairline between two rows of a card. It starts CardPadX
// inside the card, where the row's icon starts and where the reference's line
// starts (measured x 32 on a 360 DIP screen whose card begins at 16), and it
// runs to the card's edge.
func cardDivider(c *ui.Context, k tokens) ui.Element {
	return ui.Box(c).Height(k.Hairline).Background(k.Divider).Margin(0, 0, 0, k.CardPadX)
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
func cardRow(c *ui.Context, k tokens, o cardRowOptions) ui.Element {
	color := k.Text
	if o.Disabled {
		color = k.Muted
	}
	height := k.RowHeight
	if o.Subtitle != "" {
		height = k.RowTallHeight
	}
	row := ui.Row(c).FillWidth().MinHeight(height).AlignItems(ui.Center).
		PaddingX(k.CardPadX).Gap(k.RowIconGap)
	if o.OnClick != nil {
		role := ui.RoleButton
		if o.Radio {
			role = ui.RoleRadio
		}
		row.Role(role).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label)).Checked(o.Radio && o.Chosen)
		if row.Pressed() {
			row.Background(k.Hit)
		}
	} else if o.Status.label != "" || o.Result.label != "" {
		row.Role(ui.RoleStatus).Label(joinReading(o.Label, o.Subtitle, o.Value, o.Status.label, o.Result.label))
	}
	row.Disabled(o.Disabled)
	row.Children(func() {
		ui.Row(c).Width(k.RowIcon).Shrink(0).Children(func() {
			if o.Glyph != nil {
				ui.Icon(c, o.Glyph).Size(k.RowIcon, k.RowIcon).TextColor(color)
			}
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(k.RowGap).Children(func() {
			ui.Text(c, o.Label).FontSize(k.CardText).TextColor(color).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			if o.Subtitle != "" {
				ui.Text(c, o.Subtitle).FontSize(k.Caption).TextColor(k.Muted).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
			}
		})
		if o.Value != "" {
			ui.Text(c, o.Value).FontSize(k.CardText).TextColor(k.Muted).
				SingleLine().Ellipsis("…").Shrink(1).MinWidth(0).TextAlign(ui.End)
		}
		statusGlyph(c, k, o.Status)
		statusGlyph(c, k, o.Result)
		if o.Chosen {
			ui.Icon(c, icon("check")).Size(k.RowIcon*5/6, k.RowIcon*5/6).TextColor(k.AccentInk)
		}
		if o.Chevron {
			// The chevron is drawn, not said: six DIP wide and eleven tall
			// on the reference, which a 17 pt › lands on.
			ui.Text(c, "›").FontSize(k.Title).TextColor(k.Faint).Shrink(0).AccessHidden(true)
		}
	})
	if o.OnClick != nil && !o.Disabled && row.Clicked() {
		o.OnClick()
	}
	return row
}

// cardNote is a paragraph inside a card: what a field means, or what the link is
// doing right now. It is not a row: a sentence that wraps does not fit 52 DIP,
// and squeezing it would cut the one thing it says.
func cardNote(c *ui.Context, k tokens, text string, tone ui.Color) ui.Element {
	return ui.Text(c, text).FontSize(k.Body).TextColor(tone).Padding(k.GapSmall, k.CardPadX, k.GapMid, k.CardPadX)
}

func cardSwitch(c *ui.Context, k tokens, glyph, label string, enabled bool, changed func(bool)) {
	ui.Row(c).FillWidth().MinHeight(k.RowHeight).AlignItems(ui.Center).
		PaddingX(k.CardPadX).Gap(k.RowIconGap).Children(func() {
		ui.Icon(c, icon(glyph)).Size(k.RowIcon, k.RowIcon).TextColor(k.Text).AccessHidden(true)
		ui.Text(c, label).FontSize(k.CardText).Grow(1).Basis(0).MinWidth(0).
			SingleLine().Ellipsis("…")
		ui.SwitchBase(c, &enabled).Size(k.TapTarget, k.TapTarget).Label(label).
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
func cardField(c *ui.Context, k tokens, label, description string, value *string, placeholder string) ui.Element {
	return ui.Field(c, label, func() {
		ui.TextInput(c, value).FillWidth().Placeholder(placeholder)
	}).Description(description).Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX)
}

func cardPassword(c *ui.Context, k tokens, label string, value *string) ui.Element {
	return ui.Field(c, label, func() {
		ui.TextInput(c, value).FillWidth().Password()
	}).Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX)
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
func barEntry(c *ui.Context, k tokens, o barEntryOptions) ui.Element {
	entry := ui.ButtonBase(c).Height(k.TapTarget).PaddingX(k.BarPadX).Radius(k.ButtonRadius).Label(o.Label)
	if entry.Pressed() {
		entry.Background(k.Hit)
	}
	entry.Children(func() {
		// An entry is a green word at 13 pt, so it takes the ink rather than
		// the fill's green: the fill's is 2.4:1 on a light page (theme.go).
		color := k.AccentInk
		if o.Disabled {
			color = k.Muted
		}
		ui.Text(c, o.Label).FontSize(k.Body).TextColor(color)
	})
	entry.Disabled(o.Disabled)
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
func actionButton(c *ui.Context, k tokens, o actionOptions) ui.Element {
	face, hit, label := k.Surface, k.Hit, k.Text
	if o.Primary {
		face, hit, label = k.AccentFill, k.AccentFillHit, k.AccentOn
	}
	button := ui.ButtonBase(c).Height(k.TapTarget).PaddingX(k.ButtonPadX).Radius(k.ButtonRadius).Gap(k.GapSmall)
	button.Background(face).TextColor(label)
	if !o.Primary {
		button.Border(1, k.Border)
	}
	if button.Pressed() {
		button.Background(hit)
	}
	button.Children(func() {
		ui.Text(c, o.Label).FontSize(k.Body).TextColor(label)
	})
	button.Disabled(o.Disabled)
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
func primaryRow(c *ui.Context, k tokens, o actionOptions) ui.Element {
	row := ui.Row(c).FillWidth().PaddingX(k.PrimaryInset - k.PagePadding)
	row.Children(func() {
		button := ui.ButtonBase(c).Grow(1).Height(k.PrimaryHeight).Radius(k.PrimaryRadius).
			Background(k.AccentFill).PaddingX(k.ButtonPadX).Label(o.Label)
		if button.Pressed() {
			button.Background(k.AccentFillHit)
		}
		button.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Gap(k.GapMid).Children(func() {
				if o.Glyph != nil {
					ui.Icon(c, o.Glyph).Size(k.PrimaryIcon, k.PrimaryIcon).TextColor(k.AccentOn)
				}
				ui.Text(c, o.Label).FontSize(k.Label).FontWeight(600).TextColor(k.AccentOn)
			})
		})
		button.Disabled(o.Disabled)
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
func emptyState(c *ui.Context, k tokens, o emptyOptions) ui.Element {
	gap := k.Section
	padTop, padBottom := k.PagePadding, k.PagePadding
	if o.Pairing {
		gap = k.PairingGap
		width, height := c.Size()
		top, _, bottom, _ := c.SafeArea()
		if height > width && bottom < keyboardInset {
			// Balance the portrait layout when the system bars have different
			// heights. Controls still fit inside the native safe area.
			padTop += max(0, bottom-top)
			padBottom += max(0, top-bottom)
		}
	}
	wrap := ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).
		Padding(padTop, k.PagePadding, padBottom, k.PagePadding).Gap(gap)
	wrap.Children(func() {
		mark := ui.Column(c).Width(k.EmptyMark).Height(k.EmptyMark).Shrink(0).
			Radius(k.EmptyRadius).Background(k.Muted).AlignItems(ui.Center).Justify(ui.Center)
		mark.Children(func() {
			if o.Pairing {
				pairingMark(c, k)
			} else if o.Glyph != nil {
				ui.Icon(c, o.Glyph).Size(k.EmptyGlyph, k.EmptyGlyph).TextColor(k.Card)
			}
		})
		ui.Column(c).AlignItems(ui.Center).MaxWidth(300).Gap(k.GapMid).Children(func() {
			ui.Text(c, o.Heading).FontSize(k.Label).TextColor(k.Muted).TextAlign(ui.Center)
			if o.Detail != "" {
				ui.Text(c, o.Detail).FontSize(k.Body).TextColor(k.Muted).TextAlign(ui.Center)
			}
			if o.Note != "" {
				ui.Text(c, o.Note).FontSize(k.Caption).TextColor(k.Muted).TextAlign(ui.Center)
			}
		})
		if o.Action != nil {
			primaryRow(c, k, *o.Action)
		}
	})
	return wrap
}

func pairingMark(c *ui.Context, k tokens) {
	ui.Box(c).Size(k.EmptyGlyph, k.EmptyGlyph).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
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
func feedbackSlot(c *ui.Context, k tokens, notice string) {
	slot := ui.Row(c).Size(k.TapTarget, k.TapTarget).Shrink(0)
	open := ui.Local(slot, "feedback-open", func() bool { return false })
	if notice == "" {
		*open = false
		return
	}
	slot.Children(func() {
		button := ui.ButtonBase(c.Key("feedback-details")).Size(k.TapTarget, k.TapTarget).
			AlignItems(ui.Center).Justify(ui.Center).KeepFocus().Label(notice).HasPopup(ui.PopupDialog)
		button.Children(func() {
			ui.Icon(c, icon("danger-triangle")).Size(k.NavIcon, k.NavIcon).TextColor(k.Danger).AccessHidden(true)
		})
		button.OnClick(func() { *open = !*open })
		ui.PopoverBase(c, button, open, func(panel ui.Element) {
			panel.AttachTo(button, ui.AnchorBottomEnd, ui.AnchorTopEnd).
				Width(k.TapTarget * 5).Background(k.Card).Radius(k.CardRadius).Padding(k.GapMid)
			ui.Scroll(c).MaxHeight(k.TapTarget * 4).FillWidth().Children(func() {
				ui.Text(c, notice).FillWidth().FontSize(k.Body).TextColor(k.Text)
			})
		})
	})
}

func homeDeviceStrip(c *ui.Context, k tokens, all, online, offline string, devices []pairedDevice, selected string, choose func(string)) {
	ui.ScrollHorizontal(c).FillWidth().Height(k.TapTarget).Shrink(0).Children(func() {
		ui.Row(c).PaddingX(k.ListPadding).Gap(k.GapSmall).Children(func() {
			homeDeviceChip(c.Key("all"), k, all, all, selected == "", false, false, func() { choose("") })
			for _, device := range devices {
				name := joinReading(device.Name, device.Qualifier)
				live := device.Phase == phaseLive
				status := offline
				if live {
					status = online
				}
				homeDeviceChip(c.Key(device.ID), k, name, joinReading(name, status), selected == device.ID, true, live, func() { choose(device.ID) })
			}
		})
	})
}

func homeDeviceChip(c *ui.Context, k tokens, name, label string, selected, presence, live bool, choose func()) {
	chip := ui.ButtonBase(c).Height(k.TapTarget).Shrink(0).PaddingX(k.BarPadX).Radius(k.ButtonRadius).
		Gap(k.GapSmall).AlignItems(ui.Center).Label(label).Checked(selected)
	if selected || chip.Pressed() {
		chip.Background(k.Hit)
	}
	chip.Children(func() {
		if presence {
			dot := ui.Box(c).Size(k.GapMid, k.GapMid).Radius(k.GapSmall).Shrink(0).AccessHidden(true)
			if live {
				dot.Background(k.AccentInk)
			} else {
				dot.BorderWidth(2 * k.Hairline).BorderColor(k.Muted)
			}
		}
		ui.Text(c, name).FontSize(k.Body).NoWrap()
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
func conversationRow(c *ui.Context, k tokens, o rowOptions) ui.Element {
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
	block := ui.Column(c).FillWidth()
	block.Children(func() {
		row := ui.Row(c).FillWidth().MinHeight(k.Leading + 2*k.RowPadY).AlignItems(ui.Center).
			PaddingY(k.RowPadY).PaddingX(k.PagePadding).Gap(k.RowIconGap).
			Role(ui.RoleButton).Label(label)
		if o.Selected {
			// The open conversation sits on the card's face, the same
			// neutral a selected row has everywhere else; the press goes a
			// step deeper, so a finger on the open row still answers.
			row.Background(k.Surface).Checked(true)
		}
		if row.Pressed() {
			row.Background(k.Hit)
		}
		row.Children(func() {
			conversationTile(c, k, o.Title, o.Tiles, o.Project)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(k.RowGap).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(k.GapSmall).Children(func() {
					lines := 2
					if o.Project {
						lines = 1
					}
					conversationStatusGlyph(c, k, o)
					ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(k.GapSmall).Children(func() {
						ui.Text(c, o.Title).FontSize(k.Title).MaxLines(lines).MinWidth(0).Shrink(1)
						if o.Tag != "" {
							ui.Text(c, o.Tag).FontSize(k.Caption).TextColor(k.Muted).MaxLines(1).
								MaxWidth(k.ListWidth / 4).PaddingX(k.GapSmall).Radius(k.GapSmall).Background(k.Hit)
						}
					})
					if o.Time != "" {
						ui.Text(c, o.Time).FontSize(k.Body).TextColor(k.Muted).NoWrap()
					}
				})
				if o.Subtitle != "" {
					ui.Text(c, o.Subtitle).FontSize(k.Label).TextColor(k.Muted).MaxLines(1)
				}
			})
		})
		if row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			// The line starts where the name does: the page's edge plus the
			// leading visual and its gap, the measured 76 on a 360 DIP phone.
			inset := k.PagePadding + k.Leading + k.RowIconGap
			ui.Box(c).Height(k.Hairline).Background(k.Divider).Margin(0, 0, 0, inset)
		}
	})
	return block
}

func conversationStatusGlyph(c *ui.Context, k tokens, o rowOptions) {
	switch o.Status {
	case "Running", "Stopping…":
		if o.Online {
			ui.Spinner(c).Size(k.Body, k.Body).TextColor(k.AccentInk).Shrink(0).AccessHidden(true)
		}
	case "Awaiting input":
		ui.Icon(c, icon("chat-round-line")).Size(k.Body, k.Body).TextColor(k.AccentInk).Shrink(0).AccessHidden(true)
	case "Failed":
		ui.Icon(c, icon("danger-triangle")).Size(k.Body, k.Body).TextColor(k.Danger).Shrink(0).AccessHidden(true)
	case "Completed":
		ui.Icon(c, icon("check")).Size(k.Body, k.Body).TextColor(k.Muted).Shrink(0).AccessHidden(true)
	}
	if o.Unread {
		ui.Box(c).Size(k.GapMid, k.GapMid).Radius(k.GapSmall).Background(k.AccentInk).Shrink(0).AccessHidden(true)
	}
}

// initial is the character a conversation's tile carries: the first letter of
// its name, upper-cased where the script has case, and a question mark for a
// name that is only space. The tile is decorative; the row names it in words.
func conversationTile(c *ui.Context, k tokens, title string, names []string, project bool) {
	tile := ui.Column(c).Size(k.Leading, k.Leading).Shrink(0).Radius(k.CardRadius).
		AlignItems(ui.Center).Justify(ui.Center).AccessHidden(true)
	if !project || len(names) == 0 {
		tile.Background(tileTone(title)).Children(func() {
			ui.Text(c, initial(title)).FontSize(k.Display).Bold().TextColor(k.TileOn)
		})
		return
	}
	columns := 3
	if len(names) <= 4 {
		columns = 2
	}
	tile.Background(k.Hit).Padding(k.ProjectTileInset).Gap(k.ProjectTileGap).
		AlignItems(ui.Start).Justify(ui.Start).Children(func() {
		side := (k.Leading - 2*k.ProjectTileInset - float32(columns-1)*k.ProjectTileGap) / float32(columns)
		for start := 0; start < len(names); start += columns {
			ui.Row(c).Gap(k.ProjectTileGap).Children(func() {
				for _, name := range names[start:min(start+columns, len(names))] {
					ui.Column(c).Size(side, side).Radius(k.GapSmall / 2).Background(tileTone(name)).
						AlignItems(ui.Center).Justify(ui.Center).Children(func() {
						ui.Text(c, initial(name)).FontSize(k.Caption * 0.8).TextColor(k.TileOn)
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

func messageBubble(c *ui.Context, k tokens, body string) ui.Element {
	line := ui.Row(c).FillWidth().Justify(ui.End)
	var bubble ui.Element
	line.Children(func() {
		bubble = ui.Column(c).MaxWidthPercent(k.BubbleWidth).MaxWidth(k.BubbleMax).
			Background(k.BubbleMine).Border(k.Hairline, k.Divider).Radius(k.BubbleRadius).Padding(k.BubblePad)
		bubble.Children(func() {
			ui.Text(c, body).FontSize(k.Label).TextColor(k.Text)
		})
	})
	return bubble
}

var immediateTranscriptReveal = markdown.Reveal{Unit: markdown.AtOnce, Fade: -1}

func assistantMessage(c *ui.Context, k tokens, body string, streaming bool, openPreview, openFile func(string), loadImage func(string) (ui.ImageSource, error)) ui.Element {
	section := ui.Column(c).FillWidth().MaxWidth(k.TranscriptMeasure)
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
			rendered = markdown.Stream(c, body, options).FillWidth()
		} else {
			rendered = markdown.View(c, body, options).FillWidth()
		}
	})
	return rendered
}

func messageCopyMenu(c *ui.Context, k tokens, body ui.Element, accessible, label string, open *bool, copyMessage func()) {
	body.Role(ui.RoleGroup).Label(accessible).Description(label).Focusable().HasPopup(ui.PopupMenu)
	if body.LongPressed() {
		*open = true
	}
	menu := ui.ContextMenuBase(c, body, open)
	menu.Popup(func(panel ui.Element) {
		panel.Background(k.Card).Radius(k.CardRadius).Padding(k.GapSmall)
		entry := menu.Item().Height(k.TapTarget).PaddingX(k.GapMid).
			Radius(k.ButtonRadius).AlignItems(ui.Center).Gap(k.GapMid).Label(label)
		entry.Children(func() {
			ui.Icon(c, icon("copy")).Size(k.MessageActionIcon, k.MessageActionIcon).
				TextColor(k.Text).AccessHidden(true)
			ui.Text(c, label).FontSize(k.Label).TextColor(k.Text)
		})
		if entry.Clicked() {
			copyMessage()
		}
	})
}

func messageCopyFeedback(c *ui.Context, k tokens, label string, failed, mine bool) {
	color, justify := k.AccentInk, ui.Start
	if failed {
		color = k.Danger
	}
	if mine {
		justify = ui.End
	}
	ui.Row(c).FillWidth().Justify(justify).Children(func() {
		ui.Text(c, label).FontSize(k.Caption).TextColor(color)
	})
}

func replyFooterIcon(c *ui.Context, k tokens, glyph, label string, action func()) {
	button := ui.ButtonBase(c).Size(k.TapTarget, k.TapTarget).
		Radius(k.ButtonRadius).AlignItems(ui.Center).Justify(ui.Center).Label(label)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	button.Children(func() {
		ui.Icon(c, icon(glyph)).Size(k.MessageActionIcon, k.MessageActionIcon).
			TextColor(k.Muted).AccessHidden(true)
	})
	button.OnClick(action)
}

func replyDuration(c *ui.Context, k tokens, label, reading string) {
	ui.Row(c).Shrink(0).AlignItems(ui.Center).Gap(k.GapSmall).Children(func() {
		ui.Icon(c, icon("clock-circle")).Size(k.Caption, k.Caption).TextColor(k.Muted).AccessHidden(true)
		replyReading(c, k, reading).Label(label)
	})
}

func replyReading(c *ui.Context, k tokens, reading string) ui.Element {
	return ui.Text(c, reading).FontSize(k.Caption).FontFeatures("tnum").TextColor(k.Muted).NoWrap().Shrink(0)
}

func replySourceText(c *ui.Context, k tokens, source string) {
	ui.Column(c).FillWidth().Padding(k.PagePadding).Selectable().Children(func() {
		ui.Text(c, source).FillWidth().FontSize(k.Label).TextColor(k.Text)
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
func bottomNav(c *ui.Context, k tokens, items []navItem, selected int, onSelect func(int)) ui.Element {
	_, _, bottom, _ := c.SafeArea()
	bar := ui.Row(c).FillWidth().Shrink(0).Background(k.Page).
		Padding(0, 0, bottom, 0).Margin(0, 0, -bottom, 0).
		BorderWidth(k.Hairline, 0, 0, 0).BorderColor(k.Divider).Role(ui.RoleTabList)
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
			tab := ui.Column(c.Key("nav:" + item.Key)).Grow(1).Basis(0).Height(k.NavHeight).
				AlignItems(ui.Center).Justify(ui.Center).Gap(k.GapSmall).
				Focusable().FocusRing(true).Role(ui.RoleTab).Label(item.Label).AccessSelected(on).
				OnClick(func() {
					if !on && onSelect != nil {
						onSelect(i)
					}
				})
			if tab.Pressed() {
				tab.Background(k.Hit)
			}
			tab.Children(func() {
				if item.Glyph != nil {
					ui.Icon(c, item.Glyph).Size(k.NavIcon, k.NavIcon).TextColor(glyph)
				}
				ui.Text(c, item.Label).FillWidth().FontSize(k.Caption).TextColor(color).
					SingleLine().Ellipsis("…").TextAlign(ui.Center)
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
func fileRow(c *ui.Context, k tokens, o fileRowOptions) ui.Element {
	rowPadY := k.GapMid
	if o.Project {
		k.PagePadding = k.ListPadding
		k.Leading = k.ProjectLeading
		k.Title = k.ProjectTitle
		rowPadY = k.ProjectRowPadding
	}
	name := o.Name
	block := ui.Column(c).FillWidth()
	block.Children(func() {
		row := ui.Row(c).FillWidth().MinHeight(k.RowHeight).AlignItems(ui.Center).
			PaddingY(rowPadY).PaddingX(k.PagePadding).Gap(k.RowIconGap)
		if o.OnClick != nil {
			row.Role(ui.RoleButton).Label(name).Disabled(o.Disabled)
			if row.Pressed() {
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
			ui.Row(c).Width(k.Leading).Shrink(0).Children(func() {
				if o.Directory {
					fileFolder(c, k, o.Project)
					return
				}
				ui.Icon(c, glyph).Size(k.Leading, k.Leading).TextColor(color)
			})
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(k.RowGap).Children(func() {
				ui.Text(c, name).FontSize(k.Title).MaxLines(1)
				if o.Subtitle != "" {
					subtitle := ui.Text(c, o.Subtitle).FontSize(k.Body).TextColor(k.Muted).MaxLines(1)
					if o.Project {
						// Keep the distinguishing directory and its nearest
						// parents when the complete host path does not fit.
						subtitle.SingleLine().TruncateStart()
					}
				}
			})
			if o.Note != "" {
				ui.Text(c, o.Note).FontSize(k.Body).TextColor(k.Muted).NoWrap()
			}
			if o.Directory {
				ui.Text(c, "›").FontSize(k.Title).TextColor(k.Faint).Shrink(0).AccessHidden(true)
			}
		})
		if row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			inset := k.PagePadding + k.Leading + k.RowIconGap
			ui.Box(c).Height(k.Hairline).Background(k.Divider).Margin(0, 0, 0, inset)
		}
	})
	return block
}

func fileFolder(c *ui.Context, k tokens, project bool) {
	ui.Box(c).Size(k.Leading, k.Leading).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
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
func stepRow(c *ui.Context, k tokens, o stepOptions) ui.Element {
	root := ui.Column(c).FillWidth()
	open := ui.Local(root, "open", func() bool { return false })
	color := k.Text
	if o.Failed {
		color = k.Danger
	}
	root.Children(func() {
		parts := ui.CollapsibleBase(c, open)
		height, padding := k.TapTarget, k.RowPadY
		if o.Rail != stepStandalone {
			height, padding = k.ActivityRowHeight, k.ActivityRowPad
		}
		trigger := parts.Trigger.FillWidth().MinHeight(height).AlignItems(ui.Center).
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
			if o.Rail != stepStandalone || o.Motion != stepMotionNone || o.Glyph != nil {
				glyphColor := k.Muted
				if o.Failed {
					glyphColor = color
				}
				ui.Row(c).Width(k.ActivityIconInset + k.ActivityIcon + k.GapMid).Shrink(0).
					PaddingStart(k.ActivityIconInset).AlignItems(ui.Center).AccessHidden(true).Children(func() {
					stepGlyph(c.Key("glyph"), k, o, glyphColor)
				})
			}
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(k.RowGap).Children(func() {
				ui.Row(c).FillWidth().Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
					if o.Label != "" {
						ui.Text(c, o.Label).FontSize(k.Body).TextColor(color).Shrink(0)
					}
					if o.Detail != "" {
						// One line: the object is what a person recognises, and
						// a wrapped command pushes every later row down.
						detail := ui.Text(c, o.Detail).FontSize(k.Body).TextColor(k.Muted).MaxLines(1)
						if o.DetailSuffix == "" {
							detail.Grow(1).Basis(0)
						} else {
							detail.MinWidth(0).Shrink(1)
						}
					}
					if o.DetailSuffix != "" {
						ui.Text(c, o.DetailSuffix).FontSize(k.Body).TextColor(k.Muted).Shrink(0)
					}
				})
				if o.Meta != "" {
					ui.Text(c, o.Meta).FontSize(k.Caption).TextColor(k.Muted).MaxLines(2)
				}
			})
			if o.ResultGlyph != nil {
				ui.Icon(c, o.ResultGlyph).Size(k.ActivityIcon, k.ActivityIcon).TextColor(k.Muted).Shrink(0).AccessHidden(true)
			}
			if o.Body != "" {
				arrow := "›"
				if *open {
					arrow = "⌄"
				}
				ui.Text(c, arrow).FontSize(k.Body).TextColor(k.Muted).Shrink(0)
			}
		})
		if o.Body == "" {
			return
		}
		parts.Panel(func() {
			frame := ui.Column(c).FillWidth()
			if o.Rail != stepStandalone {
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
				ui.Column(c).FillWidth().Background(k.Surface).Radius(k.ButtonRadius).Border(k.Hairline, k.Divider).
					Padding(k.BubblePad).Children(func() {
					ui.Scroll(c).FillWidth().MaxHeight(stepBodyHeight).Children(func() {
						ui.Text(c, o.Body).FontSize(k.Caption).TextColor(color).Selectable()
					})
				})
			})
		})
	})
	return root
}

func paintStepBranch(p *ui.Painter, r ui.Rect, k tokens, ink ui.Color, continues bool) {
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
