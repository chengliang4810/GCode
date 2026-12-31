package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/assets"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/plugins/loading"
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func textButton(label string) ui.Element {
	return designsystem.TextButton(label, designsystem.ButtonPlain)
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

func floatingIconButton(name, label string) ui.Element {
	return controlIconButtonVariant(label, designsystem.ButtonFloating).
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

func controlConversationMark(reserve func() float32) {
	size := design.TextSize(design.TextTitleLarge)
	ui.Row().Key("conversation-mark").Style(
		mygostyle.Position(mygostyle.Absolute), mygostyle.Left(0), mygostyle.Right(reserve), mygostyle.Bottom(20),
		mygostyle.Justify(mygostyle.Center), mygostyle.Align(mygostyle.Center), mygostyle.Gap(10),
	).Children(func() {
		if mark, err := assets.AppMark(); err == nil {
			ui.Icon(mark).Style(mygostyle.Width(size+5), mygostyle.Height(size+5), mygostyle.TextColor(mygostyle.Palette.Accent))
		}
		const word = "GCode"
		frames := [...]string{"doeGC", "oGdeC", "GdeoC", "GeCdo", "GCdeo", "GCedo", "GCoed", word}
		face := mygostyle.Of(mygostyle.FontSize(size), mygostyle.FontWeight(600), mygostyle.SingleLine(true), mygostyle.TextColor(mygostyle.Palette.Text))
		progress := ui.NewAnimated(1, ui.Animation{Duration: 480 * time.Millisecond, Ease: ui.Linear})
		ui.Text(func() string {
			return frames[min(len(frames)-1, int(progress.Get()*float32(len(frames))))]
		}).Label(word).Style(face, mygostyle.Width(ui.Current().ShapeText(word, face, 0).Width+2)).
			OnHover(func(in bool) {
				if in && progress.Settled() && !ui.Current().Preferences().ReduceMotion {
					progress.Jump(0)
					progress.Set(1)
				}
			})
	})
}

func controlCopyFeedback(button ui.Element, label string, size float32, value func() string) func() bool {
	c := ui.Current()
	feedback := ui.NewSignal("")
	caption := func() string {
		if result := feedback.Get(); result != "" {
			return tr(result)
		}
		return label
	}
	button.Label(caption).Tooltip(caption).Style(mygostyle.When(func() bool {
		return feedback.Get() == "Copy failed. Try again."
	}, mygostyle.TextColor(mygostyle.Palette.Danger))).Children(func() {
		designsystem.SwapGlyph(func() *ui.SVG {
			switch feedback.Get() {
			case "Copied":
				return assets.Icon("check")
			case "Copy failed. Try again.":
				return assets.Icon("close")
			}
			return assets.Icon("copy")
		}, size)
	})
	var cancel func()
	var revision int
	ui.OnCleanup(func() {
		revision++
		if cancel != nil {
			cancel()
		}
	})
	button.OnClick(func() {
		revision++
		current := revision
		c.WriteClipboardThen(value(), func(err error) {
			if revision != current {
				return
			}
			if cancel != nil {
				cancel()
			}
			result := "Copied"
			if err != nil {
				result = "Copy failed. Try again."
			}
			feedback.Set(result)
			c.Announce(tr(result))
			cancel = c.After(1500*time.Millisecond, func() { feedback.Set("") })
		})
	})
	return func() bool { return feedback.Get() != "" || button.Focused() }
}

func userMessageActionIcon(name string) {
	icon(name, design.Controls().UserMessageActionIconSize)
}

func chipDismissButton(label string) ui.Element {
	size := design.Controls().ChipDismissSize
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size)).
		Children(func() { icon("close", design.Controls().IconSize) })
}

func attachmentDismissButton(label string) ui.Element {
	size := design.Controls().AttachmentDismissSize
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size)).
		Children(func() { icon("close", design.Controls().IconSize) })
}

func disclosureIconButton(name, label string) ui.Element {
	s := design.Controls()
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
	switch status {
	case "completed":
		row.Style(mygostyle.TextColor(mygostyle.Palette.TextMuted.Alpha(.65)))
	case "in_progress":
		row.Style(mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.FontWeight(500))
	}
	return row
}

func controlTodoScroll[V mygostyle.LengthValue](scroll *ui.ScrollState, maxHeight V) ui.Element {
	return designsystem.ScrollViewport(scroll).Style(mygostyle.Width(mygostyle.Fill), mygostyle.MaxHeight(maxHeight))
}

