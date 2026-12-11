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
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

func textButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonPlain)
}

func workflowArtifactTag(label string) ui.Element {
	button := designsystem.Button(label, designsystem.ButtonPlain).MaxWidth(250).MaxWidthPercent(100).MinWidth(0)
	if !button.Hovered() && !button.Pressed() {
		button.Background(mygostyle.Palette.Surface)
	}
	return button.Children(func() {
		icon("document", design.Controls().IconSize)
		title := ui.Text(label).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"))
		// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
		ui.TooltipWhenTruncated(button, title, label)
	})
}

func compactTextButton(label string) ui.Element {
	s := design.Controls()
	return designsystem.TextButton(label, designsystem.ButtonPlain).Padding(s.ButtonPaddingY, s.CompactButtonPaddingX)
}

func primaryButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonPrimary)
}

func secondaryButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonSecondary)
}

func controlScopeChoice(label string, selected bool, active mygostyle.Color) ui.Element {
	button := designsystem.Button(label, designsystem.ButtonSecondary)
	if selected {
		button.Background(active)
	}
	return button
}

func dangerButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonDanger)
}

func buttonWithIcon(label, name string, variant designsystem.ButtonVariant) ui.Element {
	return designsystem.Button(label, variant).Children(func() {
		icon(name, design.Controls().IconSize)
		ui.Text(label).Style(mygostyle.SingleLine(true))
	})
}

func controlIconButton(label string) ui.Element {
	return controlIconButtonVariant(label, designsystem.ButtonPlain)
}

func controlIconButtonVariant(label string, variant designsystem.ButtonVariant) ui.Element {
	s := design.Controls()
	// Toolbar hit targets are logical pixels; text scaling must not outgrow
	// the shell's caption slots. The glyph still follows the UI font scale.
	size := s.IconButtonSize
	return designsystem.Button(label, variant).MinHeight(0).Size(size, size).Padding(0).Tooltip(label)
}

func iconButton(name, label string) ui.Element {
	return controlIconButton(label).
		Children(func() { icon(name, design.Controls().IconSize) })
}

// windowCloseButton is the title bar's close control wherever the window
// hides its native buttons. It shares the 28px target, 16px glyph and radius
// of the title bar's other icon buttons, and adds the system's red close
// treatment on hover and press.
func windowCloseButton(label string) ui.Element {
	return controlIconButtonVariant(label, designsystem.ButtonCaptionClose).
		Children(func() { icon("caption-close", design.Controls().IconSize) })
}

func inlineIconButtonBase(label string) ui.Element {
	return designsystem.InlineIconButton(label)
}

func inlineIconButton(name, label string) ui.Element {
	return inlineIconButtonBase(label).
		Children(func() { icon(name, design.Controls().IconSize) })
}

func userMessageActionIcon(name string) {
	icon(name, design.Controls().UserMessageActionIconSize)
}

func chipDismissButton(label string) ui.Element {
	size := design.Controls().ChipDismissSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size)).
		Children(func() { icon("close", design.Controls().IconSize) })
}

func attachmentDismissButton(label string) ui.Element {
	size := design.Controls().AttachmentDismissSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size)).
		Children(func() { icon("close", design.Controls().IconSize) })
}

func disclosureIconButton(name, label string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Size(s.DisclosureWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlIconButton(label).Style(mygostyle.Width(s.DisclosureWidth), mygostyle.Height(s.DisclosureHeight)).
		Children(func() { icon(name, s.IconSize) })
}

// Attached trays use the existing shared toolbar buttons and theme. Only the
// wide disclosure and task rows need their own shared layout definitions.
func controlAttachedToggle(label string) ui.Element {
	c := ui.Current()
	s, t := design.AttachedPanels(), c.Theme()
	// TODO(mygo 1.0): .Height(max(s.Height-s.Overlap-2, design.TextSize(design.TextSmall)*1.5)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.RowPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(design.Controls().ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Label(label).Style(mygostyle.Height(max(s.Height-s.Overlap-2, design.TextSize(design.TextSmall)*1.5)), mygostyle.Padding(0, s.RowPaddingX), mygostyle.Radius(design.Controls().ButtonRadius), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start), mygostyle.TextColor(mygostyle.Palette.
		Text), mygostyle.FontSize(design.TextSize(design.TextSmall)))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() || button.FocusVisible() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(mygostyle.Palette.SurfaceHover)
	}
	return button
}

