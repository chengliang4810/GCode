package desktop

import (
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	modelPickerMaxWidth   float32 = 440
	modelPickerGap        float32 = 6
	composerSelectorInset float32 = 8
	providerPanelMinWidth float32 = 120
	providerPanelMaxWidth float32 = 240
	modelPanelMinWidth    float32 = 192
	providerRowChrome     float32 = 96
	managementRowChrome   float32 = 52
	modelRowChrome        float32 = 36
)

func (a *composerController) effortPanelShortcuts(panel ui.Element) {
	for _, key := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd} {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		panel.OnShortcut(0, key, func() {
			effort := a.reasoningChoice()
			if len(effort.levels) == 0 {
				return
			}
			next := effort.selected
			switch key {
			case ui.KeyLeft:
				next = max(0, next-1)
			case ui.KeyRight:
				next = min(len(effort.levels)-1, next+1)
			case ui.KeyHome:
				next = 0
			case ui.KeyEnd:
				next = len(effort.levels) - 1
			}
			a.pickReasoningChoice(effort, next)
		})
	}
}

type reasoningChoiceState struct {
	levels      []string
	selected    int
	option      contracts.ModelOption
	unavailable string
}

func (e reasoningChoiceState) label() string {
	if e.unavailable != "" {
		return e.unavailable
	}
	if e.option.ID != "" {
		return modelOptionChoiceLabel(e.option, e.levels[e.selected])
	}
	return e.levels[e.selected]
}

func (a *composerController) reasoningChoice() reasoningChoiceState {
	if a.sessionID == "" && a.modelNoAgents() {
		return reasoningChoiceState{}
	}
	model := a.selectedModel()
	effort := reasoningChoiceState{levels: model.ReasoningLevels}
	value := a.reasoning
	if len(effort.levels) == 0 {
		for _, option := range model.Options {
			if (option.ID == "effort" || option.ID == "reasoning" || option.ID == "reasoning_effort") && len(option.Choices) > 1 {
				effort.levels, effort.option = option.Choices, option
				value = a.modelOptionValue(model, option)
				break
			}
		}
	}
	effort.selected = max(0, slices.Index(effort.levels, value))
	if a.state.Runtime != nil && value != "" && !slices.Contains(effort.levels, value) {
		effort.unavailable = a.t("Unavailable") + ": " + value
	}
	return effort
}

func (a *composerController) pickReasoningChoice(effort reasoningChoiceState, index int) {
	if index < 0 || index >= len(effort.levels) || (index == effort.selected && effort.unavailable == "") {
		return
	}
	a.effortValue = float64(index)
	if effort.option.ID != "" {
		a.pickModelOption(a.selectedModel(), effort.option, effort.levels[index])
		return
	}
	a.reasoning = effort.levels[index]
	a.refreshModelRows()
	a.modelChanged()
}

func (a *composerController) modelOptionValue(model contracts.Model, option contracts.ModelOption) string {
	if value := a.state.Settings.ModelPicker.Options[model.ID+"/"+option.ID]; value != "" {
		return value
	}
	return option.DefaultChoice
}

func modelOptionChoiceLabel(option contracts.ModelOption, id string) string {
	if label := option.ChoiceLabels[id]; label != "" {
		return label
	}
	return id
}

func (a *composerController) pickModelOption(model contracts.Model, option contracts.ModelOption, choice string) {
	key := model.ID + "/" + option.ID
	values := maps.Clone(a.state.Settings.ModelPicker.Options)
	if choice == option.DefaultChoice {
		delete(values, key)
	} else {
		if values == nil {
			values = make(map[string]string)
		}
		values[key] = choice
	}
	a.state.Settings.ModelPicker.Options = values
	a.refreshModelRows()
	a.saveSettings()
}

// Fast mode follows pickers.rs::fast_mode_values, including Cursor's
// default-on boolean option and tier/speed options that offer "fast".
func fastModeValues(option contracts.ModelOption) (on, off string) {
	switch {
	case (option.ID == "fastMode" || option.ID == "fast_mode") && slices.Contains(option.Choices, "on"):
		on = "on"
	case option.ID == "fast" && slices.Contains(option.Choices, "true"):
		on = "true"
	case slices.Contains(option.Choices, "fast"):
		on = "fast"
	default:
		return "", ""
	}
	if option.DefaultChoice != on && slices.Contains(option.Choices, option.DefaultChoice) {
		return on, option.DefaultChoice
	}
	for _, choice := range option.Choices {
		if choice != on {
			return on, choice
		}
	}
	return "", ""
}

func (a *composerController) fastModelOption(model contracts.Model) (option contracts.ModelOption, on, off string, fast bool) {
	for _, option := range model.Options {
		on, off := fastModeValues(option)
		if on != "" {
			return option, on, off, a.modelOptionValue(model, option) == on
		}
	}
	return contracts.ModelOption{}, "", "", false
}

// effortPalette is the device-local reasoning-slider preset resolved against
// the current theme and accent.
func (a *composerController) effortPalette() design.EffortPalette {
	return design.EffortPaletteFor(a.state.Settings.Appearance.EffortTheme, a.palette)
}

func (a *composerController) modelPopupPalette() design.Tokens {
	c := ui.Current()
	palette := a.palette
	// popover.rs::surface_bg: the frosted card's tint over the backdrop
	// blur; native opaque surfaces flatten the input tint over the page,
	// not the dialog plane.
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	palette.Dialog = design.FloatingSurface(a.palette, a.state.Settings.Appearance.Surface, c.Vibrancy().Get())
	return palette
}

