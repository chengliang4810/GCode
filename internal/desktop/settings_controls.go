package desktop

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func textButton(c *ui.Context, label string) ui.Element {
	return designsystem.TextButton(c, label, designsystem.ButtonPlain)
}

func workflowArtifactTag(c *ui.Context, label string) ui.Element {
	button := designsystem.Button(c, label, designsystem.ButtonPlain).MaxWidth(250).MaxWidthPercent(100).MinWidth(0)
	if !button.Hovered() && !button.Pressed() {
		button.Background(c.Theme().Surface)
	}
	return button.Children(func() {
		icon(c, "document", design.Controls().IconSize)
		title := ui.Text(c, label).MinWidth(0).SingleLine().Ellipsis("…")
		ui.TooltipWhenTruncated(button, title, label)
	})
}

func compactTextButton(c *ui.Context, label string) ui.Element {
	s := design.Controls()
	return designsystem.TextButton(c, label, designsystem.ButtonPlain).Padding(s.ButtonPaddingY, s.CompactButtonPaddingX)
}

func primaryButton(c *ui.Context, label string) ui.Element {
	return designsystem.TextButton(c, label, designsystem.ButtonPrimary)
}

func secondaryButton(c *ui.Context, label string) ui.Element {
	return designsystem.TextButton(c, label, designsystem.ButtonSecondary)
}

func controlScopeChoice(c *ui.Context, label string, selected bool, active ui.Color) ui.Element {
	button := designsystem.Button(c, label, designsystem.ButtonSecondary)
	if selected {
		button.Background(active)
	}
	return button
}

func dangerButton(c *ui.Context, label string) ui.Element {
	return designsystem.TextButton(c, label, designsystem.ButtonDanger)
}

func buttonWithIcon(c *ui.Context, label, name string, variant designsystem.ButtonVariant) ui.Element {
	return designsystem.Button(c, label, variant).Children(func() {
		icon(c, name, design.Controls().IconSize)
		ui.Text(c, label).SingleLine()
	})
}

func controlIconButton(c *ui.Context, label string) ui.Element {
	return controlIconButtonVariant(c, label, designsystem.ButtonPlain)
}

func controlIconButtonVariant(c *ui.Context, label string, variant designsystem.ButtonVariant) ui.Element {
	s := design.Controls()
	// Toolbar hit targets are logical pixels; text scaling must not outgrow
	// the shell's caption slots. The glyph still follows the UI font scale.
	size := s.IconButtonSize
	return designsystem.Button(c, label, variant).MinHeight(0).Size(size, size).Padding(0).Tooltip(label)
}

func iconButton(c *ui.Context, name, label string) ui.Element {
	return controlIconButton(c, label).
		Children(func() { icon(c, name, design.Controls().IconSize) })
}

// windowCloseButton is the title bar's close control wherever the window
// hides its native buttons. It shares the 28px target, 16px glyph and radius
// of the title bar's other icon buttons, and adds the system's red close
// treatment on hover and press.
func windowCloseButton(c *ui.Context, label string) ui.Element {
	return controlIconButtonVariant(c, label, designsystem.ButtonCaptionClose).
		Children(func() { icon(c, "caption-close", design.Controls().IconSize) })
}

func inlineIconButtonBase(c *ui.Context, label string) ui.Element {
	return designsystem.InlineIconButton(c, label)
}

func inlineIconButton(c *ui.Context, name, label string) ui.Element {
	return inlineIconButtonBase(c, label).
		Children(func() { icon(c, name, design.Controls().IconSize) })
}

func userMessageActionIcon(c *ui.Context, name string) {
	icon(c, name, design.Controls().UserMessageActionIconSize)
}

func chipDismissButton(c *ui.Context, label string) ui.Element {
	size := design.Controls().ChipDismissSize
	return controlIconButton(c, label).Size(size, size).
		Children(func() { icon(c, "close", design.Controls().IconSize) })
}

func attachmentDismissButton(c *ui.Context, label string) ui.Element {
	size := design.Controls().AttachmentDismissSize
	return controlIconButton(c, label).Size(size, size).
		Children(func() { icon(c, "close", design.Controls().IconSize) })
}

func disclosureIconButton(c *ui.Context, name, label string) ui.Element {
	s := design.Controls()
	return controlIconButton(c, label).Size(s.DisclosureWidth, s.DisclosureHeight).
		Children(func() { icon(c, name, s.IconSize) })
}

// Attached trays use the existing shared toolbar buttons and theme. Only the
// wide disclosure and task rows need their own shared layout definitions.
func controlAttachedToggle(c *ui.Context, label string) ui.Element {
	s, t := design.AttachedPanels(), c.Theme()
	button := ui.ButtonBase(c).Label(label).Height(max(s.Height-s.Overlap-2, design.TextSize(c, design.TextSmall)*1.5)).
		Padding(0, s.RowPaddingX).Radius(design.Controls().ButtonRadius).Gap(8).AlignItems(ui.Center).Justify(ui.Start).
		TextColor(t.Text).FontSize(design.TextSize(c, design.TextSmall))
	if button.Hovered() || button.FocusVisible() {
		button.Background(t.SurfaceHover)
	}
	return button
}