func controlTodoRow(status string) ui.Element {
	c := ui.Current()
	s, t := design.AttachedPanels(), c.Theme()
	// TODO(mygo 1.0): .MinHeight(s.RowMinHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.RowPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(s.RowMinHeight), mygostyle.Padding(s.RowPaddingY, s.RowPaddingX), mygostyle.Gap(8), mygostyle.Align(mygostyle.Start), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.TextColor(mygostyle.Palette.
		TextMuted))
	if status == "completed" {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		row.TextColor(mygostyle.Palette.TextMuted.Alpha(.65))
	} else if status == "in_progress" {
		// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		row.TextColor(mygostyle.Palette.Text).FontWeight(500)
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

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
type scrollEdgeFade struct {
	scroll *ui.ScrollState
	band   float32
}

func (scrollEdgeFade) EffectMargin() ui.Point { return ui.Point{} }

func (f scrollEdgeFade) PaintEffect(p *ui.Painter, box ui.Rect, content *ui.Bitmap, inset ui.Point) {
	bands := [2]float32{min(max(f.scroll.Y, 0), f.band), min(max(f.scroll.MaxY-f.scroll.Y, 0), f.band)}
	scrollFadeShader().Effect(shader.Options{Uniforms: map[string]any{"Bands": bands}}).PaintEffect(p, box, content, inset)
}

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
func controlTodoScroll(scroll *ui.ScrollState, maxHeight float32) ui.Element {
	return ui.ScrollView().TrackScroll(scroll).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(maxHeight)).
		Effect(scrollEdgeFade{scroll: scroll, band: design.AttachedPanels().FadeBand})
}

func controlTodoGlyph(status string, live, animate bool, colors [3]mygostyle.Color) {
	c := ui.Current()
	// TODO(mygo 1.0): .Width(design.AttachedPanels().GlyphSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(design.AttachedPanels().GlyphSize), mygostyle.Height(design.TextSize(design.TextBase)*1.5), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		switch {
		case status == "completed":
			ui.Row().Style(mygostyle.TextColor(mygostyle.Palette.Success)).Children(func() { icon("check", 12) })
		case status == "waiting":
			icon("clock-circle", 12)
		case status == "in_progress" && live:
			cell := design.AttachedPanels().MiniCellSize
			phase := float32(c.Now().UnixNano()%int64(750*time.Millisecond)) / float32(750*time.Millisecond)
			// TODO(mygo 1.0): .Gap(cell / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(mygostyle.Gap(cell / 2)).Children(func() {
				ring := [3][2]int{{0, 1}, {5, 2}, {4, 3}}
				for row := range 3 {
					// TODO(mygo 1.0): .Gap(cell / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Row().Style(mygostyle.Gap(cell / 2)).Children(func() {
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
							// TODO(mygo 1.0): .Size(cell) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Radius(cell / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							// TODO(mygo 1.0): .Background(colors[row]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Box().Style(mygostyle.Width(cell), mygostyle.Height(cell), mygostyle.Radius(cell/2), mygostyle.Background(colors[row]), mygostyle.Opacity(opacity))
						}
					})
				}
			})
			if animate {
				// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
				c.After(time.Second / 30)
			}
		default:
			// TODO(mygo 1.0): .Border(mygostyle.Palette.TextMuted.Alpha(.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ring := ui.Box().Style(mygostyle.Width(10), mygostyle.Height(10), mygostyle.Radius(5), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
			if status == "in_progress" {
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				ring.BorderColor(mygostyle.Palette.Accent).Children(func() {
					ui.Box().Style(mygostyle.Width(4), mygostyle.Height(4), mygostyle.Radius(2), mygostyle.Background(mygostyle.Palette.Accent))
				})
			}
		}
	})
}

// The canvas target keeps a compact glyph slot beside an independent picker.
// Replacing that slot with an action must not move the project name.
func controlComposerTargetGroup() ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Padding(s.ComposerTargetPaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ComposerTargetRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ComposerTargetGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Role(ui.RoleGroup).Style(mygostyle.Padding(s.ComposerTargetPaddingY, s.ComposerTargetPaddingX), mygostyle.Radius(s.ComposerTargetRadius), mygostyle.Gap(s.ComposerTargetGap), mygostyle.Align(mygostyle.Center))
}

func controlComposerTargetPicker(label string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Radius(s.ComposerTargetRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ComposerTargetGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.ButtonBase().Style(mygostyle.Padding(0), mygostyle.Radius(s.ComposerTargetRadius), mygostyle.Gap(s.ComposerTargetGap), mygostyle.Align(mygostyle.Center)).Label(label)
}

func controlComposerTargetClear(label string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Size(s.ComposerTargetIconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ComposerTargetIconSize / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.ButtonBase().Style(mygostyle.MinHeight(0), mygostyle.Width(s.ComposerTargetIconSize), mygostyle.Height(s.ComposerTargetIconSize), mygostyle.Padding(0), mygostyle.Radius(s.ComposerTargetIconSize/2), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.TextColor(mygostyle.Palette.
		TextMuted)).
		Label(label).Tooltip(label).Children(func() { icon("dismiss-circle", s.ComposerTargetIconSize) })
}

// Composer footer choices share one muted, compact treatment.
func styleComposerFooterControl(row ui.Element, open bool) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	row.Height(max(s.ComposerFooterHeight, design.TextSize(s.FontSize)*1.5)).
		Padding(0, s.ComposerFooterPaddingX).Gap(s.ComposerFooterGap).Radius(s.ButtonRadius).
		AlignItems(mygostyle.Center).FontSize(design.TextSize(s.FontSize)).FontWeight(500).
		TextColor(mygostyle.Palette.TextMuted.Alpha(.7)).FocusRing(true)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if open || row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(mygostyle.Palette.SurfaceHover)
	}
	return row
}