// modelPickerColumns measures each card from its own content, as the
// reference picker does, so a fixed split cannot truncate long model names.
func (a *composerController) modelPickerColumns() (providerWidth, modelWidth float32) {
	c := ui.Current()
	fontSize := design.TextSize(design.TextBase)
	measure := func(text string, weight int) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		return c.ShapeText(text, s.Of(s.Font(c.Theme().Font), s.FontSize(fontSize), s.FontWeight(s.Weight(weight)), s.FontFeatures("kern=0")), 0).Width
	}
	providerWidth = providerPanelMinWidth
	for _, provider := range a.pickerProviders() {
		if a.modelProviderOffered(provider) {
			providerWidth = max(providerWidth, measure(a.pickerProviderName(provider), 400)+providerRowChrome)
		}
	}
	if a.picker == nil {
		providerWidth = max(providerWidth, measure(tr("Model management"), 400)+managementRowChrome, measure(tr("Configure virtual routes"), 400)+managementRowChrome)
	} else {
		for _, choice := range a.picker.choices {
			providerWidth = max(providerWidth, measure(tr(choice.label), 400)+modelRowChrome)
		}
	}
	providerWidth = min(providerWidth, providerPanelMaxWidth)

	providerID := a.modelProvider
	if providerID == "" {
		providerID = a.selectedProvider().ID
	}
	modelWidth = modelPanelMinWidth
	measured := 0
	for _, option := range a.pickerModels() {
		if option.ProviderID != providerID {
			continue
		}
		modelWidth = max(modelWidth, measure(option.Label, 500)+modelRowChrome)
		measured++
		if measured == 40 {
			break
		}
	}
	modelWidth = max(modelWidth, measure(a.selectedModel().Label, 500)+modelRowChrome)
	return providerWidth, modelWidth
}

func (a *composerController) modelPopover(anchor ui.Element, observePanel ...func(ui.Element)) {
	viewport := ui.Current().Size()
	anchorBounds := ui.NewSignal(ui.Rect{})
	anchor.DrawOver(func(_ *ui.Painter, _ ui.Rect) {
		anchorBounds.Set(anchor.Bounds())
	})
	side := ui.SideTop
	if a.picker != nil {
		side = ui.SideBottom
	}
	ui.PopoverBase(anchor, a.modelMenuSignal(), func(panel ui.Element) {
		panel.OnShortcut(ui.Cmd, ui.KeyF, func() {
			a.modelSearchOpen = true
			a.refreshModelRows()
			a.modelSearch.requestFocus()
		})
		if a.picker == nil {
			a.modelOptionsShortcuts(panel)
		}
		type geometry struct {
			budget, providerWidth, modelWidth, width, translate float32
			modelsOnLeft                                        bool
		}
		layout := ui.NewMemo(func() geometry {
			window := viewport.Get()
			trigger := anchorBounds.Get()
			if trigger.W <= 0 {
				trigger = anchor.Bounds()
			}
			above := max(0, trigger.Y-14)
			below := max(0, window.Height-trigger.Y-trigger.H-14)
			budget := min(320, max(above, below))
			providerWidth, modelWidth := a.modelPickerColumns()
			if a.picker == nil {
				providerWidth = max(providerWidth, trigger.W)
			}
			available := max(0, window.Width-2*composerSelectorInset)
			width := min(providerWidth+modelPickerGap+modelWidth, modelPickerMaxWidth, available)
			providerWidth = min(providerWidth, max(0, width-modelPickerGap))
			if a.picker != nil {
				providerWidth = min(providerWidth, width*.55)
			}
			modelWidth = max(0, width-providerWidth-modelPickerGap)
			providerOffset := providerWidth / 2
			center := trigger.X + trigger.W/2
			modelsOnLeft := center+width-providerOffset > window.Width-composerSelectorInset
			if modelsOnLeft {
				providerOffset = width - providerOffset
			}
			rightEdge := max(composerSelectorInset, window.Width-width-composerSelectorInset)
			left := max(composerSelectorInset, min(center-providerOffset, rightEdge))
			fittedLeft := max(composerSelectorInset, min(trigger.X+trigger.W-width, rightEdge))
			return geometry{budget, providerWidth, modelWidth, width, left - fittedLeft, modelsOnLeft}
		})
		panel.Label(tr(a.controlLabel("Model picker"))).Style(s.Padding(0), s.FontWeight(500),
			s.Width(func() float32 { return layout.Get().width }),
			s.MaxHeight(func() float32 { return layout.Get().budget }),
			s.Dynamic(func() s.Attr { return s.Translate(layout.Get().translate, 0) }))
		for _, observe := range observePanel {
			observe(panel)
		}
		panel.Children(func() {
			ui.DynamicOn(layout.Get, func(g geometry) {
				a.modelListPanel(g.budget, g.providerWidth, g.modelWidth, g.modelsOnLeft)
			})
		})
	}, ui.Placement{Side: side, Align: s.End, Offset: 6, EdgeMargin: composerSelectorInset})
}

func (a *composerController) reasoningTrigger() {
	revision, _ := a.modelListSignals()
	available := func() bool {
		revision.Get()
		a.transcriptUpdates().Get()
		return len(a.reasoningChoice().levels) != 0
	}
	ui.Watch(available, func(shown, _ bool) {
		if !shown {
			a.setEffortMenu(false)
		}
	})
	ui.Show(available, a.drawReasoningTrigger)
}

func (a *composerController) drawReasoningTrigger() {
	revision, _ := a.modelListSignals()
	label := func() string {
		revision.Get()
		a.transcriptUpdates().Get()
		choice := a.reasoningChoice()
		if choice.unavailable != "" || len(choice.levels) == 0 {
			return a.t("Reasoning")
		}
		return a.t(choice.label())
	}
	button := designsystem.ComposerTrigger(designsystem.ComposerReasoningTrigger, a.effortMenuOpen(), a.palette.Hover).
		Key("reasoning-trigger").Label(tr(a.controlLabel("Select reasoning effort"))).Tooltip(tr(a.controlLabel("Reasoning effort")))
	button.Children(func() {
		icon("brain", 14)
		ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
	}).OnClick(func() {
		open := !a.effortMenuOpen()
		if open {
			a.setModelMenu(false)
		}
		a.setEffortMenu(open)
	})
	a.reasoningPopover(button)
}

