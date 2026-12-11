package desktop

import (
	"fmt"
	"math"
	"strings"

	"gcode/internal/appusage"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const usageChartModelLimit = 6

func (a *App) usageChartCard(title string, draw func()) {
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(16), s.Radius(12), s.Background(a.palette.Card)).Children(func() {
		ui.Text(tr(title)).Style(s.FontWeight(500))
		draw()
	})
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

func (a *App) appUsageHeatmap(days []appusage.Day) {
	state := &a.appUsage
	if state.heatMode == nil {
		state.heatMode = ui.NewSignal("daily")
	}
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(14), s.Radius(12), s.Background(a.palette.Card)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(tr("Token activity")).Style(s.Grow(1), s.FontWeight(500))
			ui.Row().Style(s.Gap(4)).Children(func() {
				for _, option := range []struct{ key, label string }{{"daily", "Daily"}, {"weekly", "Weekly"}, {"cumulative", "Cumulative"}} {
					selected := func() bool { return state.heatMode.Get() == option.key }
					// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
					controlNavButton(tr(option.label), selected).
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
							// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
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
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Less")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				for i := range 5 {
					color := a.palette.Border.Alpha(.5)
					if i > 0 {
						color = a.palette.Accent.Alpha(.2 + float32(i)*.2)
					}
					// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(color))
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("More")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		})
	})
}

// Keep charts and legends bounded while retaining every model's consumption.
// The final slice explicitly represents the remaining models.
func usageChartModels(models []appusage.Model) []appusage.Model {
	if len(models) <= usageChartModelLimit {
		return models
	}
	result := append([]appusage.Model(nil), models[:usageChartModelLimit-1]...)
	other := appusage.Model{ID: "\x00other"}
	for _, model := range models[usageChartModelLimit-1:] {
		other.Tokens += model.Tokens
	}
	return append(result, other)
}

func (a *App) usageChartModelName(id string) string {
	if id == "\x00other" {
		return a.t("Other models")
	}
	return a.usageModelName(id)
}

func (a *App) appUsageTrend(days []appusage.Day, models []appusage.Model) {
	chartModels := usageChartModels(models)
	a.usageChartCard("Daily model usage", func() {
		if len(models) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No recorded usage in this period")).Key("usage-empty").Style(s.Padding(24, 0), s.TextColor(a.palette.Muted))
			return
		}
		series := make([][]int64, len(chartModels))
		var peak int64
		for modelIndex, model := range chartModels {
			series[modelIndex] = make([]int64, len(days))
			for i, day := range days {
				value := day.Models[model.ID]
				if model.ID == "\x00other" {
					value = day.Tokens
					for _, top := range chartModels[:usageChartModelLimit-1] {
						value -= day.Models[top.ID]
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
					for _, model := range chartModels {
						value := day.Models[model.ID]
						if model.ID == "\x00other" {
							value = day.Tokens
							for _, top := range chartModels[:usageChartModelLimit-1] {
								value -= day.Models[top.ID]
							}
						}
						hint += fmt.Sprintf("\n%s, %d", a.usageChartModelName(model.ID), value)
					}
					ui.Box().Key("usage-value-"+appusage.Date(day.Date)).Style(s.Grow(1), s.Height(s.Fill)).Label(hint).Tooltip(hint)
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for i, model := range chartModels {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					// TODO(mygo 1.0): .Background(a.usageChartColor(i)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(2), s.Background(a.usageChartColor(i)))
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.usageChartModelName(model.ID)).Style(s.FontSize(fontSize), s.TextColor(a.palette.Muted))
				})
			}
		})
	})
}

func (a *App) appUsageModels(models []appusage.Model) {
	a.usageChartCard("Model usage", func() {
		if len(models) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No recorded usage in this period")).Style(s.Padding(24, 0), s.TextColor(a.palette.Muted))
			return
		}
		var total int64
		for _, model := range models {
			total += model.Tokens
		}
		chartModels := usageChartModels(models)
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(24), s.Align(s.Center)).Children(func() {
			ui.Column().Key("usage-model-donut").Style(s.Width(190), s.Height(190), s.AlignSelf(s.Center), s.Align(s.Center), s.Justify(s.Center)).
				Label(fmt.Sprintf("%s: %d %s", tr("Model usage"), total, tr("Tokens"))).
				Draw(func(p *ui.Painter, bounds ui.Rect) {
					var start float64 = -math.Pi / 2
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
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Tokens")).Style(s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextSmall)))
			})
			ui.Column().Key("usage-model-list").Style(s.Grow(1), s.MinWidth(180), s.Gap(12)).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for i, model := range chartModels {
					name := a.usageChartModelName(model.ID)
					hint := fmt.Sprintf("%s, %d %s, %.1f%%", name, model.Tokens, tr("Tokens"), 100*float64(model.Tokens)/float64(total))
					compact := compactUsage(model.Tokens)
					row := ui.Row().Key(fmt.Sprintf("usage-model-%d", i)).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Label(hint)
					if compact != fmt.Sprint(model.Tokens) {
						row.Tooltip(fmt.Sprintf("%d %s", model.Tokens, tr("Tokens")))
					}
					row.Children(func() {
						// TODO(mygo 1.0): .Background(a.usageChartColor(i)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Box().Style(s.Width(9), s.Height(9), s.Radius(2), s.Background(a.usageChartColor(i)))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							title := ui.Text(name).Style(s.SingleLine(true))
							title.TooltipTruncated()
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(compact+" "+tr("Tokens")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
						})
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf("%.1f%%", 100*float64(model.Tokens)/float64(total)).Style(s.TextColor(a.palette.Muted))
					})
				}
			})
		})
	})
}
