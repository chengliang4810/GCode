package desktop

import (
	"fmt"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type modelMetrics = contracts.ModelMetrics

type conversationMetrics struct {
	totals             contracts.ModelRequestTotals
	models             []modelMetrics
	turns              int
	generationDuration time.Duration
	wallDuration       time.Duration
	wallKnown          bool
	toolDuration       time.Duration
	running            bool
}

// The core owns and persists all aggregates. Rendering reads a typed projection;
// only an active wall clock depends on the current time.
func (a *App) metricsFor(sessionID, turnID string) conversationMetrics {
	metrics := a.state.Metrics[sessionID]
	saved := metrics.Own
	if turnID != "" {
		saved = metrics.OwnTurns[turnID]
	}
	now := time.Time{}
	if !saved.RunningSince.IsZero() {
		now = a.metricsNow()
	}
	elapsed, known := saved.Elapsed(now)
	return conversationMetrics{
		totals: saved.Totals, models: saved.Models, turns: saved.Turns,
		generationDuration: saved.GenerationDuration, wallDuration: elapsed,
		wallKnown: known, toolDuration: saved.ToolDuration, running: !saved.RunningSince.IsZero(),
	}
}

func (a *App) metricsNow() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func metricsAvailable(stats conversationMetrics) bool {
	t := stats.totals
	_, cache := t.CacheHitFraction()
	return t.Requests > t.UnknownUsage || t.Input+t.Output > 0 || stats.generationDuration > 0 || cache
}

func (a *App) metricNumber(n int64) string {
	if a.state.Settings.General.Language == "zh-CN" {
		for _, unit := range []struct {
			divisor int64
			suffix  string
		}{{100_000_000, "亿"}, {10_000, "万"}, {1_000, "千"}} {
			if n >= unit.divisor {
				return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/float64(unit.divisor)), ".0") + unit.suffix
			}
		}
	}
	return compactUsage(n)
}

func (a *App) metricTokens(n int64, unknown bool) string {
	if unknown && n == 0 {
		return "—"
	}
	number := a.metricNumber(n)
	return fmt.Sprintf(tr("%s Token"), number)
}

func metricCache(t contracts.ModelRequestTotals) string {
	if value, known := t.CacheHitFraction(); known {
		return fmt.Sprintf("%.1f%%", value*100)
	}
	return "—"
}