func (a *composerController) reasoningPopover(anchor ui.Element) {
	viewport := ui.Current().Size()
	side := ui.SideTop
	if a.sessionID == "" {
		side = ui.SideBottom
	}
	ui.PopoverBase(anchor, a.effortMenuSignal(), func(panel ui.Element) {
		budget := func() float32 {
			window := viewport.Get()
			bounds := anchor.Bounds()
			return min(640, max(0, max(bounds.Y-14, window.Height-bounds.Y-bounds.H-14)))
		}
		panel.Label(tr(a.controlLabel("Reasoning picker"))).Style(
			s.Width(func() float32 { return min(256, max(0, viewport.Get().Width-16)) }), s.MaxHeight(budget), s.Radius(12), s.FontWeight(500),
		)
		if !a.frosted() {
			panel = design.OverlayShadow(panel)
		}
		a.effortPanelShortcuts(panel)
		panel.Children(func() {
			card := a.floatingSurface(ui.Column().Style(s.Width(s.Fill), s.MaxHeight(budget), s.Padding(4), s.Radius(12), s.Overflow(s.Clip)), 12)
			card.Children(func() {
				ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(func() float32 { return max(0, budget()-10) })).Focusable().AutoFocus().Children(a.effortPanel)
			})
		})
	}, ui.Placement{Side: side, Align: s.End, Offset: 6, EdgeMargin: composerSelectorInset})
}

func (a *composerController) modelOptionsPanel() {
	model := a.selectedModel()
	effort := a.reasoningChoice()
	fastOption, fastOn, fastOff, fast := a.fastModelOption(model)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if fastOption.ID != "" {
		value := ui.NewSignal(fast)
		revision, _ := a.modelListSignals()
		ui.Watch(revision.Get, func(_, _ uint64) {
			value.Set(a.modelOptionValue(model, fastOption) == fastOn)
		})
		ui.Row().Style(s.Height(32), s.Width(s.Fill), s.Padding(0, 8), s.Justify(s.End)).Children(func() {
			const size float32 = 28
			button := ui.ToggleBase(value).Style(s.Width(size), s.Height(size), s.Radius(size/2), s.Align(s.Center), s.Justify(s.Center),
				s.Hover(s.Background(a.palette.Hover)), s.TextColor(func() s.Color {
					if value.Get() {
						return a.palette.Accent
					}
					return a.palette.Muted
				})).Role(ui.RoleButton).Label(tr(a.controlLabel("Fast mode"))).Tooltip(func() string {
				if value.Get() {
					return tr("Fast mode on — turn it off")
				}
				return tr("Fast mode off — turn it on")
			})
			button.Children(func() {
				ui.Show(value.Get, func() { icon("fast-tier-bold", 15) }, func() { icon("fast-tier", 15) })
			}).OnChange(func() {
				choice := fastOff
				if value.Peek() {
					choice = fastOn
				}
				a.pickModelOption(model, fastOption, choice)
			})
		})
	}

	a.modelOptionRows(model, fastOption.ID, effort.option.ID)
}

func (a *composerController) modelOptionsShortcuts(panel ui.Element) {
	panel.OnShortcut(0, ui.KeyF, func() {
		model := a.selectedModel()
		fastOption, fastOn, fastOff, fast := a.fastModelOption(model)
		if fastOption.ID == "" {
			return
		}
		choice := fastOn
		if fast {
			choice = fastOff
		}
		a.pickModelOption(model, fastOption, choice)
	})
}

func (a *composerController) effortPanel() {
	c := ui.Current()
	revision, _ := a.modelListSignals()
	effort := a.reasoningChoice()
	count := len(effort.levels)
	if count == 0 {
		return
	}
	a.effortValue = float64(effort.selected)
	value := ui.NewSignal(a.effortValue)
	ui.Watch(revision.Get, func(_, _ uint64) { value.Set(float64(a.reasoningChoice().selected)) })
	ui.Text(func() string {
		revision.Get()
		return tr(a.reasoningChoice().label())
	}).Style(s.FontSize(design.TextSize(design.TextBase)), s.Margin(4, 8))
	ui.Column().Style(s.Width(s.Fill), s.Padding(2, 8, 4, 8)).Children(func() {
		drag := ui.NewSignal(false)
		pointer := ui.NewSignal(float32(0))
		slider := ui.SliderBase(value, 0, float64(count-1), ui.SliderOptions{Step: 1}).
			Key("effort-slider").Label(tr(a.controlLabel("Reasoning effort"))).Style(s.Height(36), s.Width(s.Fill), s.Padding(0, 22))
		slider.OnPointer(func(event ui.PointerEvent) {
			if event.Button != 0 {
				return
			}
			switch event.Kind {
			case ui.PointerPress:
				pointer.Set(event.X)
				drag.Set(true)
			case ui.PointerMove:
				if drag.Peek() {
					pointer.Set(event.X)
				}
			case ui.PointerRelease, ui.PointerCancel:
				drag.Set(false)
			}
		}).OnChange(func() {
			a.pickReasoningChoice(a.reasoningChoice(), int(math.Round(value.Peek())))
		})
		tick := ui.NewSignal(uint64(0))
		still := a.reduceMotion() || c.Instant()
		slider.Children(func() {
			ui.Dynamic(func() {
				tick.Get()
				active := c.WindowActive().Get()
				now := c.Now()
				held := drag.Get()
				paint, next := a.effortMotion.paint(now, int(math.Round(value.Get())), count, held, still, !still && active)
				if held && slider.Bounds().W > 2*effortThumbInset {
					paint.fraction = effortFraction(pointer.Get(), slider.Bounds().W)
					a.effortMotion.front.jump(now, paint.fraction)
				}
				if next > 0 {
					cancel := c.After(next, func() { tick.Update(func(n uint64) uint64 { return n + 1 }) })
					ui.OnCleanup(cancel)
				}
				a.reasoningSliderMaterial(paint)
			})
		})
	})
}