func controlTodoRow(c *ui.Context, status string) ui.Element {
	s, t := design.AttachedPanels(), c.Theme()
	row := ui.Row(c).FillWidth().MinHeight(s.RowMinHeight).Padding(s.RowPaddingY, s.RowPaddingX).
		Gap(8).AlignItems(ui.Start).FontSize(design.TextSize(c, design.TextBase)).TextColor(t.TextMuted)
	if status == "completed" {
		row.TextColor(t.TextMuted.Alpha(.65))
	} else if status == "in_progress" {
		row.TextColor(t.Text).FontWeight(500)
	}
	return row
}

// The native effect fades the actual subtree pixels, preserving transparent
// surfaces, hit testing and accessibility. A background gradient cannot do so.
var scrollFadeShader = sync.OnceValue(func() *shader.Shader {
	return shader.MustCompile(`package main
var Bands vec2
func ColorEffect(pos vec2, color vec4) vec4 {
 alpha:=float(1)
 if Bands.x>0 { alpha*=clamp(pos.y/Bands.x,0,1) }
 if Bands.y>0 { alpha*=clamp((rectSize().y-pos.y)/Bands.y,0,1) }
 return color*alpha
}`)
})

type scrollEdgeFade struct {
	scroll *ui.ScrollState
	band   float32
}

func (scrollEdgeFade) EffectMargin() ui.Point { return ui.Point{} }

func (f scrollEdgeFade) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	bands := [2]float32{min(max(f.scroll.Y, 0), f.band), min(max(f.scroll.MaxY-f.scroll.Y, 0), f.band)}
	scrollFadeShader().Effect(shader.Options{Uniforms: map[string]any{"Bands": bands}}).PaintEffect(p, box, content, inset)
}

func controlTodoScroll(c *ui.Context, scroll *ui.ScrollState, maxHeight float32) ui.Element {
	return ui.Scroll(c).TrackScroll(scroll).FillWidth().MaxHeight(maxHeight).
		Effect(scrollEdgeFade{scroll: scroll, band: design.AttachedPanels().FadeBand})
}

func controlTodoGlyph(c *ui.Context, status string, live, animate bool, colors [3]ui.Color) {
	t := c.Theme()
	ui.Box(c).Width(design.AttachedPanels().GlyphSize).Height(design.TextSize(c, design.TextBase) * 1.5).Shrink(0).Center().Children(func() {
		switch {
		case status == "completed":
			ui.Row(c).TextColor(t.Success).Children(func() { icon(c, "check", 12) })
		case status == "waiting":
			icon(c, "clock-circle", 12)
		case status == "in_progress" && live:
			cell := design.AttachedPanels().MiniCellSize
			phase := float32(c.Now().UnixNano()%int64(750*time.Millisecond)) / float32(750*time.Millisecond)
			ui.Column(c).Gap(cell / 2).Children(func() {
				ring := [3][2]int{{0, 1}, {5, 2}, {4, 3}}
				for row := range 3 {
					ui.Row(c).Gap(cell / 2).Children(func() {
						for col := range 2 {
							opacity := float32(.6)
							if animate {
								t := effortFract(phase + float32(ring[row][col])/6)
								switch {
								case t < .45:
									opacity = 1 - .9*t/.45
								case t < .92:
									opacity = .1
								default:
									opacity = .1 + .9*(t-.92)/.08
								}
							}
							ui.Box(c).Size(cell, cell).Radius(cell / 2).Background(colors[row]).Opacity(opacity)
						}
					})
				}
			})
			if animate {
				c.After(time.Second / 30)
			}
		default:
			ring := ui.Box(c).Size(10, 10).Radius(5).Border(1, t.TextMuted.Alpha(.7)).Center()
			if status == "in_progress" {
				ring.BorderColor(t.Accent).Children(func() { ui.Box(c).Size(4, 4).Radius(2).Background(t.Accent) })
			}
		}
	})
}

// The canvas target keeps a compact glyph slot beside an independent picker.
// Replacing that slot with an action must not move the project name.
func controlComposerTargetGroup(c *ui.Context) ui.Element {
	s := design.Controls()
	return ui.Row(c).Role(ui.RoleGroup).Padding(s.ComposerTargetPaddingY, s.ComposerTargetPaddingX).
		Radius(s.ComposerTargetRadius).Gap(s.ComposerTargetGap).AlignItems(ui.Center)
}

func controlComposerTargetPicker(c *ui.Context, label string) ui.Element {
	s := design.Controls()
	return ui.ButtonBase(c).Padding(0).Radius(s.ComposerTargetRadius).
		Gap(s.ComposerTargetGap).AlignItems(ui.Center).Label(label)
}

func controlComposerTargetClear(c *ui.Context, label string) ui.Element {
	s := design.Controls()
	return ui.ButtonBase(c).MinHeight(0).Size(s.ComposerTargetIconSize, s.ComposerTargetIconSize).
		Padding(0).Radius(s.ComposerTargetIconSize / 2).Center().TextColor(c.Theme().TextMuted).
		Label(label).Tooltip(label).Children(func() { icon(c, "dismiss-circle", s.ComposerTargetIconSize) })
}

// Composer footer choices share one muted, compact treatment.
func styleComposerFooterControl(c *ui.Context, row ui.Element, open bool) ui.Element {
	s, t := design.Controls(), c.Theme()
	row.Height(max(s.ComposerFooterHeight, design.TextSize(c, s.FontSize)*1.5)).
		Padding(0, s.ComposerFooterPaddingX).Gap(s.ComposerFooterGap).Radius(s.ButtonRadius).
		AlignItems(ui.Center).FontSize(design.TextSize(c, s.FontSize)).FontWeight(500).
		TextColor(t.TextMuted.Alpha(.7)).FocusRing(true)
	if open || row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	return row
}