func controlTodoGlyph(status string, live, animate bool, colors [3]mygostyle.Color) {
	ui.Box().Style(mygostyle.Width(design.AttachedPanels().GlyphSize), mygostyle.Height(design.TextSize(design.TextBase)*1.5), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		switch {
		case status == "completed":
			ui.Row().Style(mygostyle.TextColor(mygostyle.Palette.Success)).Children(func() { icon("check", 12) })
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
			ring := ui.Box().Style(mygostyle.Width(10), mygostyle.Height(10), mygostyle.Radius(5), mygostyle.BorderWidth(1), mygostyle.BorderColor(mygostyle.Palette.TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
			if status == "in_progress" {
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
	return ui.Row().Role(ui.RoleGroup).Style(mygostyle.Padding(s.ComposerTargetPaddingY, s.ComposerTargetPaddingX), mygostyle.Radius(s.ComposerTargetRadius), mygostyle.Gap(s.ComposerTargetGap), mygostyle.Align(mygostyle.Center))
}

func controlComposerTargetPicker(label func() string) ui.Element {
	s := design.Controls()
	return ui.ButtonBase().Style(mygostyle.Padding(0), mygostyle.Radius(s.ComposerTargetRadius), mygostyle.Gap(s.ComposerTargetGap), mygostyle.Align(mygostyle.Center)).Label(label)
}

func controlComposerTargetClear(label string) ui.Element {
	s := design.Controls()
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
		box := ui.Box().Style(mygostyle.Width(s.ComposerFooterIconSize), mygostyle.Height(s.ComposerFooterIconSize), mygostyle.NoShrink(true), mygostyle.Radius(s.ComposerFooterCheckboxRadius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
			TextMuted.Alpha(.7)), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
		box.Children(func() {
			ui.Show(on.Get, func() { icon("check", s.ComposerFooterIconSize*.8) })
		})
		ui.Text(label).Style(mygostyle.SingleLine(true))
	})
	return row
}

func (a *App) updateIconButton(status UpdateStatus) ui.Element {
	checking, version := status.Checking, status.Version
	label := tr("Check for updates…")
	color := mygostyle.Palette.Text
	if checking {
		label = tr("Checking for updates…")
	} else if version != "" {
		label = tr("Update available: %s", version)
		color = mygostyle.Palette.Accent
	}
	s := design.Controls()
	return controlIconButton(label).Children(func() {
		size := s.IconSize
		if checking {
			c := ui.Current()
			loading.Arc(loading.Options{Size: size, Color: mygostyle.Palette.Accent, Paused: func() bool { return a.reduceMotion() || c.Instant() }})
			return
		}
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(color), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
			ui.Icon(assets.Icon("arrow-up")).Style(mygostyle.Width(size*.75), mygostyle.Height(size*.75), mygostyle.TextColor(color))
		})
		if version != "" {
			ui.Box().Key("update-badge").Style(mygostyle.Position(mygostyle.Absolute), mygostyle.Top(1), mygostyle.Right(1), mygostyle.Width(6), mygostyle.Height(6), mygostyle.Radius(3), mygostyle.Background(color))
		}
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
	return row.OnPointer(nil).KeepFocus().Drag(value).DragLook(designsystem.DragLift()).OnDragging(dragging.Set).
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
	return designsystem.SelectTrigger(ui.ButtonBase()).Label(label).Menu(func(m *ui.Menu) {
		designsystem.Menu(m)
		build(m)
	}).Children(func() {
		ui.Text(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
}

func controlMenuSearchSignal(text *ui.Signal[string], label string) *ui.TextInputElement {
	s := design.Controls()
	var input *ui.TextInputElement
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.NoShrink(true), mygostyle.Height(max(s.InputHeight, design.TextSize(s.FontSize)*1.5+s.InputPaddingY*2)), mygostyle.Padding(0, s.OptionPaddingX), mygostyle.Gap(s.ButtonGap), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize), mygostyle.TextColor(mygostyle.Palette.TextMuted)).
			Children(func() { icon("magnifer", s.IconSize) })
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
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize)).Children(func() {
			if selected {
				icon("check", s.IconSize)
			}
		})
	})
}

func controlMenuDivider() ui.Element {
	s := design.Controls()
	return ui.Box().Style(mygostyle.AlignSelf(mygostyle.Stretch), mygostyle.Height(s.BorderWidth), mygostyle.NoShrink(true), mygostyle.Margin(s.PopupPadding, s.OptionPaddingX), mygostyle.Background(mygostyle.Palette.
		Border))
}

func controlActivityStopButton(label string) ui.Element {
	size := design.Controls().InlineIconButtonSize
	return controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(mygostyle.Palette.TextMuted)).
		Children(func() { icon("stop", design.Controls().IconSize) })
}