func modelVerticalGradient(top, bottom s.Color) ui.LinearGradient {
	return ui.LinearGradient{Angle: 180, From: top, To: bottom}
}

// These three plates follow glass.rs; layout remains owned by SliderBase.
// GPUI's blur_radius is sigma; MyGo's CSS box-shadow blur is 2*sigma.
func modelRailPlate(dark bool) ui.Element {
	white, black := s.Hex("#ffffff"), s.Hex("#000000")
	plate := ui.Box().Style(s.Radius(14))
	if dark {
		return plate.Style(ui.GradientFill(modelVerticalGradient(white.Alpha(.08), white.Alpha(.05))),
			s.BorderWidth(1), s.BorderColor(white.Alpha(.09)),
			s.Shadow(s.BoxShadow{Y: 1, Color: white.Alpha(.07), Inset: true}))
	}
	return plate.Style(ui.GradientFill(modelVerticalGradient(black.Alpha(.075), black.Alpha(.04))),
		s.BorderWidth(1), s.BorderColor(black.Alpha(.08)),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 4, Color: black.Alpha(.08), Inset: true},
			s.BoxShadow{Y: -1, Color: white.Alpha(.55), Inset: true}))
}

func modelAccentPlate(palette design.Tokens, glow float32) ui.Element {
	return modelAccentPlateWith(palette, palette.AccentStrong, glow)
}

// modelAccentPlateWith keeps the source glass construction and takes the fill
// token from the caller, so the reasoning slider can paint its preset. glow
// is the source's intensity*(0.2+0.25*breath): the accent's coloured halo
// spreads and deepens as it breathes.
func modelAccentPlateWith(palette design.Tokens, accent s.Color, glow float32) ui.Element {
	white, black := s.Hex("#ffffff"), s.Hex("#000000")
	lift, highlight, ring, halo := float32(.22), float32(.32), float32(.22), float32(.14)
	rim := accent.Mix(black, .14)
	if palette.Dark {
		lift, highlight, ring, halo = .06, .12, 0, 0
		rim = accent.Mix(white, .35).Alpha(.35)
	}
	// TODO(mygo 1.0): .LinearGradient(modelVerticalGradient(accent.Mix(white, lift), accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(rim) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Shadow(accent.Alpha(halo + .3*glow)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	plate := ui.Box().Style(s.Radius(14), ui.GradientFill(modelVerticalGradient(accent.Mix(white, lift), accent)), s.BorderWidth(1), s.BorderColor(rim), s.Shadow(s.BoxShadow{X: 0, Y: 2 + 2*glow, Blur: 2 * (6 + 14*glow), Spread: 0, Color: accent.Alpha(halo + .3*glow)}))
	plate.Children(func() {
		// TODO(mygo 1.0): .InsetShadow(white.Alpha(highlight)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .InsetShadow(white.Alpha(ring)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		modelAccentInsetOverlay().Style(s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: white.Alpha(highlight), Inset: true}, s.BoxShadow{X: 0, Y: 0, Blur: 0, Spread: 1, Color: white.Alpha(ring), Inset: true}))
	})
	return plate
}

// modelEffortPlate paints the preset's three stops across the filled rail,
// inside the same rim and inset lighting as the accent plate. While the
// accent lives, the stops carry the reference's flowing light.
func modelEffortPlate(palette design.Tokens, effort design.EffortPalette, paint effortSliderPaint) ui.Element {
	plate := modelAccentPlateWith(palette, effort.Colors[0], effortGlow(paint.breath))
	plate.Draw(func(p *ui.Painter, r ui.Rect) {
		inner := ui.Rect{X: r.X + 1, Y: r.Y + 1, W: max(0, r.W-2), H: max(0, r.H-2)}
		if paint.live && inner.W > 2 && inner.H > 2 {
			effortFlow(p, effort, paint, r)
			return
		}
		p.FillGradient(inner, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
			{Color: effort.Colors[0], At: 0},
			{Color: effort.Colors[1], At: .5},
			{Color: effort.Colors[2], At: 1},
		}}, inner.H/2)
	})
	return plate
}

func modelAccentInsetOverlay() ui.Element {
	// GPUI clips inset shadows to the plate's outer bounds, including its rim.
	// MyGo's CSS inset excludes borders. Absolute children use the padding box,
	// so extending past this plate's 1 DIP border restores the source bounds.
	return ui.Box().Style(s.Position(s.Absolute), s.Left(-1), s.Right(-1), s.Top(-1), s.Bottom(-1), s.Radius(14))
}

// modelThumbPlate draws the handle. halo is the source's live breathing light
// under it, and press how far its press shadow has eased in.
func modelThumbPlate(palette design.Tokens, effort design.EffortPalette, halo, press float32) ui.Element {
	white, black := s.Hex("#ffffff"), s.Hex("#000000")
	rim, drop := float32(.11), float32(.14)
	if palette.Dark {
		rim, drop = .12, .22
	}
	// TODO(mygo 1.0): .LinearGradient(modelVerticalGradient(white, s.RGB(246, 246, 246))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, ui.GradientFill(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(black.Alpha(rim)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .InsetShadow(white.Alpha(.8)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Shadow(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	plate := ui.Box().Style(s.Radius(16), ui.GradientFill(modelVerticalGradient(white, s.RGB(246, 246, 246))), s.BorderWidth(1), s.BorderColor(black.Alpha(rim)))
	shadows := []s.BoxShadow{{Y: 1, Color: white.Alpha(.8), Inset: true}}
	// The source lays the halo and the press under the handle, so they go on
	// first and the handle's own drop stays over them.
	if halo > .001 {
		glow := effort.Colors[2].Alpha(.35 * halo)
		if effort.Light {
			glow = black.Alpha(.12 * halo)
		}
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		shadows = append(shadows, s.BoxShadow{Y: 1, Blur: 20, Color: glow})
	}
	if press > .001 {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		shadows = append(shadows, s.BoxShadow{Y: 2 * press, Blur: 16, Color: black.Alpha(.12 * press)})
	}
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	shadows = append(shadows, s.BoxShadow{Y: 1, Blur: 4, Color: black.Alpha(drop)})
	if !palette.Dark {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		shadows = append(shadows, s.BoxShadow{Y: 2, Blur: 12, Color: black.Alpha(.06)})
	}
	return plate.Style(s.Shadow(shadows[0], shadows[1:]...))
}