func controlComposerFooterTrigger(c *ui.Context, glyph, text, label string, open bool) ui.Element {
	row := styleComposerFooterControl(c, ui.ButtonBase(c), open).
		MinWidth(0).MaxWidth(280).Shrink(1).Label(label).Value(text)
	row.Children(func() {
		size := design.Controls().ComposerFooterIconSize
		icon(c, glyph, size)
		ui.Text(c, text).MinWidth(0).Shrink(1).SingleLine()
		icon(c, "alt-arrow-down", size)
	})
	return row
}

func controlComposerFooterCopyBranch(c *ui.Context, branch string) ui.Element {
	label := tr(c, "Copy branch")
	button := styleComposerFooterControl(c, ui.ButtonBase(c), false).
		MinWidth(0).Shrink(1).Label(label).Value(branch)
	button.Tooltip(label + ": " + branch)
	button.Children(func() {
		icon(c, "git-branch", design.Controls().ComposerFooterIconSize)
		ui.Text(c, branch).MinWidth(0).Shrink(1).SingleLine()
	})
	return button
}

func controlComposerFooterCheckbox(c *ui.Context, checked *bool, label string) ui.Element {
	row := styleComposerFooterControl(c, ui.CheckboxBase(c, checked), false).Label(label)
	on := *checked
	row.Children(func() {
		s := design.Controls()
		box := ui.Box(c).Size(s.ComposerFooterIconSize, s.ComposerFooterIconSize).Shrink(0).
			Radius(s.ComposerFooterCheckboxRadius).Border(s.BorderWidth, c.Theme().TextMuted.Alpha(.7)).Center()
		if on {
			box.Children(func() { icon(c, "check", s.ComposerFooterIconSize*.8) })
		}
		ui.Text(c, label).SingleLine()
	})
	return row
}

func updateIconButton(c *ui.Context, label string) ui.Element {
	s, t := design.Controls(), c.Theme()
	return controlIconButton(c, label).Children(func() {
		size := s.IconSize
		ui.Box(c).Size(size, size).Radius(size/2).Border(s.BorderWidth, t.Text).
			Center().Children(func() { icon(c, "arrow-up", size*.75) })
	})
}

// controlReorderRow makes the whole row a drag source, matching the sidebar
// where a conversation row itself is dragged. Pressing the row keeps the
// keyboard focus so dragging never submits an inline draft.
func controlReorderRow(c *ui.Context, row ui.Element, value any, disabled bool) ui.Element {
	if disabled {
		return row
	}
	row = row.KeepFocus()
	row.Drag(value)
	if row.Dragging() {
		row.Opacity(0.4)
	}
	return row
}

func usageIconButton(c *ui.Context, label string) ui.Element {
	t := c.Theme()
	return controlIconButton(c, label).Children(func() {
		size := design.Controls().IconSize
		ui.Box(c).Size(size, size).Draw(func(p *ui.Painter, r ui.Rect) {
			for i, height := range []float32{.45, .85, .6} {
				p.Fill(ui.Rect{X: r.X + r.W*(.16+float32(i)*.3), Y: r.Y + r.H*(1-height),
					W: r.W * .08, H: r.H * height}, t.Text, r.W*.04)
			}
		})
	})
}

// controlReorderTarget decorates a row with an insertion indicator and reports
// a typed drop. The caller validates the list scope and persists the move.
func controlReorderTarget[T any](c *ui.Context, row ui.Element, accepts func(T) bool) (value T, after, dropped bool) {
	_, y, _ := row.PointerPosition()
	after = y >= row.Bounds().H/2
	if dragging, over := ui.DragOver[T](row); over && accepts(dragging) {
		color, width := c.Theme().Accent, design.Controls().ReorderIndicatorWidth
		bottom := after
		row.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if bottom {
				r.Y += r.H - width
			}
			r.H = width
			p.Fill(r, color, 0)
		})
	}
	value, dropped = ui.Drop[T](row)
	return value, after, dropped && accepts(value)
}

// A secret field uses the same input and accessory icon sizes as other fields.
// The accessory keeps input focus, so revealing a draft cannot trigger a save.
func controlSecretInput(c *ui.Context, value *string, show, canToggle bool, input func(ui.Element), toggle func()) {
	s := design.Controls()
	ui.Row(c).FillWidth().Gap(s.ButtonGap).AlignItems(ui.Center).Children(func() {
		e := designsystem.TextInput(c.Key("value"), value).Grow(1).MinWidth(0)
		if !show {
			e.Password()
		}
		input(e)
		name, label := "eye", "Show API key"
		if show {
			name, label = "eye-closed", "Hide API key"
		}
		iconButton(c.Key("reveal"), name, tr(c, label)).KeepFocus().Disabled(!canToggle).OnClick(toggle)
	})
}

func controlMenuButton(c *ui.Context, label string, build func(*ui.Menu)) ui.Element {
	return designsystem.SelectTrigger(c, ui.ButtonBase(c)).Label(label).Menu(build).Children(func() {
		ui.Text(c, label).Grow(1).MinWidth(0).SingleLine()
		icon(c, "alt-arrow-down", 13)
	})
}