func controlComposerFooterTrigger(glyph, text, label string, open bool) ui.Element {
	row := styleComposerFooterControl(ui.ButtonBase(), open).
		Style(mygostyle.MinWidth(0), mygostyle.MaxWidth(280), mygostyle.Shrink(1)).Label(label).Value(text)
	row.Children(func() {
		size := design.Controls().ComposerFooterIconSize
		icon(glyph, size)
		ui.Text(text).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.SingleLine(true))
		icon("alt-arrow-down", size)
	})
	return row
}

func controlComposerFooterCopyBranch(branch string) ui.Element {
	label := tr("Copy branch")
	button := styleComposerFooterControl(ui.ButtonBase(), false).
		Style(mygostyle.MinWidth(0), mygostyle.Shrink(1)).Label(label).Value(branch)
	button.Tooltip(label + ": " + branch)
	button.Children(func() {
		icon("git-branch", design.Controls().ComposerFooterIconSize)
		ui.Text(branch).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.SingleLine(true))
	})
	return button
}

func controlComposerFooterCheckbox(checked *bool, label string) ui.Element {
	row := styleComposerFooterControl(ui.CheckboxBase(checked), false).Label(label)
	on := *checked
	row.Children(func() {
		s := design.Controls()
		// TODO(mygo 1.0): .Size(s.ComposerFooterIconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(s.ComposerFooterCheckboxRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		box := ui.Box().Style(mygostyle.Width(s.ComposerFooterIconSize), mygostyle.Height(s.ComposerFooterIconSize), mygostyle.NoShrink(true), mygostyle.Radius(s.ComposerFooterCheckboxRadius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
			TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
		if on {
			box.Children(func() { icon("check", s.ComposerFooterIconSize*.8) })
		}
		ui.Text(label).Style(mygostyle.SingleLine(true))
	})
	return row
}

func updateIconButton(label string) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	return controlIconButton(label).Children(func() {
		size := s.IconSize
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.Text), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() { icon("arrow-up", size*.75) })
	})
}

// controlReorderRow makes the whole row a drag source, matching the sidebar
// where a conversation row itself is dragged. Pressing the row keeps the
// keyboard focus so dragging never submits an inline draft.
func controlReorderRow(row ui.Element, value any, disabled bool) ui.Element {
	if disabled {
		return row
	}
	row = row.KeepFocus()
	row.Drag(value)
	// TODO(mygo 1.0): Dragging() is gone: use .OnDragging(func(bool) { … })
	if row.Dragging() {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		row.Style(ui.LiveOpacity(0.4))
	}
	return row
}

func usageIconButton(label string) ui.Element {
	return controlIconButton(label).Children(func() {
		size := design.Controls().IconSize
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size)).Draw(func(p *ui.Painter, r ui.Rect) {
			for i, height := range []float32{.45, .85, .6} {
				p.Fill(ui.Rect{X: r.X + r.W*(.16+float32(i)*.3), Y: r.Y + r.H*(1-height),
					W: r.W * .08, H: r.H * height}, mygostyle.Palette.Text, r.W*.04)
			}
		})
	})
}

// controlReorderTarget decorates a row with an insertion indicator and reports
// a typed drop. The caller validates the list scope and persists the move.
func controlReorderTarget[T any](row ui.Element, accepts func(T) bool) (value T, after, dropped bool) {
	// TODO(mygo 1.0): PointerPosition is gone: .OnPointerMove(func(x, y float32) { … }), or X and Y of .OnPointer's ui.PointerEvent
	_, y, _ := row.PointerPosition()
	after = y >= row.Bounds().H/2
	// TODO(mygo 1.0): ui.DragOver is gone: use el.OnDragOver(func(v T, over bool) { … })
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if dragging, over := ui.DragOver[T](row); over && accepts(dragging) {
		color, width := mygostyle.Palette.Accent, design.Controls().ReorderIndicatorWidth
		bottom := after
		row.DrawOver(func(p *ui.Painter, r ui.Rect) {
			if bottom {
				r.Y += r.H - width
			}
			r.H = width
			p.Fill(r, color, 0)
		})
	}
	// TODO(mygo 1.0): ui.Drop is gone: use el.OnDrop(func(v T, at ui.Point) { … })
	value, dropped = ui.Drop[T](row)
	return value, after, dropped && accepts(value)
}

// A secret field uses the same input and accessory icon sizes as other fields.
// The accessory keeps input focus, so revealing a draft cannot trigger a save.
func controlSecretInput(value *string, show, canToggle bool, input func(ui.Element), toggle func()) {
	c := ui.Current()
	s := design.Controls()
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(s.ButtonGap), mygostyle.Align(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		e := designsystem.TextInput(c.Key("value"), value).Grow(1).MinWidth(0)
		if !show {
			e.Password()
		}
		input(e)
		name, label := "eye", "Show API key"
		if show {
			name, label = "eye-closed", "Hide API key"
		}
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton(name, tr(label)).KeepFocus().Disabled(!canToggle).OnClick(toggle)
	})
}