func (a *composerController) reasoningSliderMaterial(paint effortSliderPaint) {
	palette := a.modelPopupPalette()
	effort := a.effortPalette()
	// The source lays a drop under this translucent rail, where it shows through
	// the rail's own fill. MyGo's Shadow shows only outside the box that casts
	// it, so it cannot: the rail keeps its rim and inset lighting and casts no
	// drop, rather than a blurred plate standing in for one.
	modelRailPlate(palette.Dark).Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(4), s.Height(28))
	ui.Box().Style(s.Position(s.Absolute), s.Left(22), s.Right(22), s.Top(0), s.Bottom(0)).Children(func() {
		// TODO(mygo 1.0): .RightPercent(100 * (1 - paint.fraction)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Right(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		modelEffortPlate(palette, effort, paint).Style(s.Position(s.Absolute), s.Left(-22), s.Right(s.Percent(100*(1-paint.fraction))), s.Margin(0, -14, 0, 0), s.Top(4), s.Height(28))
	})
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Right(0), s.Top(0), s.Bottom(0)).Draw(func(p *ui.Painter, r ui.Rect) {
		filled := effort.Spark().Alpha(.55)
		if effort.Light {
			filled = effort.Spark().Alpha(.45)
		}
		// Filled stops follow the animated front, never jumping ahead of it.
		for i := 0; i < paint.count; i++ {
			stop := float32(i) / float32(max(1, paint.count-1))
			x := r.X + 22 + (r.W-44)*stop
			color := palette.Muted.Alpha(.28)
			if stop <= paint.fraction {
				color = filled
			}
			p.Fill(ui.Rect{X: x - 2, Y: r.Y + 16, W: 4, H: 4}, color, 2)
		}
	})
	ui.Box().Style(s.Position(s.Absolute), s.Left(22), s.Right(22), s.Top(2), s.Height(32)).Children(func() {
		// TODO(mygo 1.0): .LeftPercent(paint.fraction * 100) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		modelThumbPlate(palette, effort, effortHalo(paint.breath), paint.press).Style(s.Position(s.Absolute), s.Left(s.Percent(paint.fraction*100)), s.Margin(0, 0, 0, -22), s.Width(44), s.Height(32))
	})
}

// modelOptionPixelSnap limits the measured Windows typography adaptation to
// 1x displays. Unattached test views use the Tester's 1x layout coordinates.
func (a *composerController) modelOptionPixelSnap() bool {
	return runtime.GOOS == "windows" && (a.win == nil || mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor == 1)
}

func modelOptionText(text string, fontSize, rowHeight float32, pixelSnap bool) ui.Element {
	element := ui.Text(tr(text)).Style(s.FontSize(fontSize), s.SingleLine(true))
	if pixelSnap {
		// GPUI's default phi line height is pixel-snapped before flex layout.
		lineHeight := float32(math.Ceil(float64(fontSize*1.618034) - .5))
		// At 1x, with integer row origins and nonnegative centered text,
		// rounding the absolute boundary half toward zero equals this floor.
		// Fractional origins/transforms and other DPI scales are not covered.
		top := float32(math.Floor(float64((rowHeight - lineHeight) / 2)))
		// TODO(mygo 1.0): .Top is an attribute now: put s.Top(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AlignSelf is an attribute now: put s.AlignSelf(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .FixedLineHeight is an attribute now: put s.FixedLineHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		element.Style(s.Height(lineHeight), s.FixedLineHeight(lineHeight), s.AlignSelf(s.Start), s.Top(top))
	}
	return element
}

func (a *composerController) modelOptionRows(model contracts.Model, hidden ...string) {
	c := ui.Current()
	options := slices.DeleteFunc(slices.Clone(model.Options), func(option contracts.ModelOption) bool { return slices.Contains(hidden, option.ID) })
	if len(options) == 0 {
		return
	}
	height := float32(30)

	pixelSnap := a.modelOptionPixelSnap()
	fontSize := design.TextSize(design.TextBase)
	ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(170), s.Gap(2), s.Padding(4, 0, 4, 0)).Children(func() {
		for _, option := range options {
			option := option
			revision, _ := a.modelListSignals()
			value := func() string { revision.Get(); return a.modelOptionValue(model, option) }
			row := ui.ButtonBase().Key("model-option:"+model.ID+"/"+option.ID).
				Style(s.Height(height), s.Width(s.Fill), s.Padding(0, 8), s.Radius(7), s.Align(s.Center), s.Justify(s.Start), s.Gap(10),
					s.Hover(s.Background(modelSelectionColor(a.modelPopupPalette())))).Label(a.controlLabel(option.Label))
			row.Menu(func(menu *ui.Menu) {
				for _, choice := range option.Choices {
					menu.Item(tr(modelOptionChoiceLabel(option, choice))).Checked(value() == choice).OnClick(func() {
						a.pickModelOption(model, option, choice)
					})
				}
			}).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Text.Alpha(.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				modelOptionText(option.Label, fontSize, height, pixelSnap).Style(s.TextColor(a.palette.Text.Alpha(.9)), s.Grow(1), s.MinWidth(0))
				label := func() string {
					a.transcriptUpdates().Get()
					chosen := value()
					current := a.selectedModel()
					if current.ID == model.ID {
						for _, updated := range current.Options {
							if updated.ID == option.ID {
								return modelOptionChoiceLabel(updated, chosen)
							}
						}
					}
					return modelOptionChoiceLabel(option, chosen)
				}
				ui.DynamicOn(label, func(label string) {
					label = tr(label)
					valueText := modelOptionText(label, fontSize, height, pixelSnap).Style(s.TextColor(a.palette.Muted), s.MaxWidth(100), s.MinWidth(0))
					if pixelSnap {
						valueText.Style(s.Width(func() float32 {
							advance := c.ShapeText(label, s.Of(s.Font(c.Theme().Font), s.FontSize(fontSize), s.FontWeight(500), s.FontFeatures("kern=0")), 0).Width
							return min(100, float32(math.Ceil(float64(advance))))
						}))
					}
				})
				ui.Box().Style(s.Width(12), s.Height(12), s.TextColor(a.palette.Muted)).Children(func() { icon("alt-arrow-right", 12) })
			})
		}
	})
}

