package desktop

import (
	"fmt"
	"strconv"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type requestTurn struct {
	id     string
	number int
	rows   []int
}

func requestTurns(rows []contracts.RequestReading) []requestTurn {
	var turns []requestTurn
	byID := make(map[string]int)
	number := 0
	for i, r := range rows {
		n, ok := byID[r.TurnID]
		if !ok {
			n = len(turns)
			byID[r.TurnID] = n
			if r.TurnID != "" {
				number++
			}
			turns = append(turns, requestTurn{id: r.TurnID, number: number})
		}
		turns[n].rows = append(turns[n].rows, i)
	}
	return turns
}

func (a *App) requestPanel(id string) {
	revision := a.metricsRevision()
	scroll := ui.NewScrollState()
	opened := ui.NewSignal(-1)
	selection := ui.NewSelector(opened)
	folded := map[string]bool{}
	changed := ui.NewSignal(0)
	system := ui.NewSignal(false)
	category := ui.NewSignal("")
	placed := false
	ui.Watch(scroll.MaxY, func(y, _ float32) {
		if !placed && y > 0 {
			placed = true
			scroll.ScrollTo(0, y)
		}
	})
	designsystem.ScrollViewport(scroll).Key("requests-panel:"+id).Label(a.t("Each request")).Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.MinWidth(0)).Children(func() {
		ui.Dynamic(func() {
			revision.Get()
			changed.Get()
			stats := a.state.Metrics[id]
			rows := stats.Requests
			ui.Column().Style(s.Width(s.Fill), s.Padding(10, 12, 20, 12), s.Gap(8), s.NoShrink(true)).Children(func() {
				if len(rows) == 0 {
					a.contextText(a.t("No requests yet"), false)
					return
				}
				if i := a.state.SessionIndex(id); i >= 0 {
					a.contextText(a.state.Sessions[i].Title, false).Style(s.SingleLine(true))
				}
				a.requestTotals(stats.Summary.Totals)
				if len(stats.Sources) > 0 {
					title := a.t("System prompt and tools")
					ui.Dynamic(func() {
						show := system.Get()
						controlRequestHeader(title, "", show).Key("request-system").OnClick(func() { system.Set(!show) })
						if !show {
							return
						}
						var defs []contextGroup
						for _, g := range contextGroups(stats.Sources, a.palette.Dark) {
							if g.kind != "messages" && g.kind != "results" {
								defs = append(defs, g)
							}
						}
						a.contextBreakdown(defs, category)
					})
				}
				turns := requestTurns(rows)
				newest := ""
				for _, turn := range turns {
					if turn.id != "" {
						newest = turn.id
					}
				}
				for _, turn := range turns {
					closed, set := folded[turn.id]
					if !set {
						closed = turn.id != newest
					}
					label := i18n.In(a.state.Settings.General.Language, "Turn %d", turn.number)
					if turn.id == "" {
						label = a.t("Session title")
					}
					meta := i18n.In(a.state.Settings.General.Language, "%d requests", len(turn.rows))
					if len(turn.rows) == 1 {
						meta = a.t("1 request")
					}
					controlRequestHeader(label, meta, !closed).Key("requests-turn:" + turn.id).OnClick(func() { folded[turn.id] = !closed; changed.Set(changed.Peek() + 1) })
					if closed {
						continue
					}
					a.requestRows(rows, turn.rows, selection, opened.Set)
				}
			})
		})
	})
}

type requestFigures struct{ input, output, total, cost, hit string }

func (a *App) requestTotals(t contracts.ModelRequestTotals) {
	v := a.requestValues(t)
	labels := []string{"Requests", "Request input", "Request output", "Cache", "Cost"}
	values := []string{strconv.Itoa(t.Requests), v.input, v.output, v.hit, v.cost}
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(6), s.Padding(10, 8), s.Radius(design.PanelRadius), s.Background(a.palette.Card), s.BorderColor(a.palette.Border), s.BorderWidth(1)).Children(func() {
		for i, title := range labels {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
				label := a.contextText(a.t(title), false)
				if title == "Cache" {
					label.Tooltip(a.t("Cache hit rate"))
				}
				a.contextText(values[i], true)
			})
		}
	})
}