// Menu search shares the form typography and spacing without an inner border.
func controlMenuSearch(c *ui.Context, value *string, label string) ui.Element {
	s := design.Controls()
	var input ui.Element
	ui.Row(c).FillWidth().Shrink(0).
		Height(max(s.InputHeight, design.TextSize(c, s.FontSize)*1.5+s.InputPaddingY*2)).
		Padding(0, s.OptionPaddingX).Gap(s.ButtonGap).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(s.IconSize, s.IconSize).TextColor(c.Theme().TextMuted).
			Children(func() { icon(c, "magnifer", s.IconSize) })
		input = ui.TextInputBase(c.Key("search"), value).Grow(1).MinWidth(0).
			Label(label).Placeholder(label).PlaceholderColor(c.Theme().TextMuted).
			FontSize(design.TextSize(c, s.FontSize)).LineHeight(1.5)
	})
	return input
}

func controlProjectMenuRow(c *ui.Context, label, glyph string, selected, navigating bool) ui.Element {
	s := design.Controls()
	return designsystem.PromptChoice(c, navigating).MinHeight(
		max(s.NavigationHeight, design.TextSize(c, s.FontSize)*1.5+s.ButtonPaddingY*2)).
		FillWidth().Role(ui.RoleMenuItem).Label(label).Checked(selected).Children(func() {
		icon(c, glyph, s.IconSize)
		ui.Text(c, label).SingleLine().Grow(1).MinWidth(0)
		ui.Box(c).Size(s.IconSize, s.IconSize).Children(func() {
			if selected {
				icon(c.Key("selected"), "check", s.IconSize)
			}
		})
	})
}

func controlMenuDivider(c *ui.Context) ui.Element {
	s := design.Controls()
	return ui.Box(c).AlignSelf(ui.Stretch).Height(s.BorderWidth).Shrink(0).
		Margin(s.PopupPadding, s.OptionPaddingX).Background(c.Theme().Border)
}

func controlActivityStopButton(c *ui.Context, label string) ui.Element {
	size := design.Controls().InlineIconButtonSize
	return controlIconButton(c, label).Size(size, size).Shrink(0).TextColor(c.Theme().TextMuted).
		Children(func() { icon(c, "stop", design.Controls().IconSize) })
}

func (a *App) controlSessionActivityGroup(c *ui.Context, label string, count int) ui.Element {
	size := design.Controls().IconSize
	row := designsystem.RowButton(c).FillWidth().Label(tr(c, label))
	return row.Gap(design.Controls().ButtonGap).Children(func() {
		ui.Box(c).Size(size, size).Shrink(0).Radius(size/2).
			Border(design.Controls().BorderWidth, a.palette.Muted).TextColor(a.palette.Muted).
			Children(func() { icon(c, "check", size) })
		ui.Text(c, tr(c, label)).SingleLine().Grow(1).MinWidth(0).
			FontSize(design.TextSize(c, design.TextBase))
		ui.Text(c, fmt.Sprint(count)).TextColor(a.palette.Muted).
			FontSize(design.TextSize(c, design.TextBase))
		ui.Box(c).Size(size, size).Shrink(0).TextColor(a.palette.Muted).
			Children(func() { icon(c, "alt-arrow-right", size) })
	})
}

func (a *App) controlSessionActivity(c *ui.Context, title, status, duration string) ui.Element {
	color := a.palette.Muted
	switch status {
	case "Running":
		color = a.palette.Accent
	case "Awaiting input":
		color = a.palette.Warning
	case "Completed":
		color = a.palette.Success
	case "Failed":
		color = a.palette.Danger
	}
	return designsystem.RowButton(c).FillWidth().Label(title).
		Gap(design.Controls().ButtonGap).Children(func() {
		size := design.Controls().IconSize
		ui.Box(c).Size(size, size).Shrink(0).TextColor(color).Label(tr(c, status)).Tooltip(tr(c, status)).Children(func() {
			if status == "Running" {
				ui.Spinner(c).Size(size, size).TextColor(color)
				return
			}
			glyph := "clock-circle"
			switch status {
			case "Awaiting input":
				glyph = "chat-round-line"
			case "Completed":
				glyph = "check"
			case "Failed":
				glyph = "close-circle"
			case "Stopped", "Ended":
				glyph = "stop"
			}
			icon(c, glyph, size)
		})
		label := ui.Text(c, title).SingleLine().Grow(1).MinWidth(0).
			FontSize(design.TextSize(c, design.TextBase))
		ui.TooltipWhenTruncated(label, label, title)
		ui.Text(c, duration).SingleLine().Shrink(0).
			TextColor(a.palette.Muted).FontSize(design.TextSize(c, design.TextSmall)).FontFeatures("tnum")
	})
}

func controlProviderLogoButton(c *ui.Context, label string) ui.Element {
	return controlIconButton(c, label).Center()
}

func controlProviderLogoChoice(c *ui.Context, label string, selected bool) ui.Element {
	size := design.Controls().ResourceIconSize
	button := controlIconButton(c, label).Size(size, size).Center()
	if selected {
		button.Background(c.Theme().SurfacePressed).Border(design.Controls().BorderWidth, c.Theme().Accent)
	}
	return button
}

