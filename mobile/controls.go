package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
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
		ui.Row(c).Height(barHeight).AlignItems(ui.Center).PaddingX(k.GapSmall).Gap(k.GapSmall).Children(func() {
			ui.Row(c).AlignItems(ui.Center).MinWidth(k.TapTarget).Children(func() {
				if o.Leading != nil {
					o.Leading()
				}
			})
			ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, o.Title).FontSize(k.Display).FontWeight(600).MaxLines(1).Role(ui.RoleHeading).Level(1)
			})
			ui.Row(c).AlignItems(ui.Center).Justify(ui.End).MinWidth(k.TapTarget).Children(func() {
				if o.Trailing != nil {
					o.Trailing()
				}
			})
		})
	})
	return bar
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
	Label, Value string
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
	row := ui.Row(c).FillWidth().MinHeight(k.RowHeight).AlignItems(ui.Center).
		PaddingX(k.CardPadX).Gap(k.RowIconGap)
	if o.OnClick != nil {
		role := ui.RoleButton
		if o.Radio {
			role = ui.RoleRadio
		}
		row.Role(role).Label(o.Label).Checked(o.Radio && o.Chosen)
		if row.Pressed() {
			row.Background(k.Hit)
		}
	}
	row.Disabled(o.Disabled)
	row.Children(func() {
		ui.Row(c).Width(k.RowIcon).Shrink(0).Children(func() {
			if o.Glyph != nil {
				ui.Icon(c, o.Glyph).Size(k.RowIcon, k.RowIcon).TextColor(color)
			}
		})
		ui.Text(c, o.Label).FontSize(k.Title).TextColor(color).Grow(1).Basis(0).MaxLines(1)
		if o.Value != "" {
			ui.Text(c, o.Value).FontSize(k.Title).TextColor(k.Muted).NoWrap()
		}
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

// cardField is one labelled input inside a card. ui.Field names the input for
// assistive technology and puts the label above it; the description under it is
// the short guidance the field needs (the address's shape, when a code is
// needed).
func cardField(c *ui.Context, k tokens, label, description string, value *string, placeholder string) ui.Element {
	return ui.Field(c, label, func() {
		ui.TextInput(c, value).FillWidth().Placeholder(placeholder)
	}).Description(description).Padding(k.GapMid, k.CardPadX, k.GapMid, k.CardPadX)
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
				ui.Text(c, o.Label).FontSize(k.Title).TextColor(k.AccentOn)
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
	Glyph *ui.SVG
	// Heading is the one line at Title in Muted, Detail the sentence under it
	// at Body in Faint, and Note a last caption: a notice that belongs to the
	// page rather than to the empty state's own words.
	Heading, Detail, Note string
	// Action is the page's one action, or nil when there is nothing to do
	// from here.
	Action *actionOptions
}

// emptyState is the reference's empty page: a 72 DIP rounded square in the
// Muted gray with a white glyph on it, the heading, the detail and the primary
// action, centered in the room the page has above the navigation. The block is
// centered rather than pinned under the bar: the reference's 01-conversations
// puts it at the middle of the content area, and a mark at the top with a
// screenful of nothing under it would read as a page that failed to load.
func emptyState(c *ui.Context, k tokens, o emptyOptions) ui.Element {
	wrap := ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).
		Padding(k.PagePadding).Gap(k.Section)
	wrap.Children(func() {
		mark := ui.Column(c).Width(k.EmptyMark).Height(k.EmptyMark).Shrink(0).
			Radius(k.EmptyRadius).Background(k.Muted).AlignItems(ui.Center).Justify(ui.Center)
		mark.Children(func() {
			if o.Glyph != nil {
				ui.Icon(c, o.Glyph).Size(k.EmptyGlyph, k.EmptyGlyph).TextColor(k.Card)
			}
		})
		ui.Column(c).AlignItems(ui.Center).MaxWidth(300).Gap(k.GapMid).Children(func() {
			ui.Text(c, o.Heading).FontSize(k.Title).TextColor(k.Muted).TextAlign(ui.Center)
			if o.Detail != "" {
				ui.Text(c, o.Detail).FontSize(k.Body).TextColor(k.Faint).TextAlign(ui.Center)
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

// rowOptions are what a conversation row shows.
type rowOptions struct {
	Title, Subtitle string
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
	label := o.Title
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
			tile := ui.Column(c).Width(k.Leading).Height(k.Leading).Shrink(0).
				Radius(k.CardRadius).Background(tileTone(o.Title)).
				AlignItems(ui.Center).Justify(ui.Center).AccessHidden(true)
			tile.Children(func() {
				ui.Text(c, initial(o.Title)).FontSize(k.Display).Bold().TextColor(k.AccentOn)
			})
			ui.Column(c).Grow(1).Basis(0).Gap(k.RowGap).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Start).Gap(k.GapSmall).Children(func() {
					ui.Text(c, o.Title).FontSize(k.Display).MaxLines(2).Grow(1).Basis(0)
					if o.Time != "" {
						ui.Text(c, o.Time).FontSize(k.Label).TextColor(k.Muted).NoWrap()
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

// initial is the character a conversation's tile carries: the first letter of
// its name, upper-cased where the script has case, and a question mark for a
// name that is only space. The tile is decorative; the row names it in words.
func initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// bubbleOptions are what one message bubble shows.
type bubbleOptions struct {
	Body string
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
		})
	})
	return line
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
				Role(ui.RoleTab).Label(item.Label).AccessSelected(on)
			if tab.Pressed() {
				tab.Background(k.Hit)
			}
			tab.Children(func() {
				if item.Glyph != nil {
					ui.Icon(c, item.Glyph).Size(k.NavIcon, k.NavIcon).TextColor(glyph)
				}
				ui.Text(c, item.Label).FontSize(k.Caption).TextColor(color)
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
	// Directory marks a folder, which the tab opens and which wears the
	// Files tab's blue. A file is not opened in this version, so its row
	// carries no tap.
	Directory bool
	// Note is the already translated remark at the row's end, as "changed".
	// Empty shows none. The protocol carries no modification time, so this is
	// as much as the host can say about a file's state.
	Note      string
	Separator bool
	OnClick   func()
}

// fileRow is one entry of the conversation's working directory under the Files
// tab: a 48 DIP leading visual (the reference's folder, or the file's own kind),
// the name at Display, the note at its end and a chevron for a folder that
// opens. It wears the conversation row's measure — the same 16 at the edge, the
// same 12 to the name, the same hairline starting at the name — so the phone's
// two lists read as one list.
func fileRow(c *ui.Context, k tokens, o fileRowOptions) ui.Element {
	name := o.Name
	if o.Directory {
		name += "/"
	}
	block := ui.Column(c).FillWidth()
	block.Children(func() {
		row := ui.Row(c).FillWidth().MinHeight(k.RowHeight).AlignItems(ui.Center).
			PaddingY(k.GapMid).PaddingX(k.PagePadding).Gap(k.RowIconGap)
		if o.Directory {
			row.Role(ui.RoleButton).Label(name)
			if row.Pressed() {
				row.Background(k.Hit)
			}
		} else {
			row.Role(ui.RoleText).Label(name)
		}
		row.Children(func() {
			glyph, color := fileGlyph(o.Name), k.Muted
			if o.Directory {
				glyph, color = icon("folder"), k.Folder
			}
			ui.Row(c).Width(k.Leading).Shrink(0).Children(func() {
				ui.Icon(c, glyph).Size(k.Leading, k.Leading).TextColor(color)
			})
			ui.Text(c, name).FontSize(k.Display).Grow(1).Basis(0).MaxLines(1)
			if o.Note != "" {
				ui.Text(c, o.Note).FontSize(k.Body).TextColor(k.Muted).NoWrap()
			}
			if o.Directory {
				ui.Text(c, "›").FontSize(k.Title).TextColor(k.Faint).Shrink(0).AccessHidden(true)
			}
		})
		if o.Directory && row.Clicked() && o.OnClick != nil {
			o.OnClick()
		}
		if o.Separator {
			inset := k.PagePadding + k.Leading + k.RowIconGap
			ui.Box(c).Height(k.Hairline).Background(k.Divider).Margin(0, 0, 0, inset)
		}
	})
	return block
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
	// Meta is the second line: how the step ended, how long it took, how much
	// it changed. At 360 DIP the first line has no room for any of it.
	Meta string
	// Failed paints the line in the danger ink.
	Failed bool
	// Body is what the row unfolds into. Empty means the row has nothing to
	// show and takes no tap.
	Body string
	// Accessible is the whole row as one sentence, including what the short
	// line left out.
	Accessible string
}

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
// This is the phone's shape for what the desktop keeps inside a foldable
// activity group (docs/investigations/mobile-baocode-2026-12-01/survey.md §3):
// at 360 DIP a group header costs a tap before the first line is readable, and
// one turn on a phone holds three or four steps, so the group is the screen
// itself.
func stepRow(c *ui.Context, k tokens, o stepOptions) ui.Element {
	root := ui.Column(c).FillWidth()
	open := ui.Local(root, "open", func() bool { return false })
	color := k.Text
	if o.Failed {
		color = k.Danger
	}
	root.Children(func() {
		parts := ui.CollapsibleBase(c, open)
		trigger := parts.Trigger.FillWidth().MinHeight(k.TapTarget).AlignItems(ui.Center).
			PaddingY(k.RowPadY).Label(o.Accessible)
		if trigger.Pressed() {
			trigger.Background(k.Hit)
		}
		trigger.Children(func() {
			ui.Column(c).Grow(1).Basis(0).Gap(k.RowGap).Children(func() {
				ui.Row(c).FillWidth().Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
					if o.Label != "" {
						ui.Text(c, o.Label).FontSize(k.Body).TextColor(color).Shrink(0)
					}
					if o.Detail != "" {
						// One line: the object is what a person recognises, and
						// a wrapped command pushes every later row down.
						ui.Text(c, o.Detail).FontSize(k.Body).TextColor(k.Muted).
							MaxLines(1).Grow(1).Basis(0)
					}
				})
				if o.Meta != "" {
					ui.Text(c, o.Meta).FontSize(k.Caption).TextColor(k.Muted).MaxLines(2)
				}
			})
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
			ui.Column(c).FillWidth().Background(k.Surface).Radius(k.ButtonRadius).
				Padding(k.BubblePad).Children(func() {
				ui.Scroll(c).FillWidth().MaxHeight(stepBodyHeight).Children(func() {
					ui.Text(c, o.Body).FontSize(k.Caption).TextColor(color).Selectable()
				})
			})
		})
	})
	return root
}
