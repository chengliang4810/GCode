package desktop

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func textButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonPlain)
}

func workflowArtifactTag(label string) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).
		Style(mygostyle.MaxWidth(250), mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.Background(mygostyle.Palette.Surface)).
		Children(func() {
			icon("document", design.Controls().IconSize)
			ui.Text(label).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…")).TooltipTruncated()
		})
}

func compactTextButton(label string) ui.Element {
	s := design.Controls()
	return designsystem.TextButton(label, designsystem.ButtonPlain).Style(mygostyle.Padding(s.ButtonPaddingY, s.CompactButtonPaddingX))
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
		button.Style(mygostyle.Background(active))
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
	return designsystem.Button(label, variant).Style(mygostyle.MinHeight(0), mygostyle.Width(size), mygostyle.Height(size), mygostyle.Padding(0)).Tooltip(label)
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
	s := design.AttachedPanels()
	button := ui.ButtonBase().Label(label).Style(mygostyle.Height(max(s.Height-s.Overlap-2, design.TextSize(design.TextSmall)*1.5)), mygostyle.Padding(0, s.RowPaddingX), mygostyle.Radius(design.Controls().ButtonRadius), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start), mygostyle.TextColor(mygostyle.Palette.
		Text), mygostyle.FontSize(design.TextSize(design.TextSmall)))
	button.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)), mygostyle.FocusVisible(mygostyle.Background(mygostyle.Palette.SurfaceHover)))
	return button
}

func controlTodoRow(status string) ui.Element {
	s := design.AttachedPanels()
	row := ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinHeight(s.RowMinHeight), mygostyle.Padding(s.RowPaddingY, s.RowPaddingX), mygostyle.Gap(8), mygostyle.Align(mygostyle.Start), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.TextColor(mygostyle.Palette.
		TextMuted))
	if status == "completed" {
		row.Style(mygostyle.TextColor(mygostyle.Palette.TextMuted.Alpha(.65)))
	} else if status == "in_progress" {
		row.Style(mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.FontWeight(500))
	}
	return row
}

func controlTodoScroll[V mygostyle.LengthValue](scroll *ui.ScrollState, maxHeight V) ui.Element {
	viewport := ui.ScrollView().TrackScroll(scroll).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(maxHeight))
	size := viewport.Size()
	ui.Watch(func() [2]float32 {
		height := size.Get().Height
		if height <= 0 {
			return [2]float32{}
		}
		band := min(design.AttachedPanels().FadeBand, height/2)
		y := scroll.Y()
		return [2]float32{min(max(y, 0), band) / height, min(max(scroll.MaxY()-y, 0), band) / height}
	}, func(edges, _ [2]float32) {
		if edges == [2]float32{} {
			viewport.Mask()
			return
		}
		opaque, clear := mygostyle.RGB(0, 0, 0), mygostyle.Transparent
		top, bottom := opaque, opaque
		if edges[0] > 0 {
			top = clear
		}
		if edges[1] > 0 {
			bottom = clear
		}
		viewport.Mask(ui.Mask{Image: ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: top, At: 0}, {Color: opaque, At: edges[0]},
			{Color: opaque, At: 1 - edges[1]}, {Color: bottom, At: 1},
		}}})
	})
	return viewport
}