func controlQuestionOption(c *ui.Context, option contracts.QuestionOption, number int, selected, multi bool) ui.Element {
	s := design.Controls()
	theme := c.Theme()
	muted := theme.TextMuted
	button := designsystem.RowButton(c).Selected(selected).FillWidth().Label(option.Label).Gap(s.ButtonGap)
	if selected {
		muted = theme.AccentText
	}
	return button.Children(func() {
		radius := s.ButtonRadius / 2
		if !multi {
			radius = s.IconSize / 2
		}
		ui.Box(c).Size(s.IconSize, s.IconSize).Shrink(0).Radius(radius).
			Border(s.BorderWidth, muted).Center().TextColor(muted).Children(func() {
			if selected && multi {
				icon(c, "check", s.IconSize)
			} else if selected {
				dot := s.IconSize / 2
				ui.Box(c).Size(dot, dot).Radius(dot / 2).Background(muted)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(design.Controls().ButtonGap).Children(func() {
			ui.Text(c, option.Label).FontWeight(500)
			if option.Description != "" {
				ui.Text(c, option.Description).FontSize(design.TextSize(c, design.TextSmall)).TextColor(muted)
			}
			if option.Preview != "" {
				ui.Text(c, option.Preview).FontSize(design.TextSize(c, design.TextSmall)).Selectable()
			}
		})
		ui.Text(c, fmt.Sprint(number)).FontSize(design.TextSize(c, design.TextSmall)).TextColor(muted).Shrink(0)
	})
}

func controlNavButton(c *ui.Context, label string, selected bool) ui.Element {
	return controlNavButtonVariant(c, label, selected, false)
}

// controlNavButtonNatural keeps the shared navigation surface and focus
// behavior while allowing a scaled label to wrap and grow the row naturally.
// The regular controlNavButton remains fixed to its existing single-line
// geometry for callers whose labels are known to fit.
func controlNavButtonNatural(c *ui.Context, label string, selected bool) ui.Element {
	return controlNavButtonVariant(c, label, selected, true)
}

func controlNavButtonVariant(c *ui.Context, label string, selected, naturalHeight bool) ui.Element {
	s := design.Controls()
	b := ui.ButtonBase(c)
	height := max(s.NavigationHeight, design.TextSize(c, s.FontSize)*1.5)
	if naturalHeight {
		b.MinHeight(height).LineHeight(1.5)
	} else {
		b.Height(height)
	}
	b.Padding(0, s.NavigationPaddingX).
		Gap(s.NavigationGap).Radius(s.InputRadius).
		FontSize(design.TextSize(c, s.FontSize)).Label(label).AlignItems(ui.Center).Justify(ui.Start)
	if selected {
		b.Background(c.Theme().SurfacePressed)
	} else if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

func controlSidebarRow(c *ui.Context, label string, selected bool) ui.Element {
	return styleSidebarRow(c, ui.ButtonBase(c), label, selected)
}

func styleSidebarRow(c *ui.Context, b ui.Element, label string, selected bool) ui.Element {
	s := design.Sidebar()
	b.Label(label).FillWidth().MinWidth(0).
		Height(max(s.RowHeight, design.TextSize(c, design.TextBase)*1.5+8)).
		Padding(0, s.RowPaddingX).Gap(8).Radius(s.RowRadius).
		FontSize(design.TextSize(c, design.TextBase)).FontWeight(400).LineHeight(1.5).
		AlignItems(ui.Center).Justify(ui.Start).TextColor(c.Theme().Text)
	if selected {
		b.Background(c.Theme().SurfacePressed)
	} else if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

func controlSidebarProjectRow(c *ui.Context, label string, selected, offline bool) ui.Element {
	row := styleSidebarRow(c, ui.Row(c), label, selected).Role(ui.RoleGroup).TextColor(c.Theme().TextMuted)
	if offline {
		row.Opacity(.5)
	}
	return row
}

func controlSidebarProjectToggle(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase(c).Label(label).Grow(1).MinWidth(0).FillHeight().
		Gap(design.Controls().ButtonGap).AlignItems(ui.Center).Justify(ui.Start)
}

func controlSidebarMoreRow(c *ui.Context, label string) ui.Element {
	return controlSidebarRow(c, label, false).
		Padding(0, design.Sidebar().ConversationTextInset).
		Background(ui.Transparent).TextColor(c.Theme().TextMuted)
}

func controlSidebarEmptyRow(c *ui.Context, label string) ui.Element {
	return ui.Text(c, label).FontSize(design.TextSize(c, design.TextBase)).
		LineHeight(1.5).TextColor(c.Theme().TextMuted).
		Padding(8, design.Sidebar().ConversationTextInset)
}

// Sidebar rows render one fixed compact line; details live in the hover card.
type sidebarConversationStyle struct {
	Selected bool
}

func controlSidebarConversationRow(c *ui.Context, label string, style sidebarConversationStyle) ui.Element {
	height := design.Sidebar().RowHeight +
		max(0, design.TextSize(c, design.TextBase)-design.TextBase)*1.5
	// Keep the shared row's center alignment: the content row is as tall as
	// the row itself, so stretching it would pin it under the top padding
	// and read low.
	return controlSidebarRow(c, label, style.Selected).Height(height).Padding(4, design.Sidebar().RowPaddingX).
		Justify(ui.Start)
}

// Sidebar rows reveal their full context in one shared hover card: the title
// plus icon-labelled lines for chat count, location, branch and time.
type sidebarHoverInfo struct {
	Icon, Text string
	Mono       bool
}

func controlSidebarHoverCard(c *ui.Context, title string, infos []sidebarHoverInfo) ui.Element {
	card := ui.Column(c).MinWidth(180).MaxWidth(300).Gap(6).Padding(12, 14).Radius(10).
		Background(c.Theme().Surface).Border(1, c.Theme().Border)
	card.Children(func() {
		ui.Text(c, title).FillWidth().Wrap().FontSize(design.TextSize(c, design.TextBase)).FontWeight(500)
		for _, info := range infos {
			line := info
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				if line.Icon != "" {
					icon(c, line.Icon, 13)
				}
				text := ui.Text(c, line.Text).SingleLine().FontSize(design.TextSize(c, design.TextSmall)).TextColor(c.Theme().TextMuted)
				if line.Mono {
					text.Font("Geist Mono")
				}
			})
		}
	})
	return card
}

func controlMessageRailTick(c *ui.Context, label string, active bool) ui.Element {
	s, theme := design.MessageRail(), c.Theme()
	button := ui.ButtonBase(c).Label(label).Checked(active).
		Size(s.Width, s.SlotHeight).Justify(ui.Start).AlignItems(ui.Center)
	width, color := s.MarkWidth, theme.Text.Alpha(.16)
	if active || button.Hovered() || button.FocusVisible() {
		color = theme.Text.Alpha(.8)
	}
	if button.Hovered() || button.FocusVisible() {
		width = s.HoverWidth
	}
	button.Draw(func(p *ui.Painter, bounds ui.Rect) {
		p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + (bounds.H-s.MarkHeight)/2, W: width, H: s.MarkHeight}, color, s.MarkHeight/2)
	})
	return button
}

func controlMessageRailPreview(c *ui.Context, prompt, reply, count string) ui.Element {
	s := design.MessageRail()
	card := ui.Column(c).Role(ui.RoleGroup).Width(s.PreviewWidth).Padding(s.PreviewPadding).Gap(s.PreviewGap).
		Radius(s.PreviewRadius).Background(c.Theme().Surface).Border(design.Controls().BorderWidth, c.Theme().Border)
	card.Children(func() {
		ui.Text(c, prompt).FontSize(design.TextSize(c, design.TextSmall)).TextColor(c.Theme().Text).FillWidth()
		if reply != "" {
			ui.Text(c, reply).FontSize(design.TextSize(c, design.TextSmall)).TextColor(c.Theme().TextMuted).FillWidth()
		}
		if count != "" {
			ui.Text(c, count).FontSize(design.TextSize(c, design.TextSmall)).TextColor(c.Theme().TextMuted)
		}
	})
	return card
}

func controlSidebarHeading(c *ui.Context, label string) ui.Element {
	s := design.Sidebar()
	b := ui.ButtonBase(c).Label(label).MinWidth(0).Grow(1).
		MinHeight(s.HeaderHeight).Padding(0, s.RowPaddingX).Gap(4).
		FontSize(design.TextSize(c, design.TextBase)).FontWeight(500).
		LineHeight(1.5).TextColor(c.Theme().TextMuted.Alpha(.75)).
		AlignItems(ui.Center).Justify(ui.Start)
	if b.Hovered() || b.Focused() {
		b.TextColor(c.Theme().Text)
	}
	return b
}

func controlTileButton(c *ui.Context, selected bool) ui.Element {
	s := design.Controls()
	b := ui.ButtonBase(c).Padding(s.TilePadding).Radius(s.TileRadius).
		Border(1, c.Theme().Border).Justify(ui.Start)
	if selected {
		b.BorderColor(c.Theme().Accent).Background(c.Theme().SurfacePressed)
	} else if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

func controlPreviewButton(c *ui.Context, label string) ui.Element {
	return ui.ButtonBase(c).Padding(0).Radius(design.Controls().TileRadius).
		Label(label).AlignItems(ui.Start).Justify(ui.Start)
}

func controlColorSwatch(c *ui.Context, label string, color ui.Color, selected bool) ui.Element {
	size := design.Controls().SwatchSize
	b := ui.ButtonBase(c).Size(size, size).Radius(size / 2).Background(color).Label(label).Tooltip(label)
	if selected {
		b.Border(2, c.Theme().Text)
	}
	return b
}

func controlResourceAvatar(c *ui.Context, glyph string) ui.Element {
	s := design.Controls()
	return ui.Box(c).Size(s.ResourceIconSize, s.ResourceIconSize).
		Shrink(0).Radius(s.TileRadius).Center().
		Background(c.Theme().Surface).TextColor(c.Theme().TextMuted).Children(func() {
		icon(c, glyph, s.IconSize)
	})
}

func controlResourceCard(c *ui.Context, title string) ui.Element {
	s, t := design.Controls(), c.Theme()
	return ui.Column(c).Role(ui.RoleGroup).Label(title).FillWidth().MinWidth(0).
		Padding(s.ResourceCardPadding).Gap(s.ResourceCardGap).Radius(s.ResourceCardRadius).
		Border(s.BorderWidth, t.Border).Background(t.Surface)
}

func controlResourceMember(c *ui.Context, name, role string) ui.Element {
	s, t := design.Controls(), c.Theme()
	return ui.Row(c).Role(ui.RoleGroup).Label(name).MinWidth(0).AlignItems(ui.Center).
		Padding(s.TilePadding).Gap(s.ResourceCardGap).Radius(s.TileRadius).
		Background(t.SurfaceHover).Children(func() {
		controlInitialAvatar(c, name)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FillWidth().Wrap().FontWeight(600)
			ui.Text(c, role).FillWidth().Wrap().
				FontSize(design.TextSize(c, design.TextCaption)).TextColor(t.TextMuted)
		})
	})
}

