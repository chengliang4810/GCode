package desktop

import (
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"math"
	"strings"

	"gcode/internal/appusage"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const usageChartModelLimit = 6

func (a *App) usageChartCard(draw func()) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(16), s.Radius(12), s.Background(a.palette.Card)).Children(draw)
}

func (a *App) usageModelName(id string) string {
	if id == "" {
		return a.t("Unknown model")
	}
	for _, model := range a.state.Models {
		if model.ID == id {
			return a.runtimeModelLabel(model)
		}
	}
	// Recorded usage outlives model configuration. Resolve its provider while
	// retaining the complete request model ID, including any embedded slashes.
	if providerID, modelID, ok := strings.Cut(id, "/"); ok {
		for _, provider := range a.state.Providers {
			if provider.ID == providerID {
				return provider.Name + "/" + modelID
			}
		}
	}
	return id
}

func (a *App) usageChartColor(index int) s.Color {
	// Chart series are categories, not states: one accent plus neutral steps
	// keep a multi-series plot readable without spending the semantic colors
	// (success, warning, danger) on decoration. The accent repeats at lower
	// opacity so neighbouring series differ in weight as well as in hue, and
	// the neutral steps sit between them.
	colors := []s.Color{
		a.palette.Accent,
		a.palette.Accent.Alpha(.68),
		a.palette.Muted,
		a.palette.Accent.Alpha(.44),
		a.palette.Faint,
		a.palette.Accent.Alpha(.26),
	}
	return colors[index%len(colors)]
}

func (a *App) appUsageHeatmap(days []contracts.ApplicationUsageDay) {
	state := &a.appUsage
	if state.heatMode == nil {
		state.heatMode = ui.NewSignal("daily")
	}
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(14), s.Radius(12), s.Background(a.palette.Card)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(tr("Token activity")).Style(s.Grow(1), s.FontWeight(500))
			ui.Row().Style(s.Gap(4)).Children(func() {
				for _, option := range []struct{ key, label string }{{"daily", "Daily"}, {"weekly", "Weekly"}, {"cumulative", "Cumulative"}} {
					selected := func() bool { return state.heatMode.Get() == option.key }
					controlNavButton(tr(option.label), selected).Key("usage-heatmap-" + option.key).
						Children(func() { ui.Text(tr(option.label)) }).
						OnClick(func() { state.heatMode.Set(option.key) })
				}
			})
		})
		ui.DynamicOn(state.heatMode.Get, func(mode string) {
			var values [52][7]int64
			var peak, cumulative int64
			for week := range 52 {
				var total int64
				for row := range 7 {
					total += days[week*7+row].Tokens
				}
				cumulative += total
				for row := range 7 {
					value := days[week*7+row].Tokens
					switch mode {
					case "weekly":
						value = total
					case "cumulative":
						value = cumulative
					}
					values[week][row] = value
					peak = max(peak, value)
				}
			}
			ui.Row().Key("usage-heatmap").Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
				for week := range 52 {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						for row := range 7 {
							day := days[week*7+row]
							value := values[week][row]
							fraction := float64(value) / float64(max(int64(1), peak))
							level := math.Ceil(fraction * 4)
							color := a.palette.Border.Alpha(.5)
							if level > 0 {
								color = a.palette.Accent.Alpha(float32(.2 + level*.2))
							}
							if mode == "weekly" || mode == "cumulative" {
								// Column height is relative to the selected mode's peak.
								if float64(7-row) > math.Ceil(fraction*7) {
									color = a.palette.Border.Alpha(.5)
								}
							}
							hint := fmt.Sprintf("%s, %s %s, %s",
								appusage.Date(day.Date), fmt.Sprint(value), tr("Tokens"), fmt.Sprintf(tr("%d turns, %d tools"), day.Turns, day.Tools))
							if mode == "weekly" || mode == "cumulative" {
								hint = fmt.Sprintf("%s – %s, %d %s", appusage.Date(days[week*7].Date),
									appusage.Date(days[week*7+6].Date), value, tr("Tokens"))
							}
							if mode == "daily" && (day.Cost.Amount > 0 || day.Cost.Incomplete) {
								hint += "\n" + fmt.Sprintf(tr("Estimated cost %s"), i18n.EstimatedCost(day.Cost.Amount, day.Cost.Incomplete))
							}
							ui.Box().Key(fmt.Sprintf("usage-day-%s", appusage.Date(day.Date))).
								Style(s.Width(s.Fill), s.Height(10), s.Radius(2), s.Background(color)).Label(hint).Tooltip(hint)
						}
					})
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Box().Key("usage-months").Style(s.Grow(1), s.Height(18)).Draw(func(p *ui.Painter, bounds ui.Rect) {
				type marker struct {
					week, month int
					text        string
				}
				var markers []marker
				for week := range 52 {
					date := days[week*7].Date
					for row := range 7 {
						if days[week*7+row].Date.Day() == 1 {
							date = days[week*7+row].Date
							break
						}
					}
					if week == 0 || markers[len(markers)-1].month != int(date.Month()) {
						text := date.Format("Jan")
						if a.state.Settings.General.Language == "zh-CN" {
							text = fmt.Sprintf("%d月", date.Month())
						}
						markers = append(markers, marker{week, int(date.Month()), text})
					}
				}
				if len(markers) > 12 {
					markers = markers[len(markers)-12:]
				}
				for _, marker := range markers {
					x := min(bounds.X+bounds.W*float32(marker.week)/52, bounds.X+bounds.W-28)
					p.Text(ui.ShapeText(marker.text, s.FontSize(design.TextSize(design.TextSmall)), 0), x, bounds.Y, a.palette.Muted)
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Text(tr("Less")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				for i := range 5 {
					color := a.palette.Border.Alpha(.5)
					if i > 0 {
						color = a.palette.Accent.Alpha(.2 + float32(i)*.2)
					}
					ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(color))
				}
				ui.Text(tr("More")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		})
	})
}