func metricSpeed(t contracts.ModelRequestTotals) string {
	if value, known := t.TokensPerSecond(); known {
		return fmt.Sprintf(tr("%s Token/s"), strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0"))
	}
	return "—"
}

func metricDuration(duration time.Duration, known bool) string {
	if !known {
		return "—"
	}
	return i18n.Duration(i18n.English, duration.Milliseconds())
}

type metricPanelState struct {
	hoverPanelState
	timing bool
}

func (a *App) conversationMetricsView(sessionID string) {
	if sessionID != "" {
		stats := a.metricsFor(sessionID, "")
		if metricsAvailable(stats) {
			a.metricsGroup("conversation-metrics:"+sessionID, stats, false)
		}
	}
}

func (a *App) replyMetricsView(message contracts.Message) bool {
	if message.TurnID == "" {
		return false
	}
	stats := a.metricsFor(message.SessionID, message.TurnID)
	if stats.totals.Requests == 0 {
		return false
	}
	return a.metricsGroup("reply-metrics:"+message.ID, stats, true)
}

func (a *App) metricsGroup(scope string, stats conversationMetrics, reply bool) bool {
	c := ui.Current()
	if stats.running {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(time.Second)
	}
	// TODO(mygo 1.0): .Gap(design.Metrics().Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	group := ui.Row().Key(scope).Style(s.MinWidth(0), s.Gap(design.Metrics().Gap), s.Align(s.Center)).
		Label(tr("Conversation statistics"))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	state := ui.Local(group, "panel", func() metricPanelState { return metricPanelState{} })
	t := stats.totals
	tokens := a.metricTokens(t.Input+t.Output, t.UnknownUsage > 0 || t.Unrecorded)
	duration := metricDuration(stats.wallDuration, stats.wallKnown)
	timeReading := []string{tr("Time taken") + " " + duration}
	usageReading := []string{tokens}
	if _, known := t.CacheHitFraction(); known {
		usageReading = append(usageReading, fmt.Sprintf(tr("Cache hit %s"), metricCache(t)))
	}
	hovered := false
	group.Children(func() {
		button := func(timing bool) {
			reading, label, glyph, kind := usageReading, tr("Conversation usage"), "metrics-database", "usage"
			if reply {
				label = tr("Turn usage")
				reading = []string{tr("Usage") + " " + tokens}
			}
			spoken := label + ": " + strings.Join(reading, ", ")
			if timing {
				reading, label, glyph, kind = timeReading, tr("Time taken"), "clock-circle", "time"
				spoken = timeReading[0]
			}
			selected := state.open && state.timing == timing
			// TODO(mygo 1.0): controlMetricButton no longer takes a context: give the key to the element it makes with .Key
			trigger := controlMetricButton(glyph, spoken, reading, selected)
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			pointer := trigger.Hovered()
			if pointer {
				hovered = true
				if (!state.suppressed || state.timing != timing) && (!state.open || state.timing != timing) {
					state.open, state.timing, state.keyboard = true, timing, false
					// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
					c.Invalidate()
				}
			}
			trigger.OnClick(func() {
				state.open, state.timing, state.suppressed, state.keyboard = true, timing, false, !pointer
			})
			selected = state.open && state.timing == timing
			if selected {
				// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
				width, height := c.Size()
				width = min(design.Metrics().PanelWidth, max(0, width-16))
				panel := a.footerPopover(trigger, &state.open, label, width, reply, func() {
					// TODO(mygo 1.0): .MaxHeight(min(design.Metrics().PanelMaxHeight, max(0, height-32))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MaxHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.ScrollView().Key(scope+":"+kind+"-panel").Style(s.Width(s.Fill), s.MaxHeight(min(design.Metrics().PanelMaxHeight, max(0, height-32)))).
						Label(label).Children(func() {
						controlMetricPanel(label).Children(func() {
							if timing {
								a.metricsTimePanel(scope, stats)
							} else {
								a.metricsUsagePanel(scope, stats, reply)
							}
						})
					})
				})
				// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
				hovered = panel.Hovered() || hovered
				if !state.open {
					state.suppressed, state.keyboard = true, false
				}
			}
		}
		if reply {
			button(false)
			button(true)
		} else {
			button(true)
			button(false)
		}
	})
	state.finish(hovered)
	return state.open
}

func (a *App) metricsUsagePanel(scope string, stats conversationMetrics, reply bool) {
	t := stats.totals
	title := tr("Conversation usage")
	if reply {
		title = tr("Turn usage")
	}
	controlMetricHeading("metrics-database", title, a.metricTokens(t.Input+t.Output, t.UnknownUsage > 0 || t.Unrecorded))
	if reply && len(stats.models) == 1 {
		// TODO(mygo 1.0): controlMetricField no longer takes a context: give the key to the element it makes with .Key
		controlMetricField(tr("Provider / model"), stats.models[0].Provider, stats.models[0].ModelID)
	}
	a.metricsUsageFields(scope, t)
	if reply && len(stats.models) > 1 {
		for i, entry := range stats.models {
			// TODO(mygo 1.0): .Height(design.Controls().BorderWidth) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Width(s.Fill), s.Height(design.Controls().BorderWidth), s.Background(s.Palette.Border))
			modelScope := fmt.Sprintf("%s:model-%d", scope, i)
			// TODO(mygo 1.0): controlMetricField no longer takes a context: give the key to the element it makes with .Key
			controlMetricField(tr("Provider / model"), entry.Provider, entry.ModelID)
			a.metricsUsageFields(modelScope, entry.Totals)
		}
	}
}

func (a *App) metricsUsageFields(scope string, t contracts.ModelRequestTotals) {
	field := func(key, label, value string) {
		// TODO(mygo 1.0): controlMetricField no longer takes a context: give the key to the element it makes with .Key
		controlMetricField(tr(label), value)
	}
	tokens := func(key, label string, count int64, unknown bool) {
		exact := footerCount(uint64(count))
		value := a.metricTokens(count, unknown)
		// TODO(mygo 1.0): controlMetricField no longer takes a context: give the key to the element it makes with .Key
		field := controlMetricField(tr(label), value)
		if (!unknown || count != 0) && exact != a.metricNumber(count) {
			field.Tooltip(exact)
		}
	}
	tokens("input", "Input Token", t.Input, t.UnknownUsage > 0 || t.Unrecorded)
	tokens("cached", "Cache read", t.CacheReadTokens, t.CacheRequests == 0)
	tokens("output", "Output Token", t.Output, t.UnknownUsage > 0 || t.Unrecorded)
	field("cache-hit", "Cache hit rate", metricCache(t))
}

func (a *App) metricsTimePanel(scope string, stats conversationMetrics) {
	t := stats.totals
	duration := metricDuration(stats.wallDuration, stats.wallKnown)
	controlMetricHeading("clock-circle", tr("Time taken"), duration)
	field := func(key, label, value string) {
		// TODO(mygo 1.0): controlMetricField no longer takes a context: give the key to the element it makes with .Key
		controlMetricField(tr(label), value)
	}
	field("rounds", "Rounds / steps", fmt.Sprintf(tr("%d rounds %d steps"), stats.turns, t.Requests))
	field("model-time", "Model request time", metricDuration(t.RequestDuration, t.TimedRequests > 0))
	field("tool-time", "Tool time", metricDuration(stats.toolDuration, true))
	latency := time.Duration(0)
	if t.FirstTokenRequests > 0 {
		latency = t.FirstTokenLatency / time.Duration(t.FirstTokenRequests)
	}
	field("first-token", "Average first-token wait", metricDuration(latency, t.FirstTokenRequests > 0))
	field("decode-time", "Decode time", metricDuration(stats.generationDuration, stats.generationDuration > 0))
	field("output-speed", "Output speed", metricSpeed(t))
}