func controlTodoGlyph(status string, live, animate bool, colors [3]mygostyle.Color) {
	// TODO(mygo 1.0): .Width(design.AttachedPanels().GlyphSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(design.AttachedPanels().GlyphSize), mygostyle.Height(design.TextSize(design.TextBase)*1.5), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		switch {
		case status == "completed":
			ui.Row().Style(mygostyle.TextColor(mygostyle.Palette.Success)).Children(func() { icon("check", 12) })
		case status == "waiting":
			icon("clock-circle", 12)
		case status == "in_progress" && live:
			cell := design.AttachedPanels().MiniCellSize
			gap := cell / 2
			ui.Box().Style(mygostyle.Width(2*cell+gap), mygostyle.Height(3*cell+2*gap)).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					ring := [3][2]int{{0, 1}, {5, 2}, {4, 3}}
					const period = 750 * time.Millisecond
					phase := float32(p.Now().UnixNano()%int64(period)) / float32(period)
					for row := range 3 {
						for col := range 2 {
							opacity := float32(.6)
							if animate {
								step := effortFract(phase + float32(ring[row][col])/6)
								switch {
								case step < .45:
									opacity = 1 - .9*step/.45
								case step < .92:
									opacity = .1
								default:
									opacity = .1 + .9*(step-.92)/.08
								}
							}
							p.Fill(ui.Rect{X: bounds.X + float32(col)*(cell+gap), Y: bounds.Y + float32(row)*(cell+gap), W: cell, H: cell}, colors[row].Alpha(opacity), cell/2)
						}
					}
					if animate {
						p.RepaintAfter(time.Second / 30)
					}
				})
		default:
			// TODO(mygo 1.0): .Border(mygostyle.Palette.TextMuted.Alpha(.7)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ring := ui.Box().Style(mygostyle.Width(10), mygostyle.Height(10), mygostyle.Radius(5), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
			if status == "in_progress" {
				// TODO(mygo 1.0): .BorderColor is an attribute now: put s.BorderColor(…) in the element's Style, given a signal or a function of the state
				ring.Style(mygostyle.BorderColor(mygostyle.Palette.Accent)).Children(func() {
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

func controlComposerTargetPicker(label func() string) ui.Element {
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
	s := design.Controls()
	row.Style(mygostyle.Height(max(s.ComposerFooterHeight, design.TextSize(s.FontSize)*1.5)),
		mygostyle.Padding(0, s.ComposerFooterPaddingX), mygostyle.Gap(s.ComposerFooterGap), mygostyle.Radius(s.ButtonRadius),
		mygostyle.Align(mygostyle.Center), mygostyle.FontSize(design.TextSize(s.FontSize)), mygostyle.FontWeight(500),
		mygostyle.TextColor(mygostyle.Palette.TextMuted.Alpha(.7)), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover))).FocusRing(true)
	if open {
		row.Style(mygostyle.Background(mygostyle.Palette.SurfaceHover))
	}
	return row
}

func controlComposerFooterTrigger(glyph string, text func() string, label string, open func() bool) ui.Element {
	row := styleComposerFooterControl(ui.ButtonBase(), false).
		Style(mygostyle.When(open, mygostyle.Background(mygostyle.Palette.SurfaceHover))).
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

func controlComposerFooterCheckbox(on *ui.Signal[bool], label string) ui.Element {
	row := styleComposerFooterControl(ui.CheckboxBase(on), false).Label(label)
	row.Children(func() {
		s := design.Controls()
		// TODO(mygo 1.0): .Size(s.ComposerFooterIconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Radius(s.ComposerFooterCheckboxRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		box := ui.Box().Style(mygostyle.Width(s.ComposerFooterIconSize), mygostyle.Height(s.ComposerFooterIconSize), mygostyle.NoShrink(true), mygostyle.Radius(s.ComposerFooterCheckboxRadius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
			TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
		box.Children(func() {
			ui.Show(on.Get, func() { icon("check", s.ComposerFooterIconSize*.8) })
		})
		ui.Text(label).Style(mygostyle.SingleLine(true))
	})
	return row
}

func updateIconButton(label string) ui.Element {
	s := design.Controls()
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
	dragging := ui.NewSignal(false)
	// Include the row's blank space in pointer hit testing so KeepFocus
	// applies there before the drag crosses the movement threshold.
	return row.OnPointer(nil).KeepFocus().Drag(value).OnDragging(dragging.Set).
		Style(mygostyle.Opacity(func() float32 {
			if dragging.Get() {
				return .4
			}
			return 1
		}))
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

// controlReorderTarget marks the insertion edge and delivers accepted drops.
func controlReorderTarget[T any](row ui.Element, accepts func(T) bool, move func(T, bool)) {
	over, after := false, false
	isAfter := func(at ui.Point) bool {
		bounds := row.Bounds()
		return at.Y >= bounds.Y+bounds.H/2
	}
	row.OnDragMove(func(value T, at ui.Point) {
		accepted, bottom := accepts(value), isAfter(at)
		if over != accepted || after != bottom {
			over, after = accepted, bottom
			row.Repaint()
		}
	}).OnDragOver(func(_ T, inside bool) {
		if !inside && over {
			over = false
			row.Repaint()
		}
	}).OnDrop(func(value T, at ui.Point) {
		if accepts(value) {
			move(value, isAfter(at))
		}
	})
	width := design.Controls().ReorderIndicatorWidth
	row.DrawOver(func(p *ui.Painter, bounds ui.Rect) {
		if !over {
			return
		}
		if after {
			bounds.Y += bounds.H - width
		}
		bounds.H = width
		p.Fill(bounds, mygostyle.Palette.Accent, 0)
	})
}

// A secret field uses the same input and accessory icon sizes as other fields.
// The accessory keeps input focus, so revealing a draft cannot trigger a save.
func controlSecretInput(value *string, show, canToggle bool, input func(*ui.TextInputElement), toggle func()) {
	text := ui.NewSignal(*value)
	controlSecretInputSignal(text, func() bool { return show }, func() bool { return canToggle }, func(field *ui.TextInputElement) {
		field.OnChange(func() { *value = text.Peek() })
		input(field)
	}, toggle)
}

func controlSecretInputSignal(value *ui.Signal[string], show, canToggle func() bool, input func(*ui.TextInputElement), toggle func()) {
	s := design.Controls()
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(s.ButtonGap), mygostyle.Align(mygostyle.Center)).Children(func() {
		e := designsystem.TextInputSignal(value).Password(func() bool { return !show() })
		e.Key("value").Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		input(e)
		ui.DynamicOn(show, func(shown bool) {
			name, label := "eye", "Show API key"
			if shown {
				name, label = "eye-closed", "Hide API key"
			}
			iconButton(name, tr(label)).Key("reveal").KeepFocus().Disabled(func() bool { return !canToggle() }).OnClick(toggle)
		})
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
	text := ui.NewSignal(*value)
	return controlMenuSearchSignal(text, label).OnChange(func() { *value = text.Peek() }).Element
}

func controlMenuSearchSignal(text *ui.Signal[string], label string) *ui.TextInputElement {
	s := design.Controls()
	var input *ui.TextInputElement
	// TODO(mygo 1.0): .Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(s.OptionPaddingX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ButtonGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)), mygostyle.Padding(0, s.OptionPaddingX), mygostyle.Gap(s.ButtonGap), mygostyle.Align(mygostyle.Center)).Children(func() {
		// TODO(mygo 1.0): .Size(s.IconSize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize), mygostyle.TextColor(mygostyle.Palette.TextMuted)).
			Children(func() { icon("magnifer", s.IconSize) })
		// TODO(mygo 1.0): .FontSize(design.TextSize(s.FontSize)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		input = ui.TextInputBase(text).Placeholder(label)
		input.Key("search").Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.PlaceholderColor(mygostyle.Palette.
			TextMuted), mygostyle.FontSize(design.TextSize(s.FontSize)), mygostyle.LineHeight(1.5)).Label(label)

	})
	return input
}

func controlProjectMenuRow(label, glyph string, selected, navigating bool) ui.Element {
	s := design.Controls()
	return designsystem.PromptChoice(navigating).Style(mygostyle.MinHeight(
		max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5+s.ButtonPaddingY*2)), mygostyle.Width(mygostyle.Fill)).Role(ui.RoleMenuItem).Label(label).Checked(selected).Children(func() {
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
	row := designsystem.RowButton().Style(mygostyle.Width(mygostyle.Fill)).Label(tr(label))
	return row.Style(mygostyle.Gap(design.Controls().ButtonGap)).Children(func() {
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

func (a *App) controlSessionActivity(title, status string, duration func() string) ui.Element {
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
	return designsystem.RowButton().Style(mygostyle.Width(mygostyle.Fill)).Label(title).
		Style(mygostyle.Gap(design.Controls().ButtonGap)).Children(func() {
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
		label.TooltipTruncated()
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
		button.Style(mygostyle.Background(mygostyle.Palette.SurfacePressed), mygostyle.BorderWidth(design.Controls().BorderWidth), mygostyle.BorderColor(mygostyle.Palette.Accent))
	}
	return button
}

func controlQuestionOption(option contracts.QuestionOption, number int, selected, multi bool) ui.Element {
	s := design.Controls()

	muted := mygostyle.Palette.TextMuted
	button := designsystem.RowButton().Selected(selected).Style(mygostyle.Width(mygostyle.Fill)).Label(option.Label).Style(mygostyle.Gap(s.ButtonGap))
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

func controlNavButton[Selected mygostyle.BoolValue](label string, selected Selected) ui.Element {
	return controlNavButtonVariant(label, selected, false)
}

// controlNavButtonNatural keeps the shared navigation surface and focus
// behavior while allowing a scaled label to wrap and grow the row naturally.
// The regular controlNavButton remains fixed to its existing single-line
// geometry for callers whose labels are known to fit.
func controlNavButtonNatural(label string, selected bool) ui.Element {
	return controlNavButtonVariant(label, selected, true)
}

func controlNavButtonVariant[Selected mygostyle.BoolValue](label string, selected Selected, naturalHeight bool) ui.Element {
	s := design.Controls()
	height := max(s.NavigationHeight, design.TextSize(s.FontSize)*1.5)
	b := ui.ButtonBase().Label(label).Style(mygostyle.Padding(0, s.NavigationPaddingX), mygostyle.Gap(s.NavigationGap),
		mygostyle.Radius(s.InputRadius), mygostyle.FontSize(design.TextSize(s.FontSize)),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start))
	if naturalHeight {
		b.Style(mygostyle.MinHeight(height), mygostyle.LineHeight(1.5))
	} else {
		b.Style(mygostyle.Height(height))
	}
	b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)),
		mygostyle.When(selected, mygostyle.Background(mygostyle.Palette.SurfacePressed),
			mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfacePressed))))
	return b
}

func controlSidebarRow(label string, selected bool) ui.Element {
	return styleSidebarRow(ui.ButtonBase(), label, selected)
}

func styleSidebarRow(b ui.Element, label string, selected bool) ui.Element {
	s := design.Sidebar()
	b.Label(label).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0),
		mygostyle.Height(max(s.RowHeight, design.TextSize(design.TextBase)*1.5+8)),
		mygostyle.Padding(0, s.RowPaddingX), mygostyle.Gap(8), mygostyle.Radius(s.RowRadius),
		mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(400), mygostyle.LineHeight(1.5),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start), mygostyle.TextColor(mygostyle.Palette.Text))
	if selected {
		b.Style(mygostyle.Background(mygostyle.Palette.SurfacePressed))
	} else {
		b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)))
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
					text.Style(mygostyle.Font("Geist Mono"))
				}
			})
		}
	})
	return card
}