func (a *App) controlSessionActivityGroup(label string, count int) ui.Element {
	size := design.Controls().IconSize
	row := designsystem.RowButton().Style(mygostyle.Width(mygostyle.Fill)).Label(tr(label))
	return row.Style(mygostyle.Gap(design.Controls().ButtonGap)).Children(func() {
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.Radius(size/2), mygostyle.BorderWidth(design.Controls().BorderWidth), mygostyle.BorderColor(a.palette.Muted), mygostyle.TextColor(a.palette.Muted)).
			Children(func() { icon("check", size) })
		ui.Text(tr(label)).Style(mygostyle.SingleLine(true), mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.FontSize(design.TextSize(design.TextBase)))
		ui.Text(fmt.Sprint(count)).Style(mygostyle.FontFeatures("tnum"), mygostyle.TextColor(a.palette.Muted), mygostyle.FontSize(design.TextSize(design.TextBase)))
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
	return designsystem.RowButton().Style(mygostyle.Width(mygostyle.Fill)).Label(title).Description(tr(status)).Value(duration).
		Style(mygostyle.Gap(design.Controls().ButtonGap)).Children(func() {
		size := design.Controls().IconSize
		ui.Box().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.NoShrink(true), mygostyle.TextColor(color)).Label(tr(status)).Tooltip(tr(status)).Children(func() {
			if status == "Running" {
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
		designsystem.Counter(duration).Style(mygostyle.SingleLine(true), mygostyle.NoShrink(true), mygostyle.TextColor(a.palette.Muted), mygostyle.FontSize(design.TextSize(design.TextSmall)))
	})
}

func controlProviderLogoButton(label string) ui.Element {
	return controlIconButton(label).Style(mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
}

func controlProviderLogoChoice(label string, selected bool) ui.Element {
	size := design.Controls().ResourceIconSize
	button := controlIconButton(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center))
	if selected {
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
		ui.Box().Style(mygostyle.Width(s.IconSize), mygostyle.Height(s.IconSize), mygostyle.NoShrink(true), mygostyle.Radius(radius), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(muted), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.TextColor(muted)).Children(func() {
			if selected && multi {
				icon("check", s.IconSize)
			} else if selected {
				dot := s.IconSize / 2
				ui.Box().Style(mygostyle.Width(dot), mygostyle.Height(dot), mygostyle.Radius(dot/2), mygostyle.Background(muted))
			}
		})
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
	b.Style(designsystem.ControlFeedback(), mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)),
		mygostyle.When(selected, mygostyle.Background(mygostyle.Palette.SurfacePressed),
			mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfacePressed))))
	return b
}

func controlSidebarRow(label string, selected bool) ui.Element {
	return styleSidebarRow(ui.ButtonBase(), label, selected)
}

func styleSidebarRow(b ui.Element, label string, selected bool) ui.Element {
	s := design.Sidebar()
	b.Label(label).Style(designsystem.ControlFeedback(), mygostyle.Width(mygostyle.Fill), mygostyle.MinWidth(0),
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
		row.Style(ui.LiveOpacity(.5))
	}
	return row
}

func controlSidebarProjectToggle(label string) ui.Element {
	return ui.ButtonBase().Label(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.Height(mygostyle.Fill), mygostyle.Gap(design.Controls().ButtonGap), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Start))
}

func controlSidebarMoreRow(label string) ui.Element {
	return controlSidebarRow(label, false).
		Style(mygostyle.Padding(0, design.Sidebar().ConversationTextInset), mygostyle.Background(mygostyle.Transparent), mygostyle.TextColor(mygostyle.Palette.
			TextMuted))
}

func controlSidebarEmptyRow(label string) ui.Element {
	return ui.Text(label).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.LineHeight(1.5), mygostyle.TextColor(mygostyle.Palette.
		TextMuted), mygostyle.Padding(8, design.Sidebar().ConversationTextInset))
}