// Keep charts and legends bounded while retaining every model's consumption.
// The final slice explicitly represents the remaining models.
func usageChartGroups(models []appusage.Group) []appusage.Group {
	if len(models) <= usageChartModelLimit {
		return models
	}
	result := append([]appusage.Group(nil), models[:usageChartModelLimit-1]...)
	other := appusage.Group{ID: "\x00other"}
	for _, model := range models[usageChartModelLimit-1:] {
		other.Tokens += model.Tokens
		other.Cost.Add(model.Cost)
	}
	return append(result, other)
}

func (a *App) usageChartModelName(id string) string {
	if id == "\x00other" {
		return a.t("Other models")
	}
	return a.usageModelName(id)
}

func (a *App) appUsageTrend(days []contracts.ApplicationUsageDay, models []appusage.Group) {
	chartModels := usageChartGroups(models)
	a.usageChartCard(func() {
		ui.Text(tr("Daily model usage")).Style(s.FontWeight(500))
		if len(models) == 0 {
			ui.Text(tr("No recorded usage in this period")).Key("usage-empty").Style(s.Padding(24, 0), s.TextColor(a.palette.Muted))
			return
		}
		series := make([][]int64, len(chartModels))
		var peak int64
		for modelIndex, model := range chartModels {
			series[modelIndex] = make([]int64, len(days))
			for i, day := range days {
				value := day.Models[model.ID].Tokens
				if model.ID == "\x00other" {
					value = day.Tokens
					for _, top := range chartModels[:usageChartModelLimit-1] {
						value -= day.Models[top.ID].Tokens
					}
				}
				series[modelIndex][i] = value
				peak = max(peak, value)
			}
		}
		muted, border := a.palette.Muted, a.palette.Border
		fontSize := design.TextSize(design.TextSmall)
		ui.Box().Key("usage-trend").Style(s.Width(s.Fill), s.Height(200)).Label(tr("Daily model usage")).
			Draw(func(p *ui.Painter, bounds ui.Rect) {
				plot := ui.Rect{X: bounds.X + 48, Y: bounds.Y + 10, W: max(1, bounds.W-60), H: bounds.H - 40}
				for i := range 4 {
					y := plot.Y + plot.H*float32(i)/3
					p.Line(plot.X, y, plot.X+plot.W, y, 1, border.Alpha(.5))
					p.Text(ui.ShapeText(compactUsage(peak*int64(3-i)/3), s.FontSize(fontSize), 0), bounds.X, y-6, muted)
				}
				for modelIndex := range chartModels {
					points := make([][2]float32, len(days))
					for i, value := range series[modelIndex] {
						points[i] = [2]float32{plot.X + plot.W*float32(i)/float32(len(days)-1),
							plot.Y + plot.H*(1-float32(value)/float32(max(int64(1), peak)))}
					}
					p.StrokePolyline(points, 2, a.usageChartColor(modelIndex))
				}
				for i := 0; i < len(days); i++ {
					if i != 0 && i != len(days)-1 && i%max(1, len(days)/5) != 0 {
						continue
					}
					x := plot.X + plot.W*float32(i)/float32(len(days)-1)
					p.Text(ui.ShapeText(days[i].Date.Format("01/02"), s.FontSize(fontSize), 0), x-15, plot.Y+plot.H+10, muted)
				}
			}).Children(func() {
			// Transparent hit targets lie over the plotted days, so hover
			// exposes precise values without adding another visible control.
			ui.Row().Key("usage-daily-values").Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(10, 12, 30, 48)).Children(func() {
				for _, day := range days {
					hint := fmt.Sprintf("%s, %d %s", appusage.Date(day.Date), day.Tokens, tr("Tokens"))
					if day.Cost.Amount > 0 || day.Cost.Incomplete {
						hint += "\n" + fmt.Sprintf(tr("Estimated cost %s"), i18n.EstimatedCost(day.Cost.Amount, day.Cost.Incomplete))
					}
					for _, model := range chartModels {
						value := day.Models[model.ID].Tokens
						if model.ID == "\x00other" {
							value = day.Tokens
							for _, top := range chartModels[:usageChartModelLimit-1] {
								value -= day.Models[top.ID].Tokens
							}
						}
						hint += fmt.Sprintf("\n%s, %d", a.usageChartModelName(model.ID), value)
					}
					ui.Box().Key("usage-value-"+appusage.Date(day.Date)).Style(s.Grow(1), s.Height(s.Fill)).Label(hint).Tooltip(hint)
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
			for i, model := range chartModels {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(a.usageChartColor(i)))
					ui.Text(a.usageChartModelName(model.ID)).Style(s.FontSize(fontSize), s.TextColor(a.palette.Muted))
				})
			}
		})
	})
}