func controlMenuButton(label string, build func(*ui.Menu)) ui.Element {
	return designsystem.SelectTrigger(ui.ButtonBase()).Label(label).Menu(build).Children(func() {
		ui.Text(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
}

// Menu search shares the form typography and spacing without an inner border.
func controlMenuSearch(value *string, label string) ui.Element {
	s := design.Controls()
	var input ui.Element
	// TODO(mygo 1.0): .Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.OptionPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)), mygostyle.Padding(0, s.OptionPaddingX), mygostyle.Gap(s.ButtonGap), mygostyle.Align(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): .Size(s.IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize), mygostyle.TextColor(mygostyle.Palette.TextMuted)).
			Children(func() { icon("magnifer", s.IconSize) })
		// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input = ui.TextInputBase(value).
			Placeholder(label).Key("search").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.PlaceholderColor(mygostyle.Palette.
			TextMuted), mygostyle.FontSize(design.TextSize(s.FontSize)), mygostyle.LineHeight(1.5)).Label(label)

	})
	return input
}

func controlProjectMenuRow(label, glyph string, selected, navigating bool) ui.Element {
	s := design.Controls()
	return designsystem.PromptChoice(navigating).MinHeight(
		max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5+s.ButtonPaddingY*2)).
		FillWidth().Role(ui.RoleMenuItem).Label(label).Checked(selected).Children(func() {
		icon(glyph, s.IconSize)
		ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0))
		// TODO(mygo 1.0): .Size(s.IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize)).Children(func() {
			if selected {
				// TODO(mygo 1.0): icon no longer takes a context: give the key to the element it makes with .Key
				icon("check", s.IconSize)
			}
		})
	})
}

func controlMenuDivider() ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Height(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Margin(s.PopupPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Margin(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Box().Style(mygostyle.AlignSelf(mygostyle.Stretch), mygostyle.Height(s.BorderWidth), mygostyle.NoShrink(true), mygostyle.Margin(s.PopupPadding, s.OptionPaddingX), mygostyle.Background(mygostyle.Palette.
		Border))
}

func controlActivityStopButton(label string) ui.Element {
	size := design.Controls().InlineIconButtonSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(mygostyle.Palette.TextMuted)).
		Children(func() { icon("stop", design.Controls().IconSize) })
}

func (a *App) controlSessionActivityGroup(label string, count int) ui.Element {
	size := design.Controls().IconSize
	row := designsystem.RowButton().FillWidth().Label(tr(label))
	return row.Gap(design.Controls().ButtonGap).Children(func() {
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/2), mygostyle.BorderWidth(design.Controls().BorderWidth), mygostyle.BorderColor(a.palette.Muted), mygostyle.TextColor(a.palette.Muted)).
			Children(func() { icon("check", size) })
		ui.Text(tr(label)).Style(mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(fmt.Sprint(count)).Style(mygostyle.TextColor(a.palette.Muted), mygostyle.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(a.palette.Muted)).
			Children(func() { icon("alt-arrow-right", size) })
	})
}

func (a *App) controlSessionActivity(title, status, duration string) ui.Element {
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
	return designsystem.RowButton().FillWidth().Label(title).
		Gap(design.Controls().ButtonGap).Children(func() {
		size := design.Controls().IconSize
		// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(color)).Label(tr(status)).Tooltip(tr(status)).Children(func() {
			if status == "Running" {
				// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spinner().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.TextColor(color))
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
			icon(glyph, size)
		})
		label := ui.Text(title).Style(mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
		ui.TooltipWhenTruncated(label, label, title)
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(duration).Style(mygostyle.SingleLine(true), mygostyle.NoShrink(true), mygostyle.TextColor(a.palette.Muted), mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.FontFeatures("tnum"))
	})
}

func controlProviderLogoButton(label string) ui.Element {
	return controlIconButton(label).Style(mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
}

func controlProviderLogoChoice(label string, selected bool) ui.Element {
	size := design.Controls().ResourceIconSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	if selected {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(mygostyle.Palette.SurfacePressed).Border(design.Controls().BorderWidth, mygostyle.Palette.Accent)
	}
	return button
}

func controlQuestionOption(option contracts.QuestionOption, number int, selected, multi bool) ui.Element {
	s := design.Controls()

	muted := mygostyle.Palette.TextMuted
	button := designsystem.RowButton().Selected(selected).FillWidth().Label(option.Label).Gap(s.ButtonGap)
	if selected {
		muted = mygostyle.Palette.AccentText
	}
	return button.Children(func() {
		radius := s.ButtonRadius / 2
		if !multi {
			radius = s.IconSize / 2
		}
		// TODO(mygo 1.0): .Size(s.IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize), mygostyle.NoShrink(true), mygostyle.Radius(radius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(muted), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.TextColor(muted)).Children(func() {
			if selected && multi {
				icon("check", s.IconSize)
			} else if selected {
				dot := s.IconSize / 2
				// TODO(mygo 1.0): .Size(dot) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Radius(dot / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Width(dot), mygostyle.Height(dot), mygostyle.Radius(dot/2), mygostyle.Background(muted))
			}
		})
		// TODO(mygo 1.0): .Gap(design.Controls().ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(design.Controls().ButtonGap)).Children(func() {
			ui.Text(option.Label).Style(mygostyle.FontWeight(500))
			if option.Description != "" {
				ui.Text(option.Description).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(muted))
			}
			if option.Preview != "" {
				ui.Text(option.Preview).Style(mygostyle.FontSize(design.TextSize(design.TextSmall))).Selectable()
			}
		})
		ui.Text(fmt.Sprint(number)).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(muted), mygostyle.NoShrink(true))
	})
}