func controlInitialAvatar(c *ui.Context, name string) {
	s, t := design.Controls(), c.Theme()
	size := s.ResourceIconSize
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 2).
		Background(t.Accent.Alpha(.18).Over(t.SurfaceHover)).
		Center().AccessHidden(true).Children(func() {
		initial, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
		if initial == utf8.RuneError {
			icon(c, "bot", s.IconSize)
			return
		}
		ui.Text(c, string(unicode.ToUpper(initial))).FontSize(design.TextSize(c, design.TextLarge)).
			FontWeight(600).TextColor(t.Text)
	})
}

func controlResourceNameWithTag(c *ui.Context, name, tag string) {
	ui.Row(c).FillWidth().Wrap().Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, name).MinWidth(0).Wrap().FontWeight(500)
		controlResourceBadge(c, tag)
	})
}

func controlResourceBadge(c *ui.Context, label string) ui.Element {
	s := design.Controls()
	return ui.Text(c, label).SingleLine().MinWidth(0).FontSize(design.TextSize(c, design.TextSmall)).
		Padding(s.BadgePaddingY, s.BadgePaddingX).
		Radius(s.OptionRadius).Background(c.Theme().SurfaceHover).TextColor(c.Theme().TextMuted)
}

// controlMetricButton takes the reading in parts: each part is its own text
// element, so the shared gap divides them instead of an inline separator.
func controlMetricButton(c *ui.Context, glyph, label string, reading []string, open bool) ui.Element {
	s, t := design.Metrics(), c.Theme()
	b := ui.ButtonBase(c).MinHeight(s.Height).Padding(s.PaddingY, s.PaddingX).
		Radius(s.Radius).Gap(s.Gap).AlignItems(ui.Center).MinWidth(0).Shrink(1).
		TextColor(t.TextMuted).FontSize(design.TextSize(c, design.TextSmall)).Label(label)
	if open || b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Pressed() {
		b.Background(t.SurfacePressed)
	}
	return b.Children(func() {
		icon(c, glyph, s.IconSize)
		for _, part := range reading {
			ui.Text(c, part).SingleLine().MinWidth(0).FontFeatures("tnum")
		}
	})
}