// Sidebar rows render one fixed compact line; details live in the hover card.
type sidebarConversationStyle struct {
	Selected, Unread bool
}

func controlSidebarConversationRow(label string, style sidebarConversationStyle, palette design.Tokens) ui.Element {
	height := design.Sidebar().RowHeight +
		max(0, design.TextSize(design.TextBase)-design.TextBase)*1.5
	// Keep the shared row's center alignment: the content row is as tall as
	// the row itself, so stretching it would pin it under the top padding
	// and read low.
	row := controlSidebarRow(label, style.Selected).Style(mygostyle.Height(height), mygostyle.Padding(4, design.Sidebar().RowPaddingX),
		mygostyle.Justify(mygostyle.Start), mygostyle.FontSize(design.TextSize(design.TextNavigation)))
	if style.Unread {
		row.Style(mygostyle.FontWeight(600))
	} else if !style.Selected {
		row.Style(mygostyle.TextColor(palette.NavigationText()), mygostyle.Hover(mygostyle.TextColor(mygostyle.Palette.Text)),
			mygostyle.FocusVisible(mygostyle.TextColor(mygostyle.Palette.Text)))
	}
	return row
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
					text.Style(mygostyle.Font("Ioskeley Mono"))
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

func controlModeSegment(label, text, glyph string, selected bool) ui.Element {
	b := ui.ButtonBase().Label(label).Role(ui.RoleRadio).Checked(selected).Style(
		mygostyle.MinHeight(27), mygostyle.Padding(4, 8), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center), mygostyle.Radius(7),
		mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)))
	if selected {
		b.Style(mygostyle.Background(mygostyle.Palette.SurfacePressed))
	}
	b.Children(func() {
		icon(glyph, 14)
		ui.Text(text).Style(mygostyle.FontSize(design.TextSize(12)), mygostyle.SingleLine(true))
	})
	return b
}

func controlColorSwatch(label string, color mygostyle.Color, selected bool) ui.Element {
	size := design.Controls().SwatchSize
	b := ui.ButtonBase().Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.Background(color)).Label(label).Tooltip(label)
	if selected {
		b.Style(mygostyle.BorderWidth(2), mygostyle.BorderColor(mygostyle.Palette.Text))
	}
	return b
}

func controlSquadMembers(members []contracts.LegionMember, entering bool) {
	count := min(len(members), 4)
	if count == 0 {
		return
	}
	const size = float32(26)
	reduced := ui.Untrack(ui.Current().Preferences).ReduceMotion
	spread := ui.NewAnimated(0, ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut})
	width := (size + 3) * float32(count)
	group := ui.Box().Key("squad-members").Style(mygostyle.Width(width), mygostyle.Height(size+6), mygostyle.NoShrink(true))
	group.OnHover(func(in bool) {
		if in {
			spread.Set(1)
		} else {
			spread.Set(0)
		}
	})
	group.Children(func() {
		for i, member := range members[:count] {
			name, role := strings.TrimSpace(member.Name), legionRole(member.Role)
			if name == "" {
				name = role
			}
			if name == "" {
				name = tr("Agent")
			}
			label := name
			if role != "" && role != name {
				label += " — " + role
			}
			glyph := strings.ToUpper(string([]rune(name)[0]))
			if i == count-1 && len(members) > count {
				glyph = fmt.Sprintf("+%d", len(members)-i)
				var other []string
				for _, hidden := range members[i:] {
					other = append(other, hidden.Name)
				}
				label = strings.Join(other, ", ")
			}
			offset := float32(i) - float32(count-1)/2
			avatar := ui.Box().Label(label).Tooltip(label).Style(
				mygostyle.Position(mygostyle.Absolute), mygostyle.Left((width-size)/2+offset*(size+3)), mygostyle.Top(4),
				mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.BorderWidth(1),
				mygostyle.BorderColor(mygostyle.Palette.Surface), mygostyle.Background(mygostyle.Palette.SurfacePressed),
				mygostyle.TextColor(mygostyle.Palette.Text), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center),
				mygostyle.Dynamic(func() mygostyle.Attr {
					f := spread.Get()
					return mygostyle.Pose(mygostyle.Transform{X: -offset * 11 * (1 - f), Y: (offset*offset - 3) * f, Rotate: 4 * offset * f})
				}))
			if entering && !reduced {
				alpha := ui.NewAnimated(0, ui.Animation{Duration: 155 * time.Millisecond, Delay: time.Duration(i) * 200 * time.Millisecond, Ease: ui.EaseOut})
				alpha.Set(1)
				avatar.Style(ui.LiveOpacity(alpha))
			}
			avatar.Children(func() {
				ui.Text(glyph).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.FontWeight(600), mygostyle.SingleLine(true))
			})
		}
	})
}