func (a *composerController) modelListSignals() (*ui.Signal[uint64], *ui.Signal[uint64]) {
	if a.modelRowsRevision == nil {
		a.modelRowsRevision = ui.NewSignal(uint64(0))
		a.modelScrollRequest = ui.NewSignal(uint64(0))
	}
	return a.modelRowsRevision, a.modelScrollRequest
}

func (a *composerController) refreshModelRows() {
	revision, _ := a.modelListSignals()
	revision.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *composerController) revealModelCursor() {
	if a.modelCursor < 0 {
		return
	}
	_, request := a.modelListSignals()
	request.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *composerController) openModelList() {
	if a.modelProvider == "" {
		a.modelProvider = a.selectedProvider().ID
	}
	a.modelCursor = 0
	for i, row := range a.modelRows() {
		if row.model.ID == a.modelID {
			a.modelCursor = i
			break
		}
	}
	a.revealModelCursor()
}

func (a *composerController) activateModelRow(rows []modelRow, index int) {
	if index < 0 || index >= len(rows) {
		return
	}
	if !a.modelProviderOffered(rows[index].provider) {
		return
	}
	if a.picker != nil {
		a.chooseSettingsModel(rows[index].model.ID)
		return
	}
	if a.state.Runtime != nil && a.modelID != rows[index].model.ID {
		a.reasoning = ""
	}
	a.modelID = rows[index].model.ID
	a.modelSelectionInvalid = false
	a.modelChanged()
	a.setModelMenu(false)
}

// The provider rail owns the overlay's height. The attached model card remains
// in the same overlay for focus/dismissal, but cannot move the provider rail.
func (a *composerController) modelListPanel(budget, providerWidth, modelWidth float32, modelsOnLeft bool) {
	if a.picker != nil {
		a.modelListCards(budget, providerWidth, modelWidth, modelsOnLeft)
		return
	}
	type catalogPanel struct {
		status  contracts.ModelCatalogStatus
		message string
	}
	ui.DynamicOn(func() catalogPanel {
		a.transcriptUpdates().Get()
		switch status := a.modelCatalogStatus(); status {
		case contracts.CatalogLoading:
			if a.modelCatalogSkeleton() {
				return catalogPanel{status: status}
			}
		case contracts.CatalogError:
			return catalogPanel{status: status, message: a.state.ModelCatalog.Error}
		case contracts.CatalogNoAgents:
			return catalogPanel{status: status}
		}
		return catalogPanel{}
	}, func(catalogPanel) {
		a.modelListCards(budget, providerWidth, modelWidth, modelsOnLeft)
	})
}

