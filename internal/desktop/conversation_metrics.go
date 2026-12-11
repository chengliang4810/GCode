package desktop

import (
	"fmt"
	"reflect"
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
	clock              func() time.Duration
}

// The core owns and persists all aggregates. Rendering reads a typed projection;
// only an active wall clock depends on the current time.
func (a *App) metricsFor(sessionID, turnID string) conversationMetrics {
	metrics := a.state.Metrics[sessionID]
	saved := metrics.Own
	if turnID != "" {
		saved = metrics.OwnTurns[turnID]
	}
	return a.projectExecutionMetrics(saved)
}

func (a *App) projectExecutionMetrics(saved contracts.ExecutionMetrics) conversationMetrics {
	now := time.Time{}
	if !saved.RunningSince.IsZero() {
		now = a.metricsNow()
	}
	elapsed, known := saved.Elapsed(now)
	var clock func() time.Duration
	if known && !saved.RunningSince.IsZero() {
		wall := contracts.ExecutionMetrics{
			WallKnown:    true,
			WallDuration: saved.WallDuration,
			RunningSince: saved.RunningSince,
		}
		clock = func() time.Duration {
			elapsed, _ := wall.Elapsed(a.metricsNow())
			return elapsed
		}
	}
	return conversationMetrics{
		totals: saved.Totals, models: saved.Models, turns: saved.Turns,
		generationDuration: saved.GenerationDuration, wallDuration: elapsed,
		wallKnown: known, toolDuration: saved.ToolDuration, clock: clock,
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
	return fmt.Sprintf(a.t("%s Token"), number)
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

func (a *App) conversationMetricsView(sessionID string) {
	if sessionID == "" {
		return
	}
	read := a.metricsReader(sessionID, "")
	ui.Show(func() bool { return metricsAvailable(read()) }, func() {
		a.metricsGroup("conversation-metrics:"+sessionID, read, false)
	})
}

func (a *App) metricsReader(sessionID, turnID string) func() conversationMetrics {
	if a.conversationMetricsRevision == nil {
		a.conversationMetricsRevision = ui.NewSignal(uint64(0))
	}
	saved := ui.NewMemoFunc(func() contracts.ExecutionMetrics {
		a.conversationMetricsRevision.Get()
		metrics := a.state.Metrics[sessionID]
		if turnID != "" {
			return metrics.OwnTurns[turnID]
		}
		return metrics.Own
	}, func(left, right contracts.ExecutionMetrics) bool { return reflect.DeepEqual(left, right) })
	return func() conversationMetrics { return a.projectExecutionMetrics(saved.Get()) }
}

func (a *App) publishConversationMetrics() {
	if revision := a.conversationMetricsRevision; revision != nil {
		revision.Update(func(value uint64) uint64 { return value + 1 })
	}
}

func (a *App) replyMetricsView(message contracts.Message) func() bool {
	if message.TurnID == "" {
		return func() bool { return false }
	}
	read := a.metricsReader(message.SessionID, message.TurnID)
	open := ui.NewSignal(false)
	ui.Show(func() bool { return read().totals.Requests != 0 }, func() {
		visible := a.metricsGroup("reply-metrics:"+message.ID, read, true)
		ui.Watch(visible, func(shown, _ bool) { open.Set(shown) })
		ui.OnCleanup(func() { open.Set(false) })
	})
	return open.Get
}

func (a *App) metricsGroup(scope string, read func() conversationMetrics, reply bool) func() bool {
	c := ui.Current()
	viewport := c.Size()
	elapsed := ui.NewSignal(time.Duration(0))
	ui.WatchFunc(read, func(stats, _ conversationMetrics) {
		elapsed.Set(stats.wallDuration)
		if stats.clock == nil {
			return
		}
		var cancel func()
		var tick func()
		tick = func() {
			elapsed.Set(stats.clock())
			cancel = c.After(time.Second, tick)
		}
		cancel = c.After(time.Second, tick)
		ui.OnCleanup(func() { cancel() })
	}, nil)
	group := ui.Row().Key(scope).Style(s.MinWidth(0), s.Gap(design.Metrics().Gap), s.Align(s.Center)).
		Label(tr("Conversation statistics"))
	timingOpen := ui.NewSignal(false)
	usageOpen := ui.NewSignal(false)
	cacheLabel, usageLabel := tr("Cache hit %s"), tr("Usage")
	tokens := func() string {
		t := read().totals
		return a.metricTokens(t.Input+t.Output, t.UnknownUsage > 0 || t.Unrecorded)
	}
	cache := func() string {
		t := read().totals
		if _, known := t.CacheHitFraction(); known {
			return fmt.Sprintf(cacheLabel, metricCache(t))
		}
		return ""
	}
	usageReading := []func() string{tokens, cache}
	group.Children(func() {
		button := func(timing bool) {
			reading, label, glyph, kind := usageReading, tr("Conversation usage"), "metrics-database", "usage"
			visible, other := usageOpen, timingOpen
			if reply {
				label = tr("Turn usage")
				reading = []func() string{func() string { return usageLabel + " " + tokens() }}
			}
			if timing {
				visible, other = timingOpen, usageOpen
				label, glyph, kind = tr("Time taken"), "clock-circle", "time"
				reading = []func() string{func() string { return label + " " + metricDuration(elapsed.Get(), read().wallKnown) }}
			}
			spoken := func() string {
				if timing {
					return reading[0]()
				}
				parts := make([]string, 0, len(reading))
				for _, part := range reading {
					if value := part(); value != "" {
						parts = append(parts, value)
					}
				}
				return label + ": " + strings.Join(parts, ", ")
			}
			trigger := controlMetricButton(glyph, spoken, reading, visible.Get)
			var hover hoverPanelState
			decorate := bindHoverPanel(trigger, visible, &hover, func() { other.Set(false) })
			a.footerPopover(trigger, visible, label, design.Metrics().PanelWidth, reply, decorate, func() {
				ui.ScrollView().Key(scope+":"+kind+"-panel").Style(s.Width(s.Fill), s.MaxHeight(func() float32 {
					return min(design.Metrics().PanelMaxHeight, max(1, viewport.Get().Height-32))
				})).Label(label).Children(func() {
					controlMetricPanel(label).Children(func() {
						if timing {
							ui.Dynamic(func() {
								current := read()
								current.wallDuration = elapsed.Get()
								a.metricsTimePanel(scope, current)
							})
						} else {
							ui.Dynamic(func() { a.metricsUsagePanel(scope, read(), reply) })
						}
					})
				})
			})
		}
		button(!reply)
		button(reply)
	})
	return func() bool { return timingOpen.Get() || usageOpen.Get() }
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