func controlNavButton(label string, selected bool) ui.Element {
	return controlNavButtonVariant(label, selected, false)
}

// controlNavButtonNatural keeps the shared navigation surface and focus
// behavior while allowing a scaled label to wrap and grow the row naturally.
// The regular controlNavButton remains fixed to its existing single-line
// geometry for callers whose labels are known to fit.
func controlNavButtonNatural(label string, selected bool) ui.Element {
	return controlNavButtonVariant(label, selected, true)
}

func controlNavButtonVariant(label string, selected, naturalHeight bool) ui.Element {
	s := design.Controls()
	b := ui.ButtonBase()
	height := max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5)
	if naturalHeight {
		// TODO(mygo 1.0): .LineHeight is an attribute now: put s.LineHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MinHeight is an attribute now: put s.MinHeight(…) in the element's Style, given a signal or a function of the state
		b.MinHeight(height).LineHeight(1.5)
	} else {
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		b.Height(height)
	}
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	b.Padding(0, s.NavigationPaddingX).
		Gap(s.NavigationGap).Radius(s.InputRadius).
		FontSize(design.TextSize(s.FontSize)).Label(label).AlignItems(mygostyle.Center).Justify(mygostyle.Start)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfaceHover)
	}
	return b
}

func controlSidebarRow(label string, selected bool) ui.Element {
	return styleSidebarRow(ui.ButtonBase(), label, selected)
}

func styleSidebarRow(b ui.Element, label string, selected bool) ui.Element {
	s := design.Sidebar()
	// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .LineHeight is an attribute now: put s.LineHeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FontSize is an attribute now: put s.FontSize(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .MinWidth is an attribute now: put s.MinWidth(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
	b.Label(label).FillWidth().MinWidth(0).
		Height(max(s.RowHeight, design.TextSize(design.TextBase)*1.5+8)).
		Padding(0, s.RowPaddingX).Gap(8).Radius(s.RowRadius).
		FontSize(design.TextSize(design.TextBase)).FontWeight(400).LineHeight(1.5).
		AlignItems(mygostyle.Center).Justify(mygostyle.Start).TextColor(mygostyle.Palette.Text)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfaceHover)
	}
	return b
}

func controlSidebarProjectRow(label string, selected, offline bool) ui.Element {
	row := styleSidebarRow(ui.Row(), label, selected).Role(ui.RoleGroup).Style(mygostyle.TextColor(mygostyle.Palette.TextMuted))
	if offline {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		row.Style(ui.LiveOpacity(.5))
	}
	return row
}

func controlSidebarProjectToggle(label string) ui.Element {
	// TODO(mygo 1.0): .Gap(design.Controls().ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.ButtonBase().Label(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(design.Controls().ButtonGap), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start))
}

func controlSidebarMoreRow(label string) ui.Element {
	// TODO(mygo 1.0): .Padding(design.Sidebar().ConversationTextInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlSidebarRow(label, false).
		Style(mygostyle.Padding(0, design.Sidebar().ConversationTextInset), mygostyle.Background(mygostyle.Transparent), mygostyle.TextColor(mygostyle.Palette.
			TextMuted))
}

func controlSidebarEmptyRow(label string) ui.Element {
	// TODO(mygo 1.0): .Padding(design.Sidebar().ConversationTextInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(label).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.LineHeight(1.5), mygostyle.TextColor(mygostyle.Palette.
		TextMuted), mygostyle.Padding(8, design.Sidebar().ConversationTextInset))
}

// Sidebar rows render one fixed compact line; details live in the hover card.
type sidebarConversationStyle struct {
	Selected bool
}

func controlSidebarConversationRow(label string, style sidebarConversationStyle) ui.Element {
	height := design.Sidebar().RowHeight +
		max(0, design.TextSize(design.TextBase)-design.TextBase)*1.5
	// Keep the shared row's center alignment: the content row is as tall as
	// the row itself, so stretching it would pin it under the top padding
	// and read low.
	// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(design.Sidebar().RowPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return controlSidebarRow(label, style.Selected).Style(mygostyle.Height(height), mygostyle.Padding(4, design.Sidebar().RowPaddingX), mygostyle.Justify(mygostyle.Start))
}

// Sidebar rows reveal their full context in one shared hover card: the title
// plus icon-labelled lines for chat count, location, branch and time.
type sidebarHoverInfo struct {
	Icon, Text string
	Mono       bool
}