func (a *App) usageProviderName(id string) string {
	if id == "" {
		return a.t("Unknown provider")
	}
	for _, provider := range a.state.Providers {
		if id == provider.ID {
			return provider.Name
		}
	}
	return id
}

func (a *App) appUsageDetails(days []contracts.ApplicationUsageDay, models []appusage.Group) {
	state := &a.appUsage
	if state.breakdown == nil {
		state.breakdown = ui.NewSignal("model")
	}
	a.usageChartCard(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4)).Children(func() {
			for _, entry := range []struct{ key, label string }{
				{"model", "Model usage"}, {"provider", "Provider usage"}, {"date", "Daily usage"},
			} {
				label := tr(entry.label)
				controlNavButton(label, func() bool { return state.breakdown.Get() == entry.key }).Key("usage-group-" + entry.key).
					Children(func() { ui.Text(label) }).OnClick(func() { state.breakdown.Set(entry.key) })
			}
		})
		ui.DynamicOn(state.breakdown.Get, func(kind string) {
			rows := models
			name := a.usageModelName
			switch kind {
			case "provider":
				rows = appusage.Providers(days)
				name = a.usageProviderName
			case "date":
				rows = appusage.Daily(days)
				name = func(id string) string { return id }
			}
			if len(rows) == 0 {
				ui.Text(tr("No recorded usage in this period")).Style(s.Padding(24, 0), s.TextColor(a.palette.Muted))
				return
			}
			a.usageGroupList(kind, rows, name)
		})
	})
}

