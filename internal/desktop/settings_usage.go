package desktop

import (
	"fmt"
	"time"

	"gcode/internal/appusage"
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type appUsageState struct {
	report contracts.ApplicationUsage

	errorText    string
	loading      bool
	revision     *ui.Signal[uint64]
	rangeDays    *ui.Signal[int]
	heatMode     *ui.Signal[string]
	breakdown    *ui.Signal[string]
	heatmap      []contracts.ApplicationUsageDay
	heatmapAt    time.Time
	window       []contracts.ApplicationUsageDay
	windowModels []appusage.Group
	windowAt     time.Time
	windowDays   int
}

func (a *App) refreshVisibleAppUsage() {
	if (a.route == "settings" && a.section == "Usage statistics" || a.menuBar.Window != nil && a.menuBar.Window.IsVisible()) && !a.appUsage.loading {
		a.refreshAppUsage()
	}
}

func (a *App) refreshAppUsage() {
	state := &a.appUsage
	if state.loading {
		return
	}
	a.menuBar.UsageDay = time.Now().Format("2006-01-02")
	reader, ok := a.service.(contracts.ApplicationUsageService)
	if !ok {
		state.errorText = "Application usage is unavailable: service does not support usage statistics."
		state.publish()
		a.syncMenuBarTitle()
		return
	}
	state.loading = true
	state.errorText = ""
	state.publish()
	// Snapshots are immutable projections; event application copies changed
	// slices. The worker owns only that projection, never UI contexts/elements.
	a.backgroundTask(func() func() {
		usage, err := reader.ReadApplicationUsage(a.ctx)
		return func() {
			state.loading = false
			defer func() {
				state.publish()
				if a.menuBar.UsageDirty {
					a.refreshMenuBarUsage()
				}
			}()
			if err != nil {
				state.errorText = err.Error()
				a.syncMenuBarTitle()
				return
			}
			state.report, state.errorText = usage, ""
			state.invalidateDerivedUsage()
			a.syncMenuBarTitle()
		}
	})
}

func (a *App) appUsageSettings() {
	a.menuBarSettings()
	ui.DynamicOn(a.appUsage.updates().Get, func(uint64) { a.appUsageReport() })
}

func (s *appUsageState) updates() *ui.Signal[uint64] {
	if s.revision == nil {
		s.revision = ui.NewSignal(uint64(0))
	}
	return s.revision
}

func (s *appUsageState) publish() {
	if s.revision != nil {
		s.revision.Update(func(revision uint64) uint64 { return revision + 1 })
	}
}

func (a *App) appUsageReport() {
	state := &a.appUsage
	if state.errorText != "" {
		ui.Text(state.errorText).Style(style.Width(style.Fill), style.TextColor(a.palette.Readable(a.palette.Danger)))
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
			secondaryButton(tr("Refresh")).Key("usage-refresh").Disabled(state.loading).OnClick(a.refreshAppUsage)
		})
		return
	}
	if state.report.GeneratedAt.IsZero() {
		ui.Text(tr("Loading usage…")).Style(style.TextColor(a.palette.Muted))
		return
	}
	// Refresh actions publish a complete report. Range and heatmap changes
	// operate on it locally and cannot reset the lifetime summary.
	summary := state.report.Summary
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Background(a.palette.Card), style.Radius(12)).Children(func() {
		for _, item := range []struct{ key, label, value string }{
			{"usage-total", "Total tokens", compactUsage(summary.Total)},
			{"usage-cost", "Estimated cost", i18n.EstimatedCost(summary.Cost.Amount, summary.Cost.Incomplete)},
			{"usage-peak", "Peak daily tokens", compactUsage(summary.Peak)},
			{"usage-longest-session", "Longest session", a.usageDuration(summary.LongestSessionMS)},
			{"usage-current-streak", "Current streak", a.usageDays(summary.CurrentStreak)},
			{"usage-longest-streak", "Longest streak", a.usageDays(summary.LongestStreak)},
		} {
			minWidth := float32(110)
			if item.key == "usage-longest-session" {
				minWidth = 260
			}
			ui.Column().Style(style.Grow(1), style.MinWidth(minWidth), style.Padding(12), style.Gap(6), style.Align(style.Center)).Children(func() {
				number := ui.Text(item.value).Key(item.key).Style(style.FontSize(design.TextSize(design.TextXL)), style.FontWeight(500), style.FontFeatures("tnum"))
				if item.key == "usage-cost" && summary.Cost.Incomplete {
					number.Tooltip(tr("Missing price or usage"))
				}
				ui.Text(tr(item.label)).Style(style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextSmall)))
			})
		}
	})
	a.appUsageHeatmap(state.usageHeatmap())
	if state.rangeDays == nil {
		state.rangeDays = ui.NewSignal(7)
	}
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Align(style.Center), style.Gap(12)).Children(func() {
		ui.Text(tr("Application usage")).Style(style.Grow(1), style.FontWeight(500))
		ui.Row().Style(style.Gap(4)).Children(func() {
			for _, days := range []int{7, 30} {
				selected := func() bool { return state.rangeDays.Get() == days }
				label := fmt.Sprintf(tr("Last %d days"), days)
				controlNavButton(label, selected).Key(fmt.Sprintf("usage-range-%d", days)).
					Children(func() { ui.Text(label) }).OnClick(func() { state.rangeDays.Set(days) })
			}
		})
	})
	ui.DynamicOn(state.rangeDays.Get, func(count int) {
		days, models := state.usageWindow(count)
		a.appUsageTrend(days, models)
		a.appUsageDetails(days, models)
	})
	if summary.UnknownModelTokens > 0 {
		ui.Text(tr("Requests without a recorded model are grouped as Unknown model.")).
			Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextSmall)), style.LineHeight(1.5), style.TextColor(a.palette.Muted))
	}
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
		secondaryButton(tr("Refresh")).Key("usage-refresh").Disabled(state.loading).OnClick(a.refreshAppUsage)
	})
}

func (s *appUsageState) invalidateDerivedUsage() {
	s.heatmap = nil
	s.heatmapAt = time.Time{}
	s.window = nil
	s.windowModels = nil
	s.windowAt = time.Time{}
	s.windowDays = 0
}

func (s *appUsageState) usageHeatmap() []contracts.ApplicationUsageDay {
	if s.heatmap == nil || !s.heatmapAt.Equal(s.report.GeneratedAt) {
		s.heatmap = appusage.Heatmap(s.report, s.report.GeneratedAt)
		s.heatmapAt = s.report.GeneratedAt
	}
	return s.heatmap
}

func (s *appUsageState) usageWindow(count int) ([]contracts.ApplicationUsageDay, []appusage.Group) {
	if s.window == nil || s.windowDays != count || !s.windowAt.Equal(s.report.GeneratedAt) {
		s.window = appusage.Window(s.report, s.report.GeneratedAt, count)
		s.windowModels = appusage.Models(s.window)
		s.windowDays = count
		s.windowAt = s.report.GeneratedAt
	}
	return s.window, s.windowModels
}

func (a *App) usageDays(days int) string {
	if days == 1 {
		return a.t("1 day")
	}
	return fmt.Sprintf(a.t("%d days"), days)
}

func (a *App) usageDuration(ms int64) string {
	return i18n.Duration(a.state.Settings.General.Language, ms)
}

func compactUsage(tokens int64) string {
	return i18n.CompactTokens(tokens)
}