func controlResourceAvatar(glyph string) ui.Element {
	s := design.Controls()
	return ui.Box().Style(mygostyle.Width(s.ResourceIconSize), mygostyle.Height(s.ResourceIconSize), mygostyle.NoShrink(true), mygostyle.Radius(s.TileRadius), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Background(mygostyle.Palette.
		Surface), mygostyle.TextColor(mygostyle.Palette.
		TextMuted)).Children(func() {
		icon(glyph, s.IconSize)
	})
}

func controlResourceNameWithTag(name, tag string) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Wrap(true), mygostyle.Gap(6), mygostyle.Align(mygostyle.Center)).Children(func() {
		ui.Text(name).Style(mygostyle.MinWidth(0), mygostyle.FontWeight(500))
		controlResourceBadge(tag)
	})
}

func (a *App) controlPairedDevice(key, name, id string, online bool) {
	state, glyph, color := tr("Offline"), "wifi-off", a.palette.Muted
	if online {
		state, glyph, color = tr("Online"), "check", a.palette.Readable(a.palette.Success)
	}
	ui.Column().Style(mygostyle.Width(172), mygostyle.MinWidth(0), mygostyle.Grow(1), mygostyle.Gap(3)).Children(func() {
		ui.Text(name).Style(mygostyle.Width(mygostyle.Fill), mygostyle.SingleLine(true), mygostyle.FontWeight(500)).TooltipTruncated()
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(5), mygostyle.Align(mygostyle.Center),
			mygostyle.TextColor(a.palette.Muted), mygostyle.FontSize(design.TextSize(design.TextSmall))).Children(func() {
			ui.Row().Key(key).Role(ui.RoleStatus).Label(state).Style(mygostyle.TextColor(color), mygostyle.Align(mygostyle.Center), mygostyle.Gap(4)).Children(func() {
				icon(glyph, design.Controls().IconSize)
				ui.Text(state).Style(mygostyle.SingleLine(true))
			})
			ui.Text(id).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true)).TooltipTruncated()
		})
	})
}

func controlResourceBadge(label string) ui.Element {
	s := design.Controls()
	return ui.Text(label).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0), mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.Padding(s.BadgePaddingY, s.BadgePaddingX), mygostyle.Radius(s.OptionRadius), mygostyle.Background(mygostyle.Palette.
		SurfaceHover), mygostyle.TextColor(mygostyle.Palette.
		TextMuted))
}

func controlMetricReading(item ui.Element, glyph string, label, reading func() string) ui.Element {
	s := design.Metrics()
	return item.Style(mygostyle.MinHeight(s.Height), mygostyle.Padding(s.PaddingY, s.PaddingX), mygostyle.Radius(s.Radius), mygostyle.Gap(s.Gap), mygostyle.Align(mygostyle.Center), mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.FontSize(design.TextSize(design.TextSmall))).Label(label).Children(func() {
		icon(glyph, s.IconSize)
		designsystem.Counter(reading).Style(mygostyle.SingleLine(true), mygostyle.MinWidth(0))
	})
}

func controlMetricButton(label, reading func() string, open func() bool) ui.Element {
	button := ui.ButtonBase().Style(
		mygostyle.Hover(mygostyle.Background(mygostyle.Palette.SurfaceHover)),
		mygostyle.Pressed(mygostyle.Background(mygostyle.Palette.SurfacePressed)),
		mygostyle.When(open, mygostyle.Background(mygostyle.Palette.SurfaceHover)),
	)
	return controlMetricReading(button, "metrics-database", label, reading)
}

func controlMetricElapsed(reading func() string) ui.Element {
	return controlMetricReading(ui.Row().Role(ui.RoleGroup), "clock-circle", reading, reading)
}

func controlMetricPanel(label string) ui.Element {
	s := design.Metrics()
	return ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(s.PanelPadding), mygostyle.Gap(s.RowGap)).Label(label)
}