func controlSidebarHoverCard(title string, infos []sidebarHoverInfo) ui.Element {
	card := ui.Column().Style(mygostyle.MinWidth(180), mygostyle.MaxWidth(300), mygostyle.Gap(6), mygostyle.Padding(12, 14), mygostyle.Radius(10), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.
		Border))
	card.Children(func() {
		ui.Text(title).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(500))
		for _, info := range infos {
			line := info
			ui.Row().Style(mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
				if line.Icon != "" {
					icon(line.Icon, 13)
				}
				text := ui.Text(line.Text).Style(mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted))
				if line.Mono {
					// TODO(mygo 1.0): .Font is an attribute now: put s.Font(…) in the element's Style, given a signal or a function of the state
					text.Font("Geist Mono")
				}
			})
		}
	})
	return card
}

func controlMessageRailTick(label string, active bool) ui.Element {
	c := ui.Current()
	s, theme := design.MessageRail(), c.Theme()
	// TODO(mygo 1.0): .Size(s.Width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Label(label).Checked(active).
		Style(mygostyle.Width(s.Width), mygostyle.Height(s.SlotHeight), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center))
	width, color := s.MarkWidth, mygostyle.Palette.Text.Alpha(.16)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if active || button.Hovered() || button.FocusVisible() {
		color = mygostyle.Palette.Text.Alpha(.8)
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if button.Hovered() || button.FocusVisible() {
		width = s.HoverWidth
	}
	button.Draw(func(p *ui.Painter, bounds ui.Rect) {
		p.Fill(ui.Rect{X: bounds.X, Y: bounds.Y + (bounds.H-s.MarkHeight)/2, W: width, H: s.MarkHeight}, color, s.MarkHeight/2)
	})
	return button
}

func controlMessageRailPreview(prompt, reply, count string) ui.Element {
	s := design.MessageRail()
	// TODO(mygo 1.0): .Width(s.PreviewWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PreviewPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.PreviewGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.PreviewRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Column().Role(ui.RoleGroup).Style(mygostyle.Width(s.PreviewWidth), mygostyle.Padding(s.PreviewPadding), mygostyle.Gap(s.PreviewGap), mygostyle.Radius(s.PreviewRadius), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.BorderWidth(design.Controls().BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border))
	card.Children(func() {
		ui.Text(prompt).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Width(mygostyle.Fill))
		if reply != "" {
			ui.Text(reply).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.Width(mygostyle.Fill))
		}
		if count != "" {
			ui.Text(count).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted))
		}
	})
	return card
}

func controlSidebarHeading(label string) ui.Element {
	s := design.Sidebar()
	// TODO(mygo 1.0): .MinHeight(s.HeaderHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.RowPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(mygostyle.Palette.TextMuted.Alpha(.75)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Label(label).Style(mygostyle.MinWidth(0), mygostyle.Grow(1), mygostyle.MinHeight(s.HeaderHeight), mygostyle.Padding(0, s.RowPaddingX), mygostyle.Gap(4), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(500), mygostyle.LineHeight(1.5), mygostyle.TextColor(mygostyle.Palette.
		TextMuted.Alpha(.75)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if b.Hovered() || b.Focused() {
		// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
		b.TextColor(mygostyle.Palette.Text)
	}
	return b
}

func controlTileButton(selected bool) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Padding(s.TilePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(mygostyle.Padding(s.TilePadding), mygostyle.Radius(s.TileRadius), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Justify(mygostyle.Start))
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if selected {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
		b.BorderColor(mygostyle.Palette.Accent).Background(mygostyle.Palette.SurfacePressed)
	} else if b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfaceHover)
	}
	return b
}

func controlPreviewButton(label string) ui.Element {
	// TODO(mygo 1.0): .Radius(design.Controls().TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.ButtonBase().Style(mygostyle.Padding(0), mygostyle.Radius(design.Controls().TileRadius), mygostyle.Align(mygostyle.Start), mygostyle.Justify(mygostyle.Start)).Label(label)
}

func controlColorSwatch(label string, color mygostyle.Color, selected bool) ui.Element {
	size := design.Controls().SwatchSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.Background(color)).Label(label).Tooltip(label)
	if selected {
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		b.Border(2, mygostyle.Palette.Text)
	}
	return b
}

func controlResourceAvatar(glyph string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Size(s.ResourceIconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Box().Style(mygostyle.Width(s.ResourceIconSize), mygostyle.Height(s.ResourceIconSize), mygostyle.NoShrink(true), mygostyle.Radius(s.TileRadius), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.TextColor(mygostyle.Palette.
		TextMuted)).Children(func() {
		icon(glyph, s.IconSize)
	})
}

func controlResourceCard(title string) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Padding(s.ResourceCardPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ResourceCardGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ResourceCardRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Role(ui.RoleGroup).Label(title).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Padding(s.ResourceCardPadding), mygostyle.Gap(s.ResourceCardGap), mygostyle.Radius(s.ResourceCardRadius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Background(mygostyle.Palette.
		Surface))
}

func controlResourceMember(name, role string) ui.Element {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Padding(s.TilePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ResourceCardGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Role(ui.RoleGroup).Label(name).Style(mygostyle.MinWidth(0), mygostyle.Align(mygostyle.Center), mygostyle.Padding(s.TilePadding), mygostyle.Gap(s.ResourceCardGap), mygostyle.Radius(s.TileRadius), mygostyle.Background(mygostyle.Palette.
		SurfaceHover)).Children(func() {
		controlInitialAvatar(name)
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			ui.Text(name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontWeight(600))
			ui.Text(role).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(design.TextSize(design.TextCaption)), mygostyle.TextColor(mygostyle.Palette.
				TextMuted))
		})
	})
}