func controlMetricPanel(c *ui.Context, label string) ui.Element {
	s := design.Metrics()
	return ui.Column(c).FillWidth().Padding(s.PanelPadding).Gap(s.RowGap).Label(label)
}

func controlMetricHeading(c *ui.Context, glyph, title, value string) {
	ui.Row(c).FillWidth().Gap(design.Metrics().Gap).AlignItems(ui.Center).Children(func() {
		icon(c, glyph, design.Controls().IconSize)
		ui.Text(c, title).FontSize(design.TextSize(c, design.TextBase)).FontWeight(500)
		ui.Spacer(c).Grow(1).MinWidth(0)
		ui.Text(c, value).FontSize(design.TextSize(c, design.TextBase)).TextAlign(ui.End).MinWidth(0).FontFeatures("tnum")
	})
	ui.Box(c).FillWidth().Height(design.Controls().BorderWidth).Background(c.Theme().Border)
}

// controlMetricField takes one value per element so a provider and its model
// stay separate texts divided by the shared gap.
func controlMetricField(c *ui.Context, label string, values ...string) ui.Element {
	joined := strings.Join(values, ", ")
	return ui.Row(c).FillWidth().Gap(design.Controls().ButtonGap).Label(label + ": " + joined).Children(func() {
		ui.Text(c, label).FontSize(design.TextSize(c, design.TextSmall)).TextColor(c.Theme().TextMuted).Shrink(0)
		for i, value := range values {
			text := ui.Text(c, value).MinWidth(0).SingleLine().FontSize(design.TextSize(c, design.TextBase)).Selectable().FontFeatures("tnum")
			ui.TooltipWhenTruncated(text, text, value)
			if i == len(values)-1 {
				text = text.Grow(1).TextAlign(ui.End)
			} else {
				text = text.Shrink(0)
			}
		}
	})
}

// controlDiffStats keeps per-edit line counts legible beside a shrinking path.
func controlDiffStats(c *ui.Context, additions, deletions int) ui.Element {
	t := c.Theme()
	return ui.Row(c).Label(fmt.Sprintf("+%d -%d", additions, deletions)).
		Gap(design.Controls().ButtonGap).Shrink(0).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf("+%d", additions)).SingleLine().
			FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(t.Success).FontFeatures("tnum")
		ui.Text(c, fmt.Sprintf("-%d", deletions)).SingleLine().
			FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(design.ReadableOn(t.Danger, t.Background)).FontFeatures("tnum")
	})
}

// controlEffortSwatch previews a reasoning-slider preset: three equal stops
// in one small capsule, as the reference appearance select shows them.
func controlEffortSwatch(c *ui.Context, palette design.EffortPalette) ui.Element {
	s := design.Controls()
	swatch := ui.Box(c).Width(s.GradientSwatchWidth).Height(s.GradientSwatchHeight).
		Shrink(0).Radius(s.GradientSwatchHeight/2).Border(s.BorderWidth, c.Theme().Border).Clip()
	swatch.Children(func() {
		ui.Row(c).Fill().Children(func() {
			for _, color := range palette.Colors {
				ui.Box(c).Grow(1).FillHeight().Background(color)
			}
		})
	})
	return swatch
}

// controlIndicatorPreview shows one activity indicator at the shared size, as
// the working rows draw it in front of a running tool group, for the appearance
// setting's choices. It is decoration beside the choice's own text, which
// names it, so assistive technology skips it.
func (a *App) controlIndicatorPreview(c *ui.Context, name string) ui.Element {
	return a.activityIndicator(c, name, "", a.palette.Muted).AccessHidden(true)
}