func (a *composerController) modelListCards(budget, providerWidth, modelWidth float32, modelsOnLeft bool) {
	palette := a.modelPopupPalette()
	revision, scroll := a.modelListSignals()
	readRows := func() []modelRow {
		revision.Get()
		a.transcriptUpdates().Get()
		return a.modelRows()
	}
	providerCount := 0
	for _, provider := range a.pickerProviders() {
		if a.modelProviderOffered(provider) {
			providerCount++
		}
	}
	rowHeight := float32(32)
	supplierHeight := design.Controls().ButtonHeight
	leftHeight := min(float32(providerCount)*(supplierHeight+2)+2*supplierHeight+20, budget)
	if a.picker != nil {
		leftHeight = min(float32(providerCount+len(a.picker.choices))*(supplierHeight+2)+20, budget)
	}
	height := func() float32 {
		rows := readRows()
		total := float32(max(1, min(7, len(rows))))*36 + 8
		if a.modelSearchVisible() {
			total += 40
		}
		if a.hasModelOptions() {
			total += 120
		}
		if a.picker == nil && a.modelCatalogReplacesList() {
			total = 180
		}
		return min(total, budget)
	}
	// A card is an overlay surface: the wrapper casts the overlay shadow and
	// clips nothing, the card inside it keeps the rounding, the padding and the
	// clip of the scrolled content.
	card := func(key any) (wrapper, surface ui.Element) {
		wrapper = ui.Box().Style(s.Radius(12))
		if !a.frosted() {
			wrapper = design.OverlayShadow(wrapper)
		}
		wrapper.Children(func() {
			surface = a.floatingSurface(ui.Column().Key(key).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(4), s.Radius(12), s.Overflow(s.Clip)), 12)
		})
		return wrapper, surface
	}
	providerID := a.modelProvider
	if providerID == "" {
		providerID = a.selectedProvider().ID
	}
	var providerCard ui.Element
	providerRows := make(map[string]ui.Element)
	providerScroll := ui.NewScrollState()
	providers := func() {
		var surface ui.Element
		providerCard, surface = card("model-provider-menu")
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		providerCard.Style(s.Width(providerWidth), s.Height(leftHeight), s.Shrink(0))
		surface.Children(func() {
			ui.ScrollView().TrackScroll(providerScroll).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
				if a.picker != nil {
					for _, option := range a.picker.choices {
						label := tr(option.label)
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						designsystem.PromptChoice(false).Key("model-special:" + option.value).Style(s.Width(s.Fill)).Label(tr("Choose ") + label).Children(func() {
							ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
							if a.modelID == option.value {
								icon("check", 12)
							}
						}).OnClick(func() { a.chooseSettingsModel(option.value) })
					}
				}
				for _, provider := range a.pickerProviders() {
					if a.modelProviderOffered(provider) {
						providerRows[provider.ID] = a.modelGroupButton(provider.ID, a.pickerProviderName(provider))
					}
				}
			})
			if a.picker != nil {
				return
			}
			// TODO(mygo 1.0): .Background(palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Margin(3, 0), s.Background(palette.Border))
			for _, action := range []struct {
				key, label, glyph string
				open              func()
			}{
				{"model-settings", "Model management", "settings", a.openModelSettings},
				{"model-route-settings", "Configure virtual routes", "fork", func() { a.setModelMenu(false); a.setEffortMenu(false); a.navigate("settings/Virtual routes") }},
			} {
				designsystem.PromptChoice(false).Key(action.key).Style(s.Width(s.Fill)).Label(tr(action.label)).Children(func() {
					icon(action.glyph, 14)
					ui.Text(tr(action.label)).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				}).OnClick(action.open)
			}
		})
	}
	models := func() {
		modelCard, surface := card("model-list-menu")
		modelX := providerWidth + modelPickerGap
		if modelsOnLeft {
			modelX = 0
		}
		if a.modelCatalogReplacesList() {
			modelCard.Style(s.Width(modelWidth), s.Height(height))
		} else {
			modelCard.Style(s.Position(s.Absolute), s.Left(modelX), s.Width(modelWidth), s.Height(height), s.Top(func() float32 {
				revision.Get()
				providerScroll.Y()
				id := a.modelProvider
				if id == "" {
					id = providerID
				}
				limit := leftHeight - height()
				if limit < 0 && a.picker == nil {
					return limit
				}
				if providerCard.Valid() && providerRows[id].Valid() {
					top := providerRows[id].Bounds().Y - providerCard.Bounds().Y - 4
					return min(max(0, top), max(0, limit))
				}
				return 0
			}))
		}
		surface.Children(func() {
			if a.picker == nil && a.modelCatalogState(max(float32(0), height()-10)) {
				return
			}
			if a.hasModelOptions() {
				defer func() {
					// TODO(mygo 1.0): .MaxHeight(min(float32(120), height*.4)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .BorderColor(palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.ScrollView().Style(s.NoShrink(true), s.Width(s.Fill), s.MaxHeight(func() float32 { return min(120, height()*.4) }), s.BorderColor(palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() { a.modelOptionsPanel() })
				}()
			}
			searchVisible := func() bool { revision.Get(); return a.modelSearchVisible() }
			ui.Show(searchVisible, a.modelSearchInput)
			ui.Show(func() bool { return len(readRows()) == 0 }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(tr("No models found")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(palette.Muted))
				})
			})
			list := ui.List(readRows, func(row modelRow) string { return row.model.ID }, func(row modelRow, r ui.ListRow) {
				m := row.model
				label := tr(a.controlLabel("Select model")) + " " + m.Label
				if a.picker != nil {
					base := a.picker.optionLabel
					if base == "" {
						base = a.picker.label
					}
					label = strings.TrimSpace(base + " " + m.ID)
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				button := ui.ButtonBase().Key("model-choice:"+m.ID).Style(s.Width(s.Fill), s.Height(rowHeight), s.Padding(0, 4, 0, 8), s.Radius(7), s.Gap(4), s.Align(s.Center), s.Justify(s.SpaceBetween), s.TextColor(a.palette.Text)).Label(label)
				button.Style(s.Hover(s.Background(a.palette.Hover))).OnHover(func(in bool) {
					if in {
						a.modelCursor = r.Index()
					}
				})
				button.Children(func() {
					ui.Text(m.Label).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500)).TooltipTruncated()
					ui.Box().Style(s.Width(12), s.Height(12)).Children(func() {
						if a.modelID == m.ID {
							icon("check", 12)
						}
					})
				}).OnClick(func() { a.activateModelRow(a.modelRows(), r.Index()) })
			})
			list.Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(2)).Focusable()
			list.DrawOver(func(_ *ui.Painter, _ ui.Rect) {
				a.modelFirstVisible, a.modelLastVisible = list.Visible()
			})
			ui.Watch(scroll.Get, func(_, _ uint64) { list.ScrollTo(a.modelCursor, 0) })
			if !a.modelSearchVisible() {
				list.AutoFocus().KeepFocus()
			}
			for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown} {
				list.OnShortcut(0, key, func() {
					rows := a.modelRows()
					if len(rows) == 0 {
						return
					}
					switch key {
					case ui.KeyUp:
						a.modelCursor = max(0, a.modelCursor-1)
					case ui.KeyDown:
						a.modelCursor = min(len(rows)-1, a.modelCursor+1)
					case ui.KeyHome:
						a.modelCursor = 0
					case ui.KeyEnd:
						a.modelCursor = len(rows) - 1
					case ui.KeyPageUp:
						a.modelCursor = max(0, a.modelCursor-7)
					case ui.KeyPageDown:
						a.modelCursor = min(len(rows)-1, a.modelCursor+7)
					}
					a.revealModelCursor()
				})
			}
			list.OnShortcut(0, ui.KeyEnter, func() { a.activateModelRow(a.modelRows(), a.modelCursor) })
		})
	}
	if a.modelCatalogReplacesList() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(modelPickerGap), s.Align(s.Start)).Children(func() {
			if modelsOnLeft {
				models()
				providers()
			} else {
				providers()
				models()
			}
		})
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(leftHeight)).Children(func() {
		providers()
		if modelsOnLeft {
			providerCard.Style(s.Margin(0, 0, 0, modelWidth+modelPickerGap))
		}
		ui.Show(func() bool {
			revision.Get()
			return a.picker == nil || a.modelProvider != "" || providerID != ""
		}, models)
	})
}