func controlInitialAvatar(name string) {
	c := ui.Current()
	s, t := design.Controls(), c.Theme()
	size := s.ResourceIconSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(mygostyle.Palette.Accent.Alpha(.18).Over(t.SurfaceHover)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/2), mygostyle.Background(mygostyle.Palette.
		Accent.Alpha(.18).Over(t.SurfaceHover)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).AccessHidden(true).Children(func() {
		initial, _ := utf8.DecodeRuneInString(strings.TrimSpace(name))
		if initial == utf8.RuneError {
			icon("bot", s.IconSize)
			return
		}
		ui.Text(string(unicode.ToUpper(initial))).Style(mygostyle.FontSize(design.TextSize(design.TextLarge)), mygostyle.FontWeight(600), mygostyle.TextColor(mygostyle.Palette.
			Text))
	})
}

func controlResourceNameWithTag(name, tag string) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(name).Style(mygostyle.MinWidth(0), mygostyle.FontWeight(500))
		controlResourceBadge(tag)
	})
}

func controlResourceBadge(label string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Padding(s.BadgePaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.OptionRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.Padding(s.BadgePaddingY, s.BadgePaddingX), mygostyle.Radius(s.OptionRadius), mygostyle.Background(mygostyle.Palette.
		SurfaceHover), mygostyle.TextColor(mygostyle.Palette.
		TextMuted))
}

// controlMetricButton takes the reading in parts: each part is its own text
// element, so the shared gap divides them instead of an inline separator.
func controlMetricButton(glyph, label string, reading []string, open bool) ui.Element {
	c := ui.Current()
	s, t := design.Metrics(), c.Theme()
	// TODO(mygo 1.0): .MinHeight(s.Height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.PaddingY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.Radius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.ButtonBase().Style(mygostyle.MinHeight(s.Height), mygostyle.Padding(s.PaddingY, s.PaddingX), mygostyle.Radius(s.Radius), mygostyle.Gap(s.Gap), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.
		TextMuted), mygostyle.FontSize(design.TextSize(design.TextSmall))).Label(label)
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if open || b.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfaceHover)
	}
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(mygostyle.Palette.SurfacePressed)
	}
	return b.Children(func() {
		icon(glyph, s.IconSize)
		for _, part := range reading {
			ui.Text(part).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.FontFeatures("tnum"))
		}
	})
}

func controlMetricPanel(label string) ui.Element {
	s := design.Metrics()
	// TODO(mygo 1.0): .Padding(s.PanelPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.RowGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(s.PanelPadding), mygostyle.Gap(s.RowGap)).Label(label)
}

func controlMetricHeading(glyph, title, value string) {
	// TODO(mygo 1.0): .Gap(design.Metrics().Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(design.Metrics().Gap), mygostyle.Align(mygostyle.Center)).Children(func() {
		icon(glyph, design.Controls().IconSize)
		ui.Text(title).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(500))
		ui.Spacer().Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		ui.Text(value).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.TextAlign(mygostyle.End), mygostyle.MinWidth(0), mygostyle.FontFeatures("tnum"))
	})
	// TODO(mygo 1.0): .Height(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(design.Controls().BorderWidth), mygostyle.Background(mygostyle.Palette.Border))
}

// controlMetricField takes one value per element so a provider and its model
// stay separate texts divided by the shared gap.
func controlMetricField(label string, values ...string) ui.Element {
	joined := strings.Join(values, ", ")
	// TODO(mygo 1.0): .Gap(design.Controls().ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(design.Controls().ButtonGap)).Label(label + ": " + joined).Children(func() {
		ui.Text(label).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.NoShrink(true))
		for i, value := range values {
			text := ui.Text(value).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontFeatures("tnum")).Selectable()
			// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
			ui.TooltipWhenTruncated(text, text, value)
			if i == len(values)-1 {
				// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
				text = text.Grow(1).TextAlign(mygostyle.End)
			} else {
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				text = text.Shrink(0)
			}
		}
	})
}

// controlDiffStats keeps per-edit line counts legible beside a shrinking path.
func controlDiffStats(additions, deletions int) ui.Element {
	// TODO(mygo 1.0): .Gap(design.Controls().ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Label(fmt.Sprintf("+%d -%d", additions, deletions)).
		Style(mygostyle.Gap(design.Controls().ButtonGap), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Textf("+%d", additions).Style(mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.LineHeight(1.5), mygostyle.TextColor(mygostyle.Palette.
			Success), mygostyle.FontFeatures("tnum"))
		ui.Textf("-%d", deletions).Style(mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.LineHeight(1.5), mygostyle.TextColor(design.ReadableOn(mygostyle.Palette.
			Danger, mygostyle.Palette.
			Background)), mygostyle.FontFeatures("tnum"))
	})
}

