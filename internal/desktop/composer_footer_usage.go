package desktop

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type composerUsageState struct {
	session        string
	context        hoverPanelState
	contextVisible *ui.Signal[bool]
}

func footerCount(n uint64) string {
	s := strconv.FormatUint(n, 10)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

func footerContextDetails(usage contracts.ContextUsage, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	if usage.HasWindow() {
		if usage.Tokens != nil {
			remaining := uint64(0)
			if *usage.Window > *usage.Tokens {
				remaining = *usage.Window - *usage.Tokens
			}
			return i18n.In(lang, "%s / %s Token\n%s Token remaining", footerCount(*usage.Tokens), footerCount(*usage.Window), footerCount(remaining))
		}
		return i18n.In(lang, "%s Token capacity\nWaiting for context usage", footerCount(*usage.Window))
	}
	if usage.Tokens != nil {
		return i18n.In(lang, "%s Token used\nContext limit not reported", footerCount(*usage.Tokens))
	}
	return i18n.In(lang, "Context usage not reported by this harness yet")
}

func footerUsageColor(p design.Tokens, fraction float64) style.Color {
	if fraction >= .90 {
		return p.Danger
	}
	if fraction >= .75 {
		return p.Warning
	}
	return p.Muted
}

func (a *App) refreshUsageView() {
	if a.usageRevision != nil {
		a.usageRevision.Set(a.usageRevision.Peek() + 1)
	}
}

func (a *App) composerUsage(session contracts.Session, state *composerUsageState, side bool) {
	if state.contextVisible == nil || state.session != session.ID {
		*state = composerUsageState{session: session.ID, contextVisible: ui.NewSignal(false)}
	}
	if a.usageRevision == nil {
		a.usageRevision = ui.NewSignal(uint64(0))
	}
	ui.Row().Key("composer-usage:"+session.ID).Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		usage := ui.NewMemoFunc(func() contracts.ContextUsage {
			a.usageRevision.Get()
			return a.state.ContextUsage[session.ID]
		}, func(before, after contracts.ContextUsage) bool {
			return reflect.DeepEqual(before, after)
		})
		available := func() bool {
			value := usage.Get()
			return value.HasWindow() || value.Tokens != nil
		}
		ui.Watch(available, func(hasReading, _ bool) {
			if !hasReading {
				state.contextVisible.Set(false)
				state.context.open, state.context.keyboard = false, false
			}
		})
		ui.Show(available, func() {
			contextLabel := tr("Context usage")
			if side {
				contextLabel += tr(" in ") + session.Title
			}
			fraction := func() float64 {
				value, _ := usage.Get().Fraction()
				return value
			}
			color := func() style.Color {
				if value, known := usage.Get().Fraction(); known {
					return footerUsageColor(a.palette, value)
				}
				return a.palette.Faint
			}
			trigger := a.footerRing(contextLabel, "", fraction, color, a.palette.Faint, state.contextVisible.Get).Key("context-usage:" + session.ID)
			hover := bindHoverPanel(trigger, state.contextVisible, &state.context, func() {})
			a.footerPopover(trigger, state.contextVisible, "Context window menu", 360, false, hover, func() {
				ui.Dynamic(func() { a.footerContextCard(usage.Get()) })
			})
		})
	})
}

// Context counts follow the active language; unknown usage remains unknown.
func footerContextSummary(usage contracts.ContextUsage, language string) string {
	count := func(n uint64) string {
		if language == "zh-CN" && n >= 10000 {
			return strings.TrimSuffix(strconv.FormatFloat(float64(n)/10000, 'f', 1, 64), ".0") + "万"
		}
		return footerCount(n)
	}
	if !usage.HasWindow() {
		// A reported count without a capacity is still a real reading; only a
		// completely unreported usage is unknown. The used/capacity shape keeps
		// the unknown denominator explicit.
		if usage.Tokens == nil {
			return "—"
		}
		return count(*usage.Tokens) + "/—"
	}
	if usage.Tokens == nil {
		return "—/" + count(*usage.Window)
	}
	fraction, _ := usage.Fraction()
	return fmt.Sprintf("%s/%s (%.1f%%)", count(*usage.Tokens), count(*usage.Window), fraction*100)
}

