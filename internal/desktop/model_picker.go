package desktop

import (
	"maps"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"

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

func (a *composerController) effortPanelShortcuts() {
	c := ui.Current()
	for _, key := range []ui.Key{ui.KeyLeft, ui.KeyRight, ui.KeyHome, ui.KeyEnd} {
		// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
		c.OnShortcut(0, key, func() {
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
	if effort.option.ID != "" {
		a.pickModelOption(a.selectedModel(), effort.option, effort.levels[index])
		return
	}
	a.reasoning = effort.levels[index]
	a.effortReason = a.reasoning
	a.effortValue = float64(index)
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
	palette.Dialog = design.FloatingSurface(a.palette, a.state.Settings.Appearance.Surface, c.Vibrancy())
	return palette
}

// modelPickerColumns measures each card from its own content, as the
// reference picker does, so a fixed split cannot truncate long model names.
func (a *composerController) modelPickerColumns() (providerWidth, modelWidth float32) {
	c := ui.Current()
	fontSize := design.TextSize(design.TextBase)
	measure := func(text string, weight int) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		advance, _ := c.MeasureText(0, ui.Span{Text: text, Style: s.Of(s.Font(c.Theme().Font), s.FontSize(fontSize), s.FontWeight(s.Weight(weight)), s.FontFeatures("kern=0"))})
		return advance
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

func (a *composerController) modelPopover(anchor ui.Element) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.modelMenu in a *ui.Signal and pass it
	return ui.PopoverBase(anchor, &a.modelMenu, func(panel ui.Element) {
		panel.OnShortcut(ui.Cmd, ui.KeyF, func() { a.modelSearchOpen = true; a.modelSearch.Focus() })
		if a.picker == nil {
			a.modelOptionsShortcuts()
		}
		budget := promptMenuHeight(panel, anchor)
		below := false
		if a.picker != nil {
			budget, below = composerMenuPlacement(panel, anchor, true, false)
		}
		placeComposerSelector(panel, anchor, below)
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		viewportWidth, _ := c.Size()
		providerWidth, modelWidth := a.modelPickerColumns()
		trigger := anchor.Bounds()
		if a.picker == nil {
			providerWidth = max(providerWidth, trigger.W)
		}
		availableWidth := max(float32(0), viewportWidth-2*composerSelectorInset)
		width := min(providerWidth+modelPickerGap+modelWidth, modelPickerMaxWidth, availableWidth)
		providerWidth = min(providerWidth, max(float32(0), width-modelPickerGap))
		if a.picker != nil {
			providerWidth = min(providerWidth, width*.55)
		}
		modelWidth = max(float32(0), width-providerWidth-modelPickerGap)
		providerOffset := providerWidth / 2
		// Keep the provider card's centerline on the trigger. The model list
		// goes beside it, to the right unless the window lacks that room.
		center := trigger.X + trigger.W/2
		modelsOnLeft := center+width-providerOffset > viewportWidth-composerSelectorInset
		if modelsOnLeft {
			providerOffset = width - providerOffset
		}
		left := max(composerSelectorInset, min(center-providerOffset, viewportWidth-width-composerSelectorInset))
		// MyGo applies relative offsets after snapping the end-aligned popup.
		// Offset from that fitted origin so the two cards stay inside the window.
		right := trigger.X + trigger.W
		attachedLeft := right - width
		if right > viewportWidth {
			attachedLeft = viewportWidth - width - composerSelectorInset
		}
		if attachedLeft < 0 {
			attachedLeft = composerSelectorInset
		}
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		panel.Left(left - attachedLeft)
		// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Label(tr(a.controlLabel("Model picker"))).Width(width).MaxHeight(budget).Padding(0).FontWeight(500)
		a.modelListPanel(budget, providerWidth, modelWidth, modelsOnLeft)
	})
}

func placeComposerSelector(panel, anchor ui.Element, below bool) {
	if below {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
		panel.AttachTo(anchor, s.AnchorBottomEnd, s.AnchorTopEnd).Margin(6, 0, 0, 0)
	} else {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.AttachTo(anchor, s.AnchorTopEnd, s.AnchorBottomEnd).Margin(0, 0, 6, 0)
	}
	// TODO(mygo 1.0): .SnapToWindow is not in 1.0: see docs/ui/migration.md
	panel.SnapToWindow(composerSelectorInset)
}

func (a *composerController) reasoningTrigger() (anchor, panel ui.Element) {
	c := ui.Current()
	effort := a.reasoningChoice()
	if len(effort.levels) == 0 {
		a.effortMenu = false
		return ui.Element{}, ui.Element{}
	}
	label := "Reasoning"
	if effort.unavailable == "" {
		label = effort.label()
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	button := designsystem.ComposerTrigger(c.Key("reasoning-trigger"), designsystem.ComposerReasoningTrigger, a.effortMenu, a.palette.Hover).
		Label(tr(a.controlLabel("Select reasoning effort"))).Tooltip(tr(a.controlLabel("Reasoning effort")))
	button.Children(func() {
		icon("brain", 14)
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
	})
	button.OnClick(func() {
		a.effortMenu = !a.effortMenu
		if a.effortMenu {
			a.modelMenu = false
		}
	})
	return button, a.reasoningPopover(button)
}

func (a *composerController) reasoningPopover(anchor ui.Element) ui.Element {
	// TODO(mygo 1.0): ui.PopoverBase takes a signal in 1.0, not a pointer: keep a.effortMenu in a *ui.Signal and pass it
	return ui.PopoverBase(anchor, &a.effortMenu, func(panel ui.Element) {
		budget, below := composerMenuPlacement(panel, anchor, a.sessionID == "", false)
		placeComposerSelector(panel, anchor, below)
		// The panel carries the overlay shadow and clips nothing, so the shadow
		// is not cut at the card's edge. The card inside it keeps the rounding,
		// the padding and the clip the scrolling content needs.
		// TODO(mygo 1.0): .FontWeight is an attribute now: put s.FontWeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Label(tr(a.controlLabel("Reasoning picker"))).Width(256).MaxHeight(budget).Radius(12).FontWeight(500)
		if !a.frosted() {
			panel = design.OverlayShadow(panel)
		}
		// TODO(mygo 1.0): .MaxHeight(budget) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		card := ui.Column().Style(s.Width(s.Fill), s.MaxHeight(budget), s.Padding(4), s.Radius(12), s.Overflow(s.Clip))
		a.floatingSurface(card, 12)
		card.Children(func() {
			// TODO(mygo 1.0): .MaxHeight(max(float32(0), budget-10)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(max(float32(0), budget-10))).Focusable().KeepFocus().AutoFocus().Children(func() { a.effortPanel() })
		})
	})
}

func (a *composerController) modelOptionsPanel() {
	model := a.selectedModel()
	effort := a.reasoningChoice()
	fastOption, fastOn, fastOff, fast := a.fastModelOption(model)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if fastOption.ID != "" {
		ui.Row().Style(s.Height(32), s.Width(s.Fill), s.Padding(0, 8), s.Justify(s.End)).Children(func() {
			if fastOption.ID != "" {
				glyph, hint := "fast-tier", "Fast mode off — turn it on"
				color := a.palette.Muted
				if fast {
					glyph, hint, color = "fast-tier-bold", "Fast mode on — turn it off", a.palette.Accent
				}
				// The fast-mode control is one of the composer's circular 28px
				// icon buttons, so its corner is half the target — the same
				// shape the attach and send buttons use beside the input.
				const fastButtonSize float32 = 28
				// TODO(mygo 1.0): ui.ToggleBase takes a signal in 1.0, not a pointer: keep fast in a *ui.Signal and pass it
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				button := ui.ToggleBase(&fast).Style(s.Width(fastButtonSize), s.Height(fastButtonSize), s.Radius(fastButtonSize/2), s.Align(s.Center), s.Justify(s.Center), s.TextColor(color)).Role(ui.RoleButton).Label(tr(a.controlLabel("Fast mode"))).Tooltip(tr(hint))
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if button.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					button.Background(a.palette.Hover)
				}
				button.Children(func() { icon(glyph, 15) }).OnClick(func() {
					choice := fastOff
					if fast {
						choice = fastOn
					}
					a.pickModelOption(model, fastOption, choice)
				})
			}
		})
	}

	a.modelOptionRows(model, fastOption.ID, effort.option.ID)
}

func (a *composerController) modelOptionsShortcuts() {
	c := ui.Current()
	model := a.selectedModel()
	fastOption, fastOn, fastOff, fast := a.fastModelOption(model)
	// TODO(mygo 1.0): c.OnShortcut is gone: ui.Shortcut(mods, key, fn), for as long as the component is shown; for the keys while the focus is inside an element, el.OnShortcut(mods, key, fn)
	c.OnShortcut(0, ui.KeyF, func() {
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
	a.effortPanelShortcuts()
	model := a.selectedModel()
	effort := a.reasoningChoice()
	levels := effort.levels
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(levels) > 0 {
		ui.Text(tr(effort.label())).Style(s.FontSize(design.TextSize(design.TextBase)), s.Margin(4, 8))
		value := levels[effort.selected]
		if a.effortModel != model.ID || a.effortReason != value {
			a.effortValue = float64(effort.selected)
			a.effortModel, a.effortReason = model.ID, value
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(2, 8, 4, 8)).Children(func() {
			// TODO(mygo 1.0): ui.SliderBase takes a signal in 1.0, not a pointer: keep a.effortValue in a *ui.Signal and pass it
			slider := ui.SliderBase(&a.effortValue, 0, float64(len(levels)-1), ui.SliderOptions{Step: 1}).Key("effort-slider").Label(tr(a.controlLabel("Reasoning effort"))).Style(s.Height(36), s.Width(s.Fill), s.Padding(0, 22))
			// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
			pressed := slider.Pressed()
			still := a.reduceMotion() || c.Instant()
			paint := a.effortMotion.paint(effort.selected, len(levels), pressed, still, a.effortLive())
			if pressed {
				// A drag carries the fill under the pointer; letting go eases
				// it to the stop the pointer landed on.
				if fraction, ok := effortPointerFraction(slider); ok {
					paint.fraction = fraction
					a.effortMotion.front.jump(c.Now(), fraction)
				}
			}
			slider.Children(func() { a.reasoningSliderMaterial(paint) }).OnChange(func() {
				a.pickReasoningChoice(effort, max(0, min(len(levels)-1, int(math.Round(a.effortValue)))))
			})
		})
	}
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
		// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .LinearGradient is an attribute now: put ui.GradientFill(…) in the element's Style, given a signal or a function of the state
		return plate.LinearGradient(modelVerticalGradient(white.Alpha(.08), white.Alpha(.05))).Border(1, white.Alpha(.09)).InsetShadow(0, 1, 0, 0, white.Alpha(.07))
	}
	// TODO(mygo 1.0): .InsetShadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color, Inset: true}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .LinearGradient is an attribute now: put ui.GradientFill(…) in the element's Style, given a signal or a function of the state
	return plate.LinearGradient(modelVerticalGradient(black.Alpha(.075), black.Alpha(.04))).Border(1, black.Alpha(.08)).InsetShadow(0, 1, 2*2, 0, black.Alpha(.08)).InsetShadow(0, -1, 0, 0, white.Alpha(.55))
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
	plate := ui.Box().Style(s.Radius(16), ui.GradientFill(modelVerticalGradient(white, s.RGB(246, 246, 246))), s.BorderWidth(1), s.BorderColor(black.Alpha(rim)), s.Shadow(s.BoxShadow{X: 0, Y: 1, Blur: 0, Spread: 0, Color: white.Alpha(.8), Inset: true}))
	// The source lays the halo and the press under the handle, so they go on
	// first and the handle's own drop stays over them.
	if halo > .001 {
		glow := effort.Colors[2].Alpha(.35 * halo)
		if effort.Light {
			glow = black.Alpha(.12 * halo)
		}
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		plate.Shadow(0, 1, 2*10, 0, glow)
	}
	if press > .001 {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		plate.Shadow(0, 2*press, 2*8, 0, black.Alpha(.12*press))
	}
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	plate.Shadow(0, 1, 2*2, 0, black.Alpha(drop))
	if !palette.Dark {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		plate.Shadow(0, 2, 2*6, 0, black.Alpha(.06))
	}
	return plate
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
		element.Height(lineHeight).FixedLineHeight(lineHeight).AlignSelf(s.Start).Top(top)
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
			value := a.modelOptionValue(model, option)
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			c.Key("model-option:" + model.ID + "/" + option.ID)
			row := ui.ButtonBase().Style(s.Height(height), s.Width(s.Fill), s.Padding(0, 8), s.Radius(7), s.Align(s.Center), s.Justify(s.Start), s.Gap(10)).Label(a.controlLabel(option.Label))
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			if row.Hovered() {
				// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
				row.Background(modelSelectionColor(a.modelPopupPalette()))
			}
			row.Menu(func(menu *ui.Menu) {
				for _, choice := range option.Choices {
					menu.Item(tr(modelOptionChoiceLabel(option, choice))).Checked(value == choice).OnClick(func() {
						a.pickModelOption(model, option, choice)
					})
				}
			}).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Text.Alpha(.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				modelOptionText(option.Label, fontSize, height, pixelSnap).Style(s.TextColor(a.palette.Text.Alpha(.9)), s.Grow(1), s.MinWidth(0))
				label := tr(modelOptionChoiceLabel(option, value))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				valueText := modelOptionText(label, fontSize, height, pixelSnap).Style(s.TextColor(a.palette.Muted), s.MaxWidth(100), s.MinWidth(0))
				if pixelSnap {
					// The source text's intrinsic width is ceil(advance); the label
					// then grows into the remaining space before the value/chevron.
					// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
					advance, _ := c.MeasureText(0, ui.Span{Text: label, Style: s.Of(s.Font(c.Theme().Font), s.FontSize(fontSize), s.FontWeight(500), s.FontFeatures("kern=0"))})
					// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
					valueText.Width(min(float32(100), float32(math.Ceil(float64(advance)))))
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(s.Width(12), s.Height(12), s.TextColor(a.palette.Muted)).Children(func() { icon("alt-arrow-right", 12) })
			})
		}
	})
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
	a.modelList.ScrollIntoView(a.modelCursor)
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
	a.modelMenu = false
}

// The provider rail owns the overlay's height. The attached model card remains
// in the same overlay for focus/dismissal, but cannot move the provider rail.
func (a *composerController) modelListPanel(budget, providerWidth, modelWidth float32, modelsOnLeft bool) {
	c := ui.Current()
	palette := a.modelPopupPalette()
	rows := a.modelRows()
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
	searchHeight := float32(0)
	if a.modelSearchVisible() {
		searchHeight = 40
	}
	optionHeight := float32(0)
	if a.hasModelOptions() {
		optionHeight = 120
	}
	// One list row is a 32px row plus the list's 2px gap; the estimate rounds
	// that up onto the 4px geometry grid, so a full list is never budgeted
	// shorter than it draws.
	height := min(float32(max(1, min(7, len(rows))))*36+8+searchHeight+optionHeight, budget)
	if a.picker == nil && a.modelCatalogReplacesList() {
		height = min(float32(180), budget)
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
	var providerCard, activeProvider ui.Element
	providers := func() {
		var surface ui.Element
		providerCard, surface = card("model-provider-menu")
		// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		providerCard.Width(providerWidth).Height(leftHeight).Shrink(0)
		surface.Children(func() {
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
				if a.picker != nil {
					for _, option := range a.picker.choices {
						label := tr(option.label)
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						designsystem.PromptChoice(c.Key("model-special:"+option.value), false).FillWidth().Label(tr("Choose ") + label).Children(func() {
							ui.Text(label).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
							if a.modelID == option.value {
								icon("check", 12)
							}
						}).OnClick(func() { a.chooseSettingsModel(option.value) })
					}
				}
				for _, provider := range a.pickerProviders() {
					if a.modelProviderOffered(provider) {
						row := a.modelGroupButton(provider.ID, a.pickerProviderName(provider))
						if provider.ID == providerID {
							activeProvider = row
						}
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
				{"model-route-settings", "Configure virtual routes", "fork", func() { a.modelMenu, a.effortMenu = false, false; a.navigate("settings/Virtual routes") }},
			} {
				designsystem.PromptChoice(c.Key(action.key), false).FillWidth().Label(tr(action.label)).Children(func() {
					icon(action.glyph, 14)
					ui.Text(tr(action.label)).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
				}).OnClick(action.open)
			}
		})
	}
	models := func() {
		modelCard, surface := card("model-list-menu")
		modelCard.Width(modelWidth).Height(height)
		// Measure only scalar geometry across frames. The browsed row may move
		// inside its scroll rail; clamp the submenu above the trigger independently.
		providerBounds, rowBounds := providerCard.Bounds(), activeProvider.Bounds()
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		measurement := ui.Local(modelCard, "provider-row-geometry", func() [2]ui.Rect { return [2]ui.Rect{} })
		next := [2]ui.Rect{providerBounds, rowBounds}
		if *measurement != next {
			*measurement = next
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(time.Millisecond)
		}
		offset := min(max(float32(0), rowBounds.Y-providerBounds.Y-4), max(float32(0), leftHeight-height))
		if modelsOnLeft {
			modelCard.AttachTo(providerCard, s.AnchorTopStart, s.AnchorTopEnd).Left(-modelPickerGap)
		} else {
			modelCard.AttachTo(providerCard, s.AnchorTopEnd, s.AnchorTopStart).Left(modelPickerGap)
		}
		modelCard.Margin(offset, 0, 0, 0).SnapToWindow(8)
		surface.Children(func() {
			if a.picker == nil && a.modelCatalogState(max(float32(0), height-10)) {
				return
			}
			if a.hasModelOptions() {
				defer func() {
					// TODO(mygo 1.0): .MaxHeight(min(float32(120), height*.4)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					// TODO(mygo 1.0): .BorderColor(palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.ScrollView().Style(s.NoShrink(true), s.Width(s.Fill), s.MaxHeight(min(float32(120), height*.4)), s.BorderColor(palette.Border), s.BorderWidth(1, 0, 0, 0)).Children(func() { a.modelOptionsPanel() })
				}()
			}
			if a.modelSearchVisible() {
				a.modelSearchInput()
			}
			if len(rows) == 0 {
				a.modelCursor = -1
				ui.Column().Style(s.Width(s.Fill), s.Grow(1), s.Padding(8), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					// TODO(mygo 1.0): .TextColor(palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("No models found")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(palette.Muted))
				})
				return
			}
			if a.modelCursor >= len(rows) || a.modelCursor < 0 {
				a.modelCursor = 0
			}
			a.modelList.Key = func(i int) any { return rows[i].model.ID }
			a.modelList.Label = func(i int) string { return rows[i].model.Label }
			// The keyboard cursor is navigation state, not a committed model.
			// Native List selection would paint it before the pointer arrives.
			a.modelList.Selected = nil
			// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
			list := ui.List(&a.modelList, len(rows), func(i int) {
				row := rows[i]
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
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if button.Hovered() {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					button.Background(a.palette.Hover)
				}
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				if button.Hovered() {
					a.modelCursor = i
				}
				button.Children(func() {
					title := ui.Text(m.Label).Style(s.MinWidth(0), s.Shrink(1), s.SingleLine(true), s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
					// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
					ui.TooltipWhenTruncated(button, title, m.Label)
					ui.Box().Style(s.Width(12), s.Height(12)).Children(func() {
						if a.modelID == m.ID {
							icon("check", 12)
						}
					})
				}).OnClick(func() { a.activateModelRow(rows, i) })
			}).Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Gap(2)).Focusable()
			if !a.modelSearchVisible() {
				list.AutoFocus().KeepFocus()
			}
			for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd, ui.KeyPageUp, ui.KeyPageDown} {
				list.OnShortcut(0, key, func() {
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
					a.modelList.ScrollIntoView(a.modelCursor)
				})
			}
			list.OnShortcut(0, ui.KeyEnter, func() { a.activateModelRow(rows, a.modelCursor) })
		})
	}
	// TODO(mygo 1.0): .Height(leftHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Width(s.Fill), s.Height(leftHeight), s.Align(s.Start))
	if modelsOnLeft {
		// TODO(mygo 1.0): .Justify is an attribute now: put s.Justify(…) in the element's Style, given a signal or a function of the state
		row.Justify(s.End)
	}
	row.Children(func() {
		providers()
		if a.picker == nil || providerID != "" {
			models()
		}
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
		ui.TextInputBase(&a.modelQuery).Placeholder(tr("Search models…")).OnTextKey(func(k ui.TextKey) bool {
			a.modelQuery = k.Text()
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
					a.modelList.ScrollIntoView(a.modelCursor)
				}
				return true
			case ui.KeyEnter:
				a.activateModelRow(rows, a.modelCursor)
				return true
			}
			return false
		}).Key("model-search").Bind(&a.modelSearch).Label(tr(a.controlLabel("Search models"))).Style(s.PlaceholderColor(palette.Faint), s.CaretWidth(2), s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase)), s.LineHeight(1.5)).AutoFocus().OnChange(func() { a.modelCursor = 0; a.modelList.ScrollIntoView(0) })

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
	c := ui.Current()
	current := a.modelProvider
	if current == "" {
		current = a.selectedProvider().ID
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	b := designsystem.PromptChoice(c.Key("model-provider:"+id), current == id).FillWidth().Label(label).Children(func() {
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
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	wasHovered := ui.Local(b, "provider-hover", func() bool { return false })
	hovered := b.Hovered()
	if hovered && !*wasHovered && current != id {
		a.browseModelProvider(id)
		// The models card can precede this rail when it opens on the left.
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	*wasHovered = hovered
	b.OnClick(func() {
		a.browseModelProvider(id)
		if a.modelSearchVisible() {
			a.modelSearch.Focus()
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
	a.modelList.ScrollIntoView(0)
}

func (a *composerController) openModelSettings() {
	a.modelMenu, a.effortMenu = false, false
	if a.state.Runtime == nil {
		a.navigate("settings/Providers")
		return
	}
	a.navigate("settings/Model settings")
}