// controlEffortSwatch previews a reasoning-slider preset: three equal stops
// in one small capsule, as the reference appearance select shows them.
func controlEffortSwatch(palette design.EffortPalette) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Width(s.GradientSwatchWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Height(s.GradientSwatchHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.GradientSwatchHeight / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	swatch := ui.Box().Style(mygostyle.Width(s.GradientSwatchWidth), mygostyle.Height(s.GradientSwatchHeight), mygostyle.NoShrink(true), mygostyle.Radius(s.GradientSwatchHeight/2), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Overflow(mygostyle.Clip))
	swatch.Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			for _, color := range palette.Colors {
				// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(mygostyle.Grow(1), mygostyle.Height(mygostyle.Fill), mygostyle.Background(color))
			}
		})
	})
	return swatch
}

// controlIndicatorPreview shows one activity indicator at the shared size, as
// the working rows draw it in front of a running tool group, for the appearance
// setting's choices. It is decoration beside the choice's own text, which
// names it, so assistive technology skips it.
func (a *App) controlIndicatorPreview(name string) ui.Element {
	return a.activityIndicator(name, "", a.palette.Muted).AccessHidden(true)
}

func controlAccentSwatch(label string, palette design.Tokens, selected, gradient bool) ui.Element {
	b := controlColorSwatch(label, palette.Accent, selected)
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

func controlCodeButton(label, font string) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).Font(font).FontSize(design.TextSize(design.TextXL)).
		Children(func() { ui.Text(label).Style(mygostyle.SingleLine(true)) })
}

// controlSwitch resolves desktop appearance; the shared component owns drawing.
func (a *App) controlSwitch(value *bool, label string, disabled bool, change func(bool)) ui.Element {
	c := ui.Current()
	appearance := a.state.Settings.Appearance
	frost := a.palette.Frosted || strings.EqualFold(appearance.Surface, "Frosted")
	if strings.EqualFold(appearance.Surface, "Opaque") {
		frost = false
	}
	return designsystem.Switch(value, label, disabled, change, designsystem.SwitchAppearance{
		Palette:      a.palette,
		ReduceMotion: appearance.ReduceMotion || strings.EqualFold(appearance.MotionPreference, "system") && c.Preferences().ReduceMotion,
		Frosted:      frost,
	})
}

// controlStopButton shares the composer stop action across the desktop.
func (a *App) controlStopButton(label string) ui.Element {
	size := design.Controls().IconButtonSize
	colors := composerActionInk(a, composerStop)
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(colors.tint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.ButtonBase().Label(label).Tooltip(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.NoShrink(true), mygostyle.Background(colors.tint), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): .Background(colors.ink) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(11), mygostyle.Height(11), mygostyle.Radius(3), mygostyle.Background(colors.ink))
	})
}

// controlToast uses semantic colors and icons so meaning does not rely on color.
func controlToast(kind toastKind, message string) ui.Element {
	c := ui.Current()
	t := c.Theme()
	color, glyph := mygostyle.Palette.Accent, "info-circle"
	role := ui.RoleStatus
	switch kind {
	case toastSuccess:
		color, glyph = mygostyle.Palette.Success, "check"
	case toastWarning:
		color, glyph, role = mygostyle.Palette.Warning, "danger-triangle", ui.RoleAlert
	case toastError:
		color, glyph, role = mygostyle.Palette.Danger, "close-circle", ui.RoleAlert
	}
	// TODO(mygo 1.0): .Background(color.Alpha(.08).Over(t.Surface)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(color.Alpha(.4).Over(t.Border)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Role(role).Label(message).Style(mygostyle.Padding(10, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(10), mygostyle.Background(color.Alpha(.08).Over(t.Surface)), mygostyle.BorderWidth(1), mygostyle.BorderColor(color.Alpha(.4).Over(t.Border)))
	row.Children(func() {
		ui.Icon(assets.Icon(glyph)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(color))
		ui.Text(message).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.Text))
	})
	return row
}

func controlTeamChatLink(label string) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).TextColor(mygostyle.Palette.Accent).
		Children(func() {
			ui.Text(label).Style(mygostyle.SingleLine(true))
			icon("arrow-right", design.Controls().IconSize)
		})
}

func controlTeamMessageBubble(own bool, message string) {
	c := ui.Current()
	theme := c.Theme()
	background := mygostyle.Palette.SurfaceHover
	if own {
		background = mygostyle.Palette.Accent.Alpha(.23).Over(theme.Surface)
	}
	ui.Box().Style(mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.MinWidth(0), mygostyle.Radius(design.PanelRadius), mygostyle.Padding(design.SpaceSM, design.SpaceMD), mygostyle.Background(background)).Children(func() {
		ui.Text(message).Style(mygostyle.MinWidth(0), mygostyle.TextColor(mygostyle.Palette.Text))
	})
}

func controlTeamComposer() ui.Element {
	c := ui.Current()
	s, theme := design.Controls(), c.Theme()
	// TODO(mygo 1.0): .Radius(s.InputRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Radius(s.InputRadius), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border))
}

func controlTeamRecipient(recipient string) ui.Element {
	return designsystem.Button(recipient, designsystem.ButtonPlain).Children(func() {
		ui.Text(recipient).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"))
		icon("alt-arrow-down", design.Controls().IconSize)
	})
}