func controlAccentSwatch(c *ui.Context, label string, palette design.Tokens, selected, gradient bool) ui.Element {
	b := controlColorSwatch(c, label, palette.Accent, selected)
	if gradient {
		b.Draw(func(p *ui.Painter, r ui.Rect) {
			p.FillGradient(r, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
				{Color: palette.Glyph[0], At: 0},
				{Color: palette.Glyph[1], At: .5},
				{Color: palette.Glyph[2], At: 1},
			}}, r.H/2)
		})
	}
	return b
}

func controlCodeButton(c *ui.Context, label, font string) ui.Element {
	return designsystem.Button(c, label, designsystem.ButtonPlain).Font(font).FontSize(design.TextSize(c, design.TextXL)).
		Children(func() { ui.Text(c, label).SingleLine() })
}

// controlSwitch resolves desktop appearance; the shared component owns drawing.
func (a *App) controlSwitch(c *ui.Context, value *bool, label string, disabled bool, change func(bool)) ui.Element {
	appearance := a.state.Settings.Appearance
	frost := a.palette.Frosted || strings.EqualFold(appearance.Surface, "Frosted")
	if strings.EqualFold(appearance.Surface, "Opaque") {
		frost = false
	}
	return designsystem.Switch(c, value, label, disabled, change, designsystem.SwitchAppearance{
		Palette:      a.palette,
		ReduceMotion: appearance.ReduceMotion || strings.EqualFold(appearance.MotionPreference, "system") && c.Preferences().ReduceMotion,
		Frosted:      frost,
	})
}

// controlIslandCard is the dark companion's full-width navigation target.
func controlIslandCard(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c).Label(label).Padding(design.IslandCardPadding).Radius(design.IslandCardRadius).
		Border(1, c.Theme().Border).Background(c.Theme().Surface).Justify(ui.Start)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	return b
}

func controlIslandCompact(c *ui.Context, label string) ui.Element {
	b := ui.ButtonBase(c).Label(label).Fill().Padding(0, 12).Radius(0, 0, design.IslandRadius(false), design.IslandRadius(false)).
		TextColor(c.Theme().Text).Justify(ui.Center)
	if b.Hovered() {
		b.Background(c.Theme().Surface)
	}
	return b
}

// controlStopButton shares the composer stop action across the desktop.
func (a *App) controlStopButton(c *ui.Context, label string) ui.Element {
	size := design.Controls().IconButtonSize
	colors := composerActionInk(a, composerStop)
	return ui.ButtonBase(c).Label(label).Tooltip(label).Size(size, size).Radius(size / 2).
		Shrink(0).Background(colors.tint).Center().Children(func() {
		ui.Box(c).Size(11, 11).Radius(3).Background(colors.ink)
	})
}

// controlToast uses semantic colors and icons so meaning does not rely on color.
func controlToast(c *ui.Context, kind toastKind, message string) ui.Element {
	t := c.Theme()
	color, glyph := t.Accent, "info-circle"
	role := ui.RoleStatus
	switch kind {
	case toastSuccess:
		color, glyph = t.Success, "check"
	case toastWarning:
		color, glyph, role = t.Warning, "danger-triangle", ui.RoleAlert
	case toastError:
		color, glyph, role = t.Danger, "close-circle", ui.RoleAlert
	}
	row := ui.Row(c).Role(role).Label(message).Padding(10, 14).Gap(8).AlignItems(ui.Center).
		Radius(10).Background(color.Alpha(.08).Over(t.Surface)).Border(1, color.Alpha(.4).Over(t.Border))
	row.Children(func() {
		ui.Icon(c, assets.Icon(glyph)).Size(16, 16).Shrink(0).TextColor(color)
		ui.Text(c, message).MinWidth(0).Shrink(1).TextColor(t.Text)
	})
	return row
}

func controlTeamChatLink(c *ui.Context, label string) ui.Element {
	return designsystem.Button(c, label, designsystem.ButtonPlain).TextColor(c.Theme().Accent).
		Children(func() {
			ui.Text(c, label).SingleLine()
			icon(c, "arrow-right", design.Controls().IconSize)
		})
}

func controlTeamMessageBubble(c *ui.Context, own bool, message string) {
	theme := c.Theme()
	background := theme.SurfaceHover
	if own {
		background = theme.Accent.Alpha(.23).Over(theme.Surface)
	}
	ui.Box(c).MaxWidthPercent(100).MinWidth(0).Radius(design.PanelRadius).
		Padding(design.SpaceSM, design.SpaceMD).Background(background).Children(func() {
		ui.Text(c, message).MinWidth(0).Wrap().TextColor(theme.Text)
	})
}

func controlTeamComposer(c *ui.Context) ui.Element {
	s, theme := design.Controls(), c.Theme()
	return ui.Column(c).FillWidth().MinWidth(0).Clip().Radius(s.InputRadius).
		Background(theme.Surface).Border(s.BorderWidth, theme.Border)
}

func controlTeamRecipient(c *ui.Context, recipient string) ui.Element {
	return designsystem.Button(c, recipient, designsystem.ButtonPlain).Children(func() {
		ui.Text(c, recipient).MinWidth(0).SingleLine().Ellipsis("…")
		icon(c, "alt-arrow-down", design.Controls().IconSize)
	})
}
