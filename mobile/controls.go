package main

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"
)

// This file is the phone's shared looks: the three things a screen puts on the
// glass (an entry in a top bar, an action button, a row of a list) and the one
// thing a conversation is made of (a message bubble). A screen chooses which and
// what it says; how it is drawn comes from tokens (tokens.go).
//
// Every one of them shows two states a finger needs to see: pressed, so a tap
// that landed answers before the screen changes, and disabled, so an action that
// cannot run right now says so instead of doing nothing. The face while pressed
// is Material's state layer and Cupertino's highlighted cell in one: a color
// from the theme, not a second drawing of the button.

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
		color := k.Accent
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
	// Primary is the one action of the screen (Send, Connect): the accent
	// fill. The others sit on the control surface.
	Primary  bool
	Disabled bool
	OnClick  func()
}

// actionButton is the phone's one button: a 44 DIP tap target, the radius of
// the phone's controls, and a face for the rest and the pressed state. Disabled
// draws it at half opacity, drops its click and tells assistive technology, so
// "cannot run right now" is visible before the tap rather than after it.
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

// rowOptions are what a conversation row shows.
type rowOptions struct {
	Title, Subtitle string
	// Separator draws the hairline under it: every row but the last of a list.
	Separator bool
	// Selected marks the conversation the transcript pane is showing. In the
	// wide layout the list never goes away, so the row is the only thing that
	// says which conversation the right-hand pane belongs to.
	Selected bool
	OnClick  func()
}

// conversationRow is one conversation in the list: its name over the model and
// the time it last moved, with the pressed face every tappable row needs and a
// hairline under it that starts where the title does rather than at the screen's
// edge.
//
// The name stops at two lines and the second line at one. Without those caps a
// long name wraps the subtitle onto a second line too, so two rows that say the
// same kind of thing stand at different heights and the list reads as ragged
// (docs/investigations/mobile-visual-2026-12-01/before.md).
func conversationRow(c *ui.Context, k tokens, o rowOptions) ui.Element {
	label := o.Title
	if o.Subtitle != "" {
		// Screen readers read the row as one: its two lines are one thing.
		label += ", " + o.Subtitle
	}
	block := ui.Column(c).FillWidth()
	block.Children(func() {
		row := ui.Row(c).FillWidth().MinHeight(k.TapTarget).AlignItems(ui.Center).
			PaddingY(k.RowPadY).PaddingX(k.PagePadding).Gap(k.Gap).Role(ui.RoleButton).Label(label)
		if o.Selected {
			// The open conversation sits on the control surface, the same
			// neutral face a secondary button has; the press goes a step
			// deeper, so a finger on the open row still answers.
			row.Background(k.Surface).Checked(true)
		}
		if row.Pressed() {
			row.Background(k.Hit)
		}
		row.Children(func() {
			ui.Column(c).Grow(1).Basis(0).Gap(k.RowGap).Children(func() {
				ui.Text(c, o.Title).FontSize(k.Label).MaxLines(2)
				if o.Subtitle != "" {
					ui.Text(c, o.Subtitle).FontSize(k.Caption).TextColor(k.Muted).MaxLines(1)
				}
			})
			if mobile.Current() == mobile.Cupertino {
				ui.Text(c, "›").FontSize(20).TextColor(k.Muted)
			}
		})
		if row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			ui.Box(c).Height(k.Hairline).Background(k.Border).Margin(0, 0, 0, k.PagePadding)
		}
	})
	return block
}

// bubbleOptions are what one message bubble shows.
type bubbleOptions struct {
	Body string
	// Tool is the one-line summary of what the message did, under its text.
	Tool string
	// Mine right-aligns it on the accent tint: the reader sent it.
	Mine bool
}

// messageBubble is one message: a rounded surface between the page and the
// words, on the accent tint when the reader sent it and on the control surface
// when the host did, so who said what reads before the author line does.
//
// It stops at tokens.BubbleMax however wide the window is. Full width, a line on
// a landscape phone runs 2100 px and the eye loses the next line
// (docs/investigations/mobile-visual-2026-12-01/before.md).
func messageBubble(c *ui.Context, k tokens, o bubbleOptions) ui.Element {
	face, justify := k.BubbleTheir, ui.Start
	if o.Mine {
		face, justify = k.BubbleMine, ui.End
	}
	line := ui.Row(c).FillWidth().Justify(justify)
	line.Children(func() {
		bubble := ui.Column(c).MaxWidth(k.BubbleMax).Background(face).Radius(k.BubbleRadius).
			Padding(k.BubblePad).Gap(k.BubbleGap)
		bubble.Children(func() {
			if o.Body != "" {
				ui.Text(c, o.Body).FontSize(k.Body).Selectable()
			}
			if o.Tool != "" {
				// The theme's own text, not its muted gray: a caption on a
				// tinted face has to be read, not merely noticed.
				ui.Text(c, o.Tool).FontSize(k.Caption).TextColor(k.Text)
			}
		})
	})
	return line
}

