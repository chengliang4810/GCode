package desktop

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) metricsFor(sessionID, turnID string) contracts.ExecutionMetrics {
	metrics := a.state.Metrics[sessionID]
	if turnID != "" {
		return metrics.Turns[turnID]
	}
	return metrics.Summary
}

func metricsAvailable(stats contracts.ExecutionMetrics) bool {
	t := stats.Totals
	return t.Requests > t.UnknownUsage || t.Input+t.Output > 0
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

func (a *App) metricsReader(sessionID, turnID string) func() contracts.ExecutionMetrics {
	revision := a.metricsRevision()
	saved := ui.NewMemoFunc(func() contracts.ExecutionMetrics {
		revision.Get()
		return a.metricsFor(sessionID, turnID)
	}, func(left, right contracts.ExecutionMetrics) bool { return reflect.DeepEqual(left, right) })
	return saved.Get
}

func (a *App) metricsRevision() *ui.Signal[uint64] {
	if a.conversationMetricsRevision == nil {
		a.conversationMetricsRevision = ui.NewSignal(uint64(0))
	}
	return a.conversationMetricsRevision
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
	ui.Show(func() bool { return read().Totals.Requests != 0 }, func() {
		visible := a.metricsGroup("reply-metrics:"+message.ID, read, true)
		ui.Watch(visible, func(shown, _ bool) { open.Set(shown) })
		ui.OnCleanup(func() { open.Set(false) })
	})
	return open.Get
}

func (a *App) metricsGroup(scope string, read func() contracts.ExecutionMetrics, reply bool) func() bool {
	c := ui.Current()
	viewport := c.Size()
	elapsed := ui.NewSignal(time.Duration(0))
	ui.WatchFunc(read, func(stats, _ contracts.ExecutionMetrics) {
		update := func(now time.Time) {
			duration, _ := stats.Elapsed(now)
			elapsed.Set(duration)
		}
		update(c.Now())
		if stats.WallKnown && !stats.RunningSince.IsZero() {
			everySecond(c, update)
		}
	}, nil)
	group := ui.Row().Key(scope).Style(s.MinWidth(0), s.Gap(design.Metrics().Gap), s.Align(s.Center)).
		Label(tr("Conversation statistics"))
	open := ui.NewSignal(false)
	label, prefix := tr("Conversation usage"), ""
	if reply {
		label, prefix = tr("Turn usage"), tr("Usage")+" "
	}
	timeLabel := tr("Time taken")
	showTime := func() {
		controlMetricElapsed(func() string {
			return timeLabel + " " + metricDuration(elapsed.Get(), read().WallKnown)
		}).Key(scope + ":time")
	}
	tokens := func() string {
		t := read().Totals
		return prefix + a.metricTokens(t.Input+t.Output, t.UnknownUsage > 0 || t.Unrecorded)
	}
	group.Children(func() {
		if !reply {
			showTime()
		}
		trigger := controlMetricButton(func() string { return label + ": " + tokens() }, tokens, open.Get).Key(scope + ":usage")
		a.footerPopover(trigger, open, label, design.Metrics().PanelWidth, reply, func() {
			designsystem.ScrollViewport(ui.NewScrollState()).Key(scope+":usage-panel").Style(s.Width(s.Fill), s.MaxHeight(func() float32 {
				return min(design.Metrics().PanelMaxHeight, max(1, viewport.Get().Height-32))
			})).Label(label).Children(func() {
				controlMetricPanel(label).Children(func() {
					ui.Dynamic(func() { a.metricsUsagePanel(scope, read(), reply) })
				})
			})
		})
		if reply {
			showTime()
		}
	})
	return open.Get
}

func (a *App) metricsUsagePanel(scope string, stats contracts.ExecutionMetrics, reply bool) {
	t := stats.Totals
	title := tr("Conversation usage")
	if reply {
		title = tr("Turn usage")
	}
	controlMetricHeading("metrics-database", title, a.metricTokens(t.Input+t.Output, t.UnknownUsage > 0 || t.Unrecorded))
	if reply && len(stats.Models) == 1 {
		controlMetricField(tr("Provider / model"), stats.Models[0].Provider, stats.Models[0].ModelID).Key(scope + ":model")
	}
	a.metricsUsageFields(scope, t)
	if reply && len(stats.Models) > 1 {
		for i, entry := range stats.Models {
			ui.Box().Style(s.Width(s.Fill), s.Height(design.Controls().BorderWidth), s.Background(s.Palette.Border))
			modelScope := fmt.Sprintf("%s:model-%d", scope, i)
			controlMetricField(tr("Provider / model"), entry.Provider, entry.ModelID).Key(modelScope)
			a.metricsUsageFields(modelScope, entry.Totals)
		}
	}
}

func (a *App) metricsUsageFields(scope string, t contracts.ModelRequestTotals) {
	field := func(key, label, value string) {
		controlMetricField(tr(label), value).Key(scope + ":" + key)
	}
	tokens := func(key, label string, count int64, unknown bool) {
		exact := footerCount(uint64(count))
		value := a.metricTokens(count, unknown)
		field := controlMetricField(tr(label), value).Key(scope + ":" + key)
		if (!unknown || count != 0) && exact != a.metricNumber(count) {
			field.Tooltip(exact)
		}
	}
	tokens("input", "Input tokens", t.Input, t.UnknownUsage > 0 || t.Unrecorded)
	tokens("cached", "Cache read", t.Cached, !t.CacheKnown)
	tokens("output", "Output tokens", t.Output, t.UnknownUsage > 0 || t.Unrecorded)
	field("cost", "Estimated cost", i18n.EstimatedCost(t.Cost.Amount, t.Cost.Incomplete || t.Unrecorded || t.UnknownUsage > 0))
}