func controlMetricHeading(glyph, title, value string) {
	ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(design.Metrics().Gap), mygostyle.Align(mygostyle.Center)).Children(func() {
		icon(glyph, design.Controls().IconSize)
		ui.Text(title).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontWeight(500))
		ui.Spacer().Style(mygostyle.Grow(1), mygostyle.MinWidth(0))
		ui.Text(value).Style(mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.TextAlign(mygostyle.End), mygostyle.MinWidth(0), mygostyle.FontFeatures("tnum"))
	})
	ui.Box().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(design.Controls().BorderWidth), mygostyle.Background(mygostyle.Palette.Border))
}

// controlMetricField takes one value per element so a provider and its model
// stay separate texts divided by the shared gap.
func controlMetricField(label string, values ...string) ui.Element {
	joined := strings.Join(values, ", ")
	return ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(design.Controls().ButtonGap)).Label(label + ": " + joined).Children(func() {
		ui.Text(label).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted), mygostyle.NoShrink(true))
		for i, value := range values {
			text := ui.Text(value).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextBase)), mygostyle.FontFeatures("tnum")).Selectable()
			text.TooltipTruncated()
			if i == len(values)-1 {
				text.Style(mygostyle.Grow(1), mygostyle.TextAlign(mygostyle.End))
			} else {
				text.Style(mygostyle.Shrink(0))
			}
		}
	})
}