func (a *App) footerContextCard(usage contracts.ContextUsage) {
	fraction, known := usage.Fraction()
	ui.Column().Style(style.Width(style.Fill), style.Padding(8), style.Gap(16)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(24), style.Align(style.Center), style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Context window")).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500), style.TextColor(a.palette.Text))
			ui.Box().Style(style.Grow(1))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(footerContextSummary(usage, a.state.Settings.General.Language)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.SingleLine(true), style.FontFeatures("tnum"))
		})
		// TODO(mygo 1.0): .Background(a.palette.Faint.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("context-capacity-progress").Label("context-capacity-progress").Style(style.Width(style.Fill), style.Height(8), style.Radius(4), style.Background(a.palette.Faint.Alpha(.12)), style.Overflow(style.Clip)).Tooltip(footerContextDetails(usage, a.state.Settings.General.Language)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			if !known || fraction <= 0 {
				return
			}
			bounds.W *= float32(min(1, max(0, fraction)))
			p.FillGradient(bounds, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{At: 0, Color: a.palette.Accent}, {At: .72, Color: a.palette.Accent}, {At: 1, Color: a.palette.Accent.Alpha(.6)}}}, 4)
		})
	})
}

func (a *App) footerRing(label, value string, fraction func() float64, arc func() style.Color, text style.Color, open func() bool) ui.Element {
	// TODO(mygo 1.0): .Radius(design.Controls().ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(style.Height(max(24, design.TextSize(design.TextSmall)*1.5)), style.Padding(0, 6), style.Radius(design.Controls().ButtonRadius), style.Gap(5), style.Align(style.Center), style.TextColor(text)).Label(tr(label))
	if value != "" {
		button.Tooltip(tr(label) + ": " + tr(value))
	}
	ink := style.Hex("#000000")
	if a.palette.Dark {
		ink = style.Hex("#ffffff")
	}
	fill := style.Background(ink.Alpha(.05))
	button.Style(style.Hover(fill), style.When(open, fill))

	track := a.palette.Faint.Alpha(.25)
	button.Children(func() {
		ring := ui.Box().Style(style.Width(16), style.Height(16))
		ring.Draw(func(p *ui.Painter, bounds ui.Rect) {
			paintFooterArc(p, bounds, 1, track)
			paintFooterArc(p, bounds, max(0, min(1, fraction())), arc())
		})
		ui.Effect(func() {
			fraction()
			arc()
			ring.Repaint()
		})
		if value != "" {
			ui.Text(value).Style(style.FontSize(design.TextSize(design.TextSmall)), style.SingleLine(true), style.FontFeatures("tnum"))
		}
	})
	return button
}

func paintFooterArc(p *ui.Painter, bounds ui.Rect, fraction float64, color style.Color) {
	if fraction <= 0 {
		return
	}
	steps := max(2, int(math.Ceil(64*fraction)))
	path := ui.Path{}
	for i := 0; i <= steps; i++ {
		angle := -math.Pi/2 + 2*math.Pi*fraction*float64(i)/float64(steps)
		x, y := bounds.X+bounds.W/2+6*float32(math.Cos(angle)), bounds.Y+bounds.H/2+6*float32(math.Sin(angle))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	p.StrokePath(&path, 1.8, color)
}

func (a *App) footerPopover(anchor ui.Element, open *ui.Signal[bool], label string, width float32, alignStart bool, decorate func(ui.Element), body func()) {
	align := style.End
	if alignStart {
		align = style.Start
	}
	viewport := ui.Current().Size()
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		panel.Label(tr(label)).Style(style.Padding(4), style.Gap(2), style.Radius(12), style.Overflow(style.Scroll),
			style.Width(func() float32 { return max(1, min(width, viewport.Get().Width-16)) }))
		if !a.frosted() {
			design.OverlayShadow(panel)
		}
		a.floatingSurface(panel, 12)
		if decorate != nil {
			decorate(panel)
		}
		panel.Children(body)
	}, ui.Placement{Side: ui.SideTop, Align: align, Offset: 6, EdgeMargin: 8})
}

func (a *App) footerHeading(label string) {
	size := design.TextSize(design.TextSmall)
	// TODO(mygo 1.0): .FixedLineHeight(a.footerTextHeight(size)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(trackedHeading(tr(label))).Style(style.Padding(6, 8, 4, 8), style.FontSize(size), style.FixedLineHeight(a.footerTextHeight(size)), style.TextColor(a.palette.Muted), style.FontWeight(500))
}

// GPUI's inherited phi leading is snapped to physical pixels before the
// column is sized. Unattached fixtures use their explicitly validated 1x grid.
func (a *App) footerTextHeight(size float32) float32 {
	scale := float32(1)
	if a.win != nil {
		scale = max(1, float32(mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor))
	}
	return float32(math.Ceil(float64(size*1.618034*scale)-.5)) / scale
}

// A tracked heading is gone: the interface tells hierarchy through weight and
// gray, and an all-caps micro label with widened letters only imitates it.
func trackedHeading(label string) string {
	return strings.TrimSpace(label)
}