func controlMessageRailTick(label func() string, active func() bool, onHover func(bool)) ui.Element {
	s := design.MessageRail()
	button := ui.ButtonBase().Label(label).Checked(active).
		Style(mygostyle.Width(s.Width), mygostyle.Height(s.SlotHeight), mygostyle.Justify(mygostyle.Start), mygostyle.Align(mygostyle.Center))
	hovered := false
	button.OnHover(func(in bool) { hovered = in; onHover(in); button.Repaint() }).
		OnFocus(func(bool) { button.Repaint() })
	ui.Watch(active, func(_, _ bool) { button.Repaint() })
	button.Draw(func(p *ui.Painter, bounds ui.Rect) {
		emphasized := hovered || button.FocusVisible()
		width, color := s.MarkWidth, mygostyle.Palette.Text.Alpha(.16)
		if active() || emphasized {
			color = mygostyle.Palette.Text.Alpha(.8)
		}
		if emphasized {
			width = s.HoverWidth
		}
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
	b := ui.ButtonBase().Label(label).Style(mygostyle.MinWidth(0), mygostyle.Grow(1), mygostyle.MinHeight(s.HeaderHeight), mygostyle.Padding(0, s.RowPaddingX), mygostyle.Gap(4), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(500), mygostyle.LineHeight(1.5), mygostyle.TextColor(mygostyle.Palette.
		TextMuted.Alpha(.75)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start))
	b.Style(mygostyle.Hover(mygostyle.TextColor(mygostyle.Palette.Text)), mygostyle.Focused(mygostyle.TextColor(mygostyle.Palette.Text)))
	return b
}

func controlTileButton(selected bool) ui.Element {
	s := design.Controls()
	b := ui.ButtonBase().Style(mygostyle.Padding(s.TilePadding), mygostyle.Radius(s.TileRadius), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Justify(mygostyle.Start))
	if selected {
		b.Style(mygostyle.BorderColor(mygostyle.Palette.Accent), mygostyle.Background(mygostyle.Palette.SurfacePressed))
	} else {
		b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)))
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
		b.Style(mygostyle.BorderWidth(2), mygostyle.BorderColor(mygostyle.Palette.Text))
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
	s := design.Controls()
	// TODO(mygo 1.0): .Padding(s.ResourceCardPadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ResourceCardGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.ResourceCardRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(s.BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Column().Role(ui.RoleGroup).Label(title).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Padding(s.ResourceCardPadding), mygostyle.Gap(s.ResourceCardGap), mygostyle.Radius(s.ResourceCardRadius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Background(mygostyle.Palette.
		Surface))
}