func (a *composerController) modelSearchVisible() bool {
	providerID := a.modelProvider
	if providerID == "" {
		providerID = a.selectedProvider().ID
	}
	count := 0
	for _, model := range a.pickerModels() {
		if model.ProviderID == providerID {
			count++
		}
	}
	return a.modelSearchOpen || count > 7
}

func (a *composerController) hasModelOptions() bool {
	if a.picker != nil {
		return false
	}
	effort := a.reasoningChoice()
	for _, option := range a.selectedModel().Options {
		if option.ID != effort.option.ID {
			return true
		}
	}
	return false
}

func (a *composerController) modelSearchInput() {
	palette := a.modelPopupPalette()
	// TODO(mygo 1.0): .BorderColor(palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Style(s.Height(40), s.NoShrink(true), s.Width(s.Fill), s.Padding(0, 10), s.Gap(8), s.Align(s.Center), s.BorderColor(palette.Border), s.BorderWidth(0, 0, 1, 0)).Children(func() {
		// TODO(mygo 1.0): .TextColor(palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(14), s.Height(14), s.TextColor(palette.Muted)).Children(func() { icon("magnifer", 14) })
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep a.modelQuery in a *ui.Signal and pass it
		// TODO(mygo 1.0): .PlaceholderColor(palette.Faint) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PlaceholderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		query := ui.NewSignal(a.modelQuery)
		input := ui.TextInputBase(query).Placeholder(tr("Search models…")).OnTextKey(func(k ui.TextKey) bool {
			rows := a.modelRows()
			if len(rows) > 0 && (a.modelCursor < 0 || a.modelCursor >= len(rows)) {
				a.modelCursor = 0
			}
			switch k.Key {
			case ui.KeyDown, ui.KeyUp:
				if len(rows) > 0 {
					delta := 1
					if k.Key == ui.KeyUp {
						delta = -1
					}
					a.modelCursor = (a.modelCursor + delta + len(rows)) % len(rows)
					a.revealModelCursor()
				}
				return true
			case ui.KeyEnter:
				a.activateModelRow(rows, a.modelCursor)
				return true
			}
			return false
		})
		input.Key("model-search").Label(tr(a.controlLabel("Search models"))).Style(s.PlaceholderColor(palette.Faint), s.CaretWidth(2), s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase)), s.FontFeatures(design.ReferenceFontFeatures()), s.LineHeight(1.5)).AutoFocus()
		input.OnChange(func() {
			a.modelQuery = query.Peek()
			a.modelCursor = 0
			if len(a.modelRows()) == 0 {
				a.modelCursor = -1
			}
			a.refreshModelRows()
			a.revealModelCursor()
		})
		revision, _ := a.modelListSignals()
		ui.Watch(revision.Get, func(_, _ uint64) { query.Set(a.modelQuery) })
		ui.Watch(a.modelSearch.focusRequests().Get, func(request, previous uint64) {
			if request != previous {
				input.Focus()
			}
		})
	})
}

func modelSelectionColor(palette design.Tokens) s.Color {
	alpha := float32(.06)
	if palette.Dark {
		alpha = .11
	}
	return design.Wash(palette.Dark, alpha).Over(palette.Dialog)
}

type modelRow struct {
	model    contracts.Model
	provider contracts.Provider
}

func (a *composerController) pickerProviderName(p contracts.Provider) string {
	if p.ID == contracts.VirtualRouteProviderID {
		return a.t("Virtual routes")
	}
	return p.Name
}

func (a *composerController) modelRows() []modelRow {
	var rows []modelRow
	query := strings.ToLower(strings.TrimSpace(a.modelQuery))
	providerID := a.modelProvider
	if providerID == "" {
		providerID = a.selectedProvider().ID
	}
	for _, provider := range a.pickerProviders() {
		if !a.modelProviderOffered(provider) {
			continue
		}
		for _, model := range a.pickerModels() {
			if model.ProviderID != provider.ID {
				continue
			}
			if provider.ID != providerID {
				continue
			}
			matches := true
			for _, word := range strings.Fields(query) {
				if !strings.Contains(strings.ToLower(model.Label+" "+model.Description+" "+a.pickerProviderName(provider)), word) {
					matches = false
					break
				}
			}
			if matches {
				rows = append(rows, modelRow{model, provider})
			}
		}
	}
	return rows
}

func (a *composerController) modelGroupButton(id, label string) ui.Element {
	current := a.modelProvider
	if current == "" {
		current = a.selectedProvider().ID
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	b := designsystem.PromptChoice(current == id).Key("model-provider:" + id).Style(s.Width(s.Fill)).Label(label).Children(func() {
		for _, provider := range a.pickerProviders() {
			if provider.ID == id {
				providerLogo(provider.Logo, 16)
				break
			}
		}
		ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		if a.selectedModel().ProviderID == id {
			icon("check", 12)
		}
		ui.Box().Style(s.Grow(1))
		icon("alt-arrow-right", 12)
	})
	b.OnHover(func(in bool) {
		if in {
			a.browseModelProvider(id)
		}
	})
	b.OnClick(func() {
		a.browseModelProvider(id)
		if a.modelSearchVisible() {
			a.modelSearch.requestFocus()
		}
	})
	return b
}

func (a *composerController) browseModelProvider(id string) {
	if a.modelProvider == id {
		return
	}
	a.modelProvider = id
	a.modelQuery = ""
	a.modelCursor = 0
	a.refreshModelRows()
	a.revealModelCursor()
}

func (a *composerController) openModelSettings() {
	a.setModelMenu(false)
	a.setEffortMenu(false)
	if a.state.Runtime == nil {
		a.navigate("settings/Providers")
		return
	}
	a.navigate("settings/Model settings")
}