// navItem is one destination of the phone's bottom navigation. Key is the
// destination's identity, not its label: the label is in the interface's
// language and changes under the reader's finger, while the element has to stay
// the same element across that change.
type navItem struct {
	Key   string
	Label string
}

// keyboardInset is the window's bottom inset from which the system's keyboard is
// up rather than its own bar. The framework's bottom bar judges it the same way
// (mobile/bars.go, keyboardAtLeast).
const keyboardInset = 120

// bottomNav is the phone's three destinations across the bottom of the window:
// one tap target each, the chosen one in the accent color and marked as chosen
// for assistive technology.
//
// It keeps the two obligations a bar at the bottom of a phone has
// (mobile.BottomBar): it stands above the system's own bar through the window's
// bottom inset, and it gives the keyboard the room instead of sitting under it.
// It is made to shrink so the screen above it keeps the rest of the height.
func bottomNav(c *ui.Context, k tokens, items []navItem, selected int, onSelect func(int)) ui.Element {
	_, _, bottom, _ := c.SafeArea()
	bar := ui.Row(c).FillWidth().Shrink(0).Background(c.Theme().Background).
		Padding(0, 0, bottom, 0).Margin(0, 0, -bottom, 0).
		BorderWidth(k.Hairline, 0, 0, 0).BorderColor(k.Border).Role(ui.RoleTabList)
	if bottom >= keyboardInset {
		return bar.Hidden(true)
	}
	bar.Children(func() {
		for i, item := range items {
			i, item := i, item
			on := i == selected
			color := k.Muted
			if on {
				color = k.Accent
			}
			tab := ui.Column(c.Key("nav:" + item.Key)).Grow(1).Basis(0).Height(k.NavHeight).
				AlignItems(ui.Center).Justify(ui.Center).
				Role(ui.RoleTab).Label(item.Label).AccessSelected(on)
			if tab.Pressed() {
				tab.Background(k.Hit)
			}
			tab.Children(func() {
				ui.Text(c, item.Label).FontSize(k.Body).TextColor(color)
			})
			if tab.Clicked() && !on && onSelect != nil {
				onSelect(i)
			}
		}
	})
	return bar
}

// fileRowOptions are what one entry of a working directory shows.
type fileRowOptions struct {
	// Name is the entry's own name, not its path: at 360 DIP a path takes the
	// whole line, and the name is what a person recognises.
	Name string
	// Directory marks a folder, which the tab opens. A file is not opened in
	// this version, so its row carries no tap.
	Directory bool
	// Note is the already translated remark at the row's end, as "changed".
	// Empty shows none. The protocol carries no modification time, so this is
	// as much as the host can say about a file's state.
	Note      string
	Separator bool
	OnClick   func()
}

// fileRow is one entry of the conversation's working directory under the Files
// tab. It wears the conversation row's face — same height, same padding, same
// hairline starting at the name — so the phone's two lists read as one list.
func fileRow(c *ui.Context, k tokens, o fileRowOptions) ui.Element {
	name := o.Name
	if o.Directory {
		name += "/"
	}
	block := ui.Column(c).FillWidth()
	block.Children(func() {
		row := ui.Row(c).FillWidth().MinHeight(k.TapTarget).AlignItems(ui.Center).
			PaddingY(k.RowPadY).PaddingX(k.PagePadding).Gap(k.Gap)
		if o.Directory {
			row.Role(ui.RoleButton).Label(name)
			if row.Pressed() {
				row.Background(k.Hit)
			}
		} else {
			row.Role(ui.RoleText).Label(name)
		}
		row.Children(func() {
			ui.Text(c, name).FontSize(k.Body).Grow(1).MaxLines(1)
			if o.Note != "" {
				ui.Text(c, o.Note).FontSize(k.Caption).TextColor(k.Muted).NoWrap()
			}
		})
		if o.Directory && row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			ui.Box(c).Height(k.Hairline).Background(k.Border).Margin(0, 0, 0, k.PagePadding)
		}
	})
	return block
}