func controlResourceMember(name, role, avatar string) ui.Element {
	s := design.Controls()
	// TODO(mygo 1.0): .Padding(s.TilePadding) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Gap(s.ResourceCardGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(s.TileRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Row().Role(ui.RoleGroup).Label(name).Style(mygostyle.MinWidth(0), mygostyle.Align(mygostyle.Center), mygostyle.Padding(s.TilePadding), mygostyle.Gap(s.ResourceCardGap), mygostyle.Radius(s.TileRadius), mygostyle.Background(mygostyle.Palette.
		SurfaceHover)).Children(func() {
		controlInitialAvatar(name, avatar)
		ui.Column().Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Gap(2)).Children(func() {
			ui.Text(name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontWeight(600))
			ui.Text(role).Style(mygostyle.Width(mygostyle.Fill), mygostyle.FontSize(design.TextSize(design.TextCaption)), mygostyle.TextColor(mygostyle.Palette.
				TextMuted))
		})
	})
}

func controlInitialAvatar(name, avatar string) {
	c := ui.Current()
	s := design.Controls()
	size := s.ResourceIconSize
	// TODO(mygo 1.0): .Size(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Radius(size / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(mygostyle.Palette.Accent.Alpha(.18).Over(t.SurfaceHover)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/2),
		mygostyle.Background(func() mygostyle.Color { return mygostyle.Palette.Accent.Alpha(.18).Over(c.Theme().SurfaceHover) }),
		mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).AccessHidden(true).Children(func() {
		if avatar != "" {
			ui.Text(avatar).Style(mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextLarge)))
			return
		}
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
func controlMetricButton(glyph string, label func() string, reading []func() string, open func() bool) ui.Element {
	s := design.Metrics()
	b := ui.ButtonBase().Style(mygostyle.MinHeight(s.Height), mygostyle.Padding(s.PaddingY, s.PaddingX), mygostyle.Radius(s.Radius), mygostyle.Gap(s.Gap), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.
		TextMuted), mygostyle.FontSize(design.TextSize(design.TextSmall))).Label(label)
	b.Style(mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)), mygostyle.Pressed(mygostyle.Background(mygostyle.Palette.SurfacePressed)))
	b.Style(mygostyle.When(open, mygostyle.Background(mygostyle.Palette.SurfaceHover)))
	return b.Children(func() {
		icon(glyph, s.IconSize)
		for _, part := range reading {
			ui.Show(func() bool { return part() != "" }, func() {
				ui.Text(part).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.FontFeatures("tnum"))
			})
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
			text.TooltipTruncated()
			if i == len(values)-1 {
				// TODO(mygo 1.0): .TextAlign is an attribute now: put s.TextAlign(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Grow is an attribute now: put s.Grow(…) in the element's Style, given a signal or a function of the state
				text.Style(mygostyle.Grow(1), mygostyle.TextAlign(mygostyle.End))
			} else {
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				text.Style(mygostyle.Shrink(0))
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

func controlAccentSwatch(label string, palette design.Tokens, selected func() bool, gradient bool) ui.Element {
	b := controlColorSwatch(label, palette.Accent, false).
		Style(mygostyle.When(selected, mygostyle.BorderWidth(2), mygostyle.BorderColor(mygostyle.Palette.Text)))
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
	return designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.Font(font), mygostyle.FontSize(design.TextSize(design.TextXL))).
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
		ReduceMotion: appearance.ReduceMotion || strings.EqualFold(appearance.MotionPreference, "system") && ui.Untrack(c.Preferences).ReduceMotion,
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
	row := ui.Row().Role(role).Label(message).Style(
		mygostyle.Padding(10, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(10), mygostyle.BorderWidth(1),
		mygostyle.Background(func() mygostyle.Color { return color.Alpha(.08).Over(c.Theme().Surface) }),
		mygostyle.BorderColor(func() mygostyle.Color { return color.Alpha(.4).Over(c.Theme().Border) }),
	)
	row.Children(func() {
		ui.Icon(assets.Icon(glyph)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(color))
		ui.Text(message).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.Text))
	})
	return row
}

func controlTeamChatLink(label string) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.TextColor(mygostyle.Palette.Accent)).
		Children(func() {
			ui.Text(label).Style(mygostyle.SingleLine(true))
			icon("arrow-right", design.Controls().IconSize)
		})
}

func controlTeamMessageBubble(own bool, message string) {
	c := ui.Current()
	background := func() mygostyle.Color {
		if own {
			return mygostyle.Palette.Accent.Alpha(.23).Over(c.Theme().Surface)
		}
		return mygostyle.Palette.SurfaceHover
	}
	ui.Box().Style(mygostyle.MaxWidth(mygostyle.Percent(100)), mygostyle.MinWidth(0), mygostyle.Radius(design.PanelRadius), mygostyle.Padding(design.SpaceSM, design.SpaceMD), mygostyle.Background(background)).Children(func() {
		ui.Text(message).Style(mygostyle.MinWidth(0), mygostyle.TextColor(mygostyle.Palette.Text))
	})
}

func controlTeamComposer() ui.Element {
	s := design.Controls()
	return ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0), mygostyle.Overflow(mygostyle.Clip), mygostyle.Radius(s.InputRadius), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border))
}

func controlTeamRecipient(recipient func() string) ui.Element {
	return designsystem.Button("", designsystem.ButtonPlain).Label(recipient).Children(func() {
		ui.Text(recipient).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.Ellipsis("…"))
		icon("alt-arrow-down", design.Controls().IconSize)
	})
}