// controlDiffStats keeps per-edit line counts legible beside a shrinking path.
func controlDiffStats(additions, deletions int) ui.Element {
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
	swatch := ui.Box().Style(mygostyle.Width(s.GradientSwatchWidth), mygostyle.Height(s.GradientSwatchHeight), mygostyle.NoShrink(true), mygostyle.Radius(s.GradientSwatchHeight/2), mygostyle.BorderWidth(s.BorderWidth), mygostyle.BorderColor(mygostyle.Palette.
		Border), mygostyle.Overflow(mygostyle.Clip))
	swatch.Children(func() {
		ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(mygostyle.Fill)).Children(func() {
			for _, color := range palette.Colors {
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
	return a.activityIndicator(name, "", a.palette.Muted, time.Time{}).AccessHidden(true)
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
	return ui.ButtonBase().Group().Label(label).Tooltip(label).Style(mygostyle.Width(size), mygostyle.Height(size), mygostyle.Radius(size/2), mygostyle.NoShrink(true), mygostyle.Background(colors.tint), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center)).Children(func() {
		designsystem.ComposerActionGlyph(a.reduceMotion(), func() {
			ui.Box().Style(mygostyle.Width(11), mygostyle.Height(11), mygostyle.Radius(3), mygostyle.Background(colors.ink))
		})
	})
}

// controlToast uses semantic colors and icons so meaning does not rely on color.
func controlToast(kind toastKind, message string) ui.Element {
	c := ui.Current()
	color, glyph := mygostyle.Palette.Accent, "info-circle"
	role := ui.RoleStatus
	switch kind {
	case toastSuccess:
		color = mygostyle.Palette.Success
	case toastWarning:
		color, glyph, role = mygostyle.Palette.Warning, "danger-triangle", ui.RoleAlert
	case toastError:
		color, glyph, role = mygostyle.Palette.Danger, "close-circle", ui.RoleAlert
	}
	row := ui.Row().Role(role).Label(message).Style(designsystem.ToastMotion(),
		mygostyle.Padding(10, 14), mygostyle.Gap(8), mygostyle.Align(mygostyle.Center), mygostyle.Radius(10), mygostyle.BorderWidth(1),
		mygostyle.Background(func() mygostyle.Color { return color.Alpha(.08).Over(c.Theme().Surface) }),
		mygostyle.BorderColor(func() mygostyle.Color { return color.Alpha(.4).Over(c.Theme().Border) }),
	)
	row.Children(func() {
		if kind == toastSuccess {
			designsystem.SuccessMark(16, color)
		} else {
			ui.Icon(assets.Icon(glyph)).Style(mygostyle.Width(16), mygostyle.Height(16), mygostyle.NoShrink(true), mygostyle.TextColor(color))
		}
		ui.Text(message).Style(mygostyle.MinWidth(0), mygostyle.Shrink(1), mygostyle.TextColor(mygostyle.Palette.Text))
	})
	return row
}

func controlSchemeTile(scheme design.Scheme, selected bool, p design.Tokens) ui.Element {
	border := p.Border
	if selected {
		border = p.Accent
	}
	tile := ui.ButtonBase().Key("scheme-"+scheme.ID).Label(scheme.Name).Role(ui.RoleRadio).Checked(selected).Style(
		mygostyle.Grow(1), mygostyle.Basis(0), mygostyle.MinWidth(0), mygostyle.Padding(10),
		mygostyle.Radius(design.PanelRadius), mygostyle.BorderWidth(1), mygostyle.BorderColor(border),
		mygostyle.Hover(mygostyle.Background(p.Hover), mygostyle.BorderColor(p.Accent)),
		mygostyle.FocusVisible(mygostyle.BorderColor(p.Accent)))
	if selected {
		tile.Style(mygostyle.Background(p.Accent.Alpha(.1)))
	}
	tile.Children(func() {
		ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Gap(6)).Children(func() {
			ui.Row().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Gap(3)).Children(func() {
				for _, color := range scheme.Swatches {
					ui.Box().Style(mygostyle.Width(13), mygostyle.Height(13), mygostyle.Radius(6), mygostyle.Background(color), mygostyle.BorderWidth(1), mygostyle.BorderColor(p.Text.Alpha(.12)))
				}
				if selected {
					ui.Spacer()
					icon("check", 13)
				}
			})
			ui.Text(scheme.Name).Style(mygostyle.FontSize(design.TextSize(12)), mygostyle.FontWeight(500), mygostyle.MaxLines(1))
		})
	})
	return tile
}

func controlContextModel(name, logo string, p design.Tokens) {
	ui.Row().Style(mygostyle.Align(mygostyle.Center), mygostyle.Gap(4), mygostyle.MinWidth(0), mygostyle.Padding(3, 6), mygostyle.Background(p.Faint.Alpha(.09)), mygostyle.Radius(5), mygostyle.TextColor(p.Muted)).Tooltip(name).Children(func() {
		providerLogo(logo, 12)
		ui.Text(name).Style(mygostyle.MinWidth(0), mygostyle.SingleLine(true), mygostyle.FontSize(design.TextSize(design.TextSmall)))
	})
}
func controlContextAction(label, glyph string, wide bool) ui.Element {
	b := designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.Padding(0, 4), mygostyle.Height(max(24, design.TextSize(design.TextSmall)*1.6)), mygostyle.FontSize(design.TextSize(design.TextSmall)))
	if wide {
		b.Style(mygostyle.Width(mygostyle.Fill))
	} else {
		b.Style(mygostyle.TextColor(mygostyle.Palette.TextMuted))
	}
	return b.Children(func() {
		if wide {
			icon("metrics-database", 14)
		}
		ui.Text(label)
		if wide {
			ui.Spacer().Style(mygostyle.Grow(1))
		}
		icon(glyph, 12)
	})
}
func controlContextCategory(label, value string, color mygostyle.Color, open bool) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 4), mygostyle.Height(max(24, design.TextSize(design.TextSmall)*1.6)), mygostyle.FontSize(design.TextSize(design.TextSmall))).Children(func() {
		ui.Box().Style(mygostyle.Width(8), mygostyle.Height(8), mygostyle.Radius(4), mygostyle.Background(color))
		ui.Text(label).Style(mygostyle.Grow(1), mygostyle.MinWidth(0), mygostyle.SingleLine(true))
		ui.Text(value).Style(mygostyle.FontFeatures("tnum"))
		if open {
			icon("alt-arrow-up", 12)
		} else {
			icon("alt-arrow-down", 12)
		}
	})
}

func controlRequestHeader(label, meta string, open bool) ui.Element {
	return designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0, 4)).Children(func() {
		if open {
			icon("alt-arrow-down", 12)
		} else {
			icon("alt-arrow-right", 12)
		}
		ui.Text(label).Style(mygostyle.MinWidth(0), mygostyle.Grow(1), mygostyle.SingleLine(true))
		ui.Text(meta).Style(mygostyle.FontSize(design.TextSize(design.TextSmall)), mygostyle.TextColor(mygostyle.Palette.TextMuted))
	})
}
func controlRequestLine(label string, selected bool) ui.Element {
	b := designsystem.Button(label, designsystem.ButtonPlain).Style(mygostyle.Width(mygostyle.Fill), mygostyle.Padding(0))
	if selected {
		b.Style(mygostyle.Background(mygostyle.Palette.SurfaceHover))
	}
	return b
}