func (a *App) usageGroupList(kind string, rows []appusage.Group, name func(string) string) {
	var total int64
	if kind != "date" {
		for _, row := range rows {
			total += row.Tokens
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(24), s.Align(s.Center)).Children(func() {
		if total > 0 {
			a.usageDonut(usageChartGroups(rows), total)
		}
		ui.Column().Key("usage-"+kind+"-list").Style(s.Grow(1), s.MinWidth(240), s.Gap(12)).Children(func() {
			for i, entry := range rows {
				a.usageGroupRow(kind, i, name(entry.ID), entry, total)
			}
		})
	})
}

func (a *App) usageGroupRow(kind string, index int, title string, entry appusage.Group, total int64) {
	key := fmt.Sprintf("usage-%s-%d", kind, index)
	label := fmt.Sprintf("%s, %d %s", title, entry.Tokens, tr("Tokens"))
	var percent string
	if total > 0 {
		percent = fmt.Sprintf("%.1f%%", 100*float64(entry.Tokens)/float64(total))
		label += ", " + percent
	}
	cost := fmt.Sprintf(tr("Estimated cost %s"), i18n.EstimatedCost(entry.Cost.Amount, entry.Cost.Incomplete))
	ui.Row().Key(key).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Label(label + ", " + cost).Children(func() {
		if total > 0 {
			ui.Box().Style(s.Width(9), s.Height(9), s.Radius(2), s.Background(a.usageChartColor(min(index, usageChartModelLimit-1))))
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Text(title).Style(s.SingleLine(true)).TooltipTruncated()
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum")).Children(func() {
				tokens := compactUsage(entry.Tokens)
				text := ui.Text(tokens + " " + tr("Tokens"))
				if tokens != fmt.Sprint(entry.Tokens) {
					text.Tooltip(fmt.Sprintf("%d %s", entry.Tokens, tr("Tokens")))
				}
				costText := ui.Text(cost).Key(key + "-cost")
				if entry.Cost.Incomplete {
					costText.Tooltip(tr("Missing price or usage"))
				}
			})
		})
		if total > 0 {
			ui.Text(percent).Style(s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
		}
	})
}
func (a *App) usageDonut(chartModels []appusage.Group, total int64) {
	ui.Column().Key("usage-share-donut").Style(s.Width(190), s.Height(190), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center)).
		Label(fmt.Sprintf("%d %s", total, tr("Tokens"))).
		Draw(func(p *ui.Painter, bounds ui.Rect) {
			start := -math.Pi / 2
			for i, model := range chartModels {
				angle := 2 * math.Pi * float64(model.Tokens) / float64(total)
				gap := float64(0)
				if len(chartModels) > 1 {
					gap = min(.025, angle*.2)
				}
				steps := max(2, int(angle*50))
				var path ui.Path
				for j := 0; j <= steps; j++ {
					theta := start + gap + (angle-2*gap)*float64(j)/float64(steps)
					x, y := bounds.X+bounds.W/2+84*float32(math.Cos(theta)),
						bounds.Y+bounds.H/2+84*float32(math.Sin(theta))
					if j == 0 {
						path.MoveTo(x, y)
					} else {
						path.LineTo(x, y)
					}
				}
				for j := steps; j >= 0; j-- {
					theta := start + gap + (angle-2*gap)*float64(j)/float64(steps)
					path.LineTo(bounds.X+bounds.W/2+60*float32(math.Cos(theta)),
						bounds.Y+bounds.H/2+60*float32(math.Sin(theta)))
				}
				p.FillPath(path.Close(), a.usageChartColor(i))
				start += angle
			}
		}).Children(func() {
		ui.Text(compactUsage(total)).Style(s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(500), s.FontFeatures("tnum"))
		ui.Text(tr("Tokens")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextSmall)))
	})
}