func (a *App) requestColumns(values []string, primary bool) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
		for i, text := range values {
			w := float32(1)
			if i == 0 {
				w = 2
			}
			a.contextText(text, primary).Style(s.Width(0), s.Grow(w), s.SingleLine(true)).Tooltip(text)
		}
	})
}

func (a *App) requestDetail(rows []contracts.RequestReading, i int, cost string) {
	r := rows[i]
	field := func(label, value string) {
		contextRow(func() { a.contextText(a.t(label), false); a.contextText(value, true) })
	}
	value := func(n int64, known bool) string {
		if known {
			return footerCount(uint64(n))
		}
		return "—"
	}
	ui.Column().Key(fmt.Sprintf("request-detail:%d", i)).Label(a.t("Request details")).Style(s.Width(s.Fill), s.Gap(5), s.Padding(10), s.Radius(design.PanelRadius), s.Background(a.palette.Faint.Alpha(.08))).Children(func() {
		if r.Provider != "" {
			field("Provider", r.Provider)
		}
		field("Model", r.Model)
		if r.HTTPStatus > 0 {
			field("HTTP", strconv.Itoa(r.HTTPStatus))
		}
		if r.HistoryCount > 0 {
			field("Messages sent", strconv.Itoa(r.HistoryCount))
		}
		if r.Tool != "" {
			field("Tool", r.Tool)
		}
		switch r.Stop {
		case model.StopComplete:
			field("Stop reason", a.t("Completed"))
		case model.StopTools:
			field("Stop reason", a.t("Tool call"))
		}
		if r.Duration > 0 {
			field("Time taken", i18n.Duration(a.state.Settings.General.Language, r.Duration.Milliseconds()))
		}
		field("Request input", value(r.Totals.Input, r.InputKnown))
		field("Request output", value(r.Totals.Output, r.OutputKnown))
		field("Cache read", value(r.Totals.Cached, r.Totals.CacheKnown))
		change := "—"
		if delta, ok := requestChange(rows, i); ok {
			change = fmt.Sprintf("%+d", delta)
		}
		field("Context change", change)
		field("Estimated cost", cost)
	})
}

func (a *App) requestRows(rows []contracts.RequestReading, indices []int, selection *ui.Selector[int], open func(int)) {
	a.requestColumns([]string{a.t("Request"), a.t("Request input"), a.t("Request output"), a.t("Cache"), a.t("Time taken")}, false)
	for _, i := range indices {
		r := rows[i]
		values := a.requestValues(r.Totals)
		elapsed := "—"
		if r.Duration > 0 {
			elapsed = i18n.Duration(a.state.Settings.General.Language, r.Duration.Milliseconds())
		}
		name := fmt.Sprintf("#%d", i+1)
		switch {
		case r.Failed:
			name += " " + a.t("Failed")
		case r.Summary:
			name += " " + a.t("Compaction summary")
		case r.Tool != "":
			name += " " + r.Tool
		case r.Handoff:
			name += " " + a.t("Tool handoff")
		default:
			name += " " + r.At.Add(-r.Duration).Local().Format("15:04:05")
		}
		ui.Dynamic(func() {
			selected := selection.Is(i)
			controlRequestLine(name, selected).Key(fmt.Sprintf("request-row:%d", i)).OnClick(func() {
				if selected {
					open(-1)
				} else {
					open(i)
				}
			}).Children(func() {
				a.requestColumns([]string{name, values.input, values.output, values.hit, elapsed}, true)
			})
			if selected {
				a.requestDetail(rows, i, values.cost)
			}
		})
	}
}

func requestChange(rows []contracts.RequestReading, i int) (int64, bool) {
	comparable := func(r contracts.RequestReading) bool {
		return r.TurnID != "" && !r.Handoff && !r.Summary && r.InputKnown
	}
	if !comparable(rows[i]) {
		return 0, false
	}
	for j := i - 1; j >= 0; j-- {
		if comparable(rows[j]) {
			return rows[i].Totals.Input - rows[j].Totals.Input, true
		}
	}
	return 0, false
}
