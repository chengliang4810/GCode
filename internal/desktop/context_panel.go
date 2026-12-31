package desktop

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/model"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type contextGroup struct {
	kind    string
	label   string
	segment designsystem.ContextSegment
	sources []model.ContextSource
}

func contextGroups(parts []model.ContextSource, dark bool) []contextGroup {
	colors := designsystem.ContextColors(dark)
	var groups []contextGroup
	for _, spec := range []struct {
		kind, label string
		color       int
	}{
		{"messages", "Messages", 0},
		{"results", "Tool results", 0},
		{"global", "Global instructions", 1},
		{"project", "Project instructions", 1},
		{"memory", "Memory", 1},
		{"tools", "Built-in tools", 2},
		{"mcp", "MCP tools", 3},
		{"system", "System prompt", 4},
		{"skills", "Skills", 5},
	} {
		g := contextGroup{kind: spec.kind, label: spec.label}
		g.segment.Color = colors[spec.color]
		for _, part := range parts {
			if part.Kind == spec.kind && part.Tokens > 0 {
				g.sources = append(g.sources, part)
				g.segment.Tokens += part.Tokens
			}
		}
		if len(g.sources) > 0 {
			groups = append(groups, g)
		}
	}
	return groups
}

func contextRow(body func()) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(4), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(body)
}

func (a *App) contextText(text string, primary bool) ui.Element {
	size, color := design.TextSmall, a.palette.Muted
	if primary {
		size, color = design.TextBase, a.palette.Text
	}
	return ui.Text(text).Style(s.FontSize(design.TextSize(size)), s.TextColor(color), s.MinWidth(0), s.FontFeatures("tnum"))
}

func (a *App) contextPanel(session contracts.Session, read func() contracts.ContextUsage, visible *ui.Signal[bool]) {
	expanded := ui.NewSignal(false)
	group := ui.NewSignal("")

	revision := a.metricsRevision()
	ui.Dynamic(func() {
		revision.Get()
		metrics := a.state.Metrics[session.ID]
		usage := read()
		showDetails := expanded.Get()
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(6, 9), s.Gap(6)).Children(func() {
			if i := a.state.SessionIndex(session.ID); i >= 0 {
				session = a.state.Sessions[i]
			}
			groups := contextGroups(metrics.Sources, a.palette.Dark)
			if usage.Tokens == nil {
				groups = nil
			}
			contextRow(func() {
				a.contextText(a.t("Context"), true)
				name := usage.Model
				if name == "" {
					name = session.ModelID
				}
				if name != "" {
					choices := a.state.ChoicesFor(session.ProjectID)
					selected := contracts.ModelByID(choices.Models, session.ModelID)
					logo := ""
					for _, provider := range choices.Providers {
						if provider.ID == selected.ProviderID {
							logo = provider.Logo
							break
						}
					}
					controlContextModel(name, logo, a.palette)
				}
			})
			var segments []designsystem.ContextSegment
			for _, g := range groups {
				segments = append(segments, g.segment)
			}
			fraction, _ := usage.Fraction()
			lang := a.state.Settings.General.Language
			var reserve float64
			if usage.Threshold > 0 && usage.HasWindow() && uint64(usage.Threshold) < *usage.Window {
				reserve = 1 - float64(usage.Threshold)/float64(*usage.Window)
			}
			designsystem.ContextMeter(a.palette, fraction, reserve, segments, footerContextDetails(usage, lang)).Key("context-capacity-progress").Label("context-capacity-progress")
			contextRow(func() {
				a.contextText(footerContextSummary(usage, lang), false)
				if len(groups) > 0 {
					title, glyph := "Details", "alt-arrow-down"
					if showDetails {
						title, glyph = "Hide details", "alt-arrow-up"
					}
					controlContextAction(a.t(title), glyph, false).Key("context-details").OnClick(func() { expanded.Set(!showDetails) })
				}
			})
			if reserve > 0 {
				a.contextText(i18n.In(lang, "Auto-compact at %s tokens", a.metricNumber(int64(usage.Threshold))), false).Tooltip(footerCount(uint64(usage.Threshold)))
			}
			if showDetails && len(groups) > 0 {
				a.contextBreakdown(groups, group)
				if reserve > 0 {
					contextRow(func() {
						a.contextText(a.t("Compaction reserve"), false)
						a.contextText(footerCount(*usage.Window-uint64(usage.Threshold)), false)
					})
				}
			}
			if len(metrics.Requests) > 0 || metrics.Summary.Totals.Requests > 0 {
				controlMenuDivider()
				run, _ := a.state.LatestRun(session.ID)
				a.usageBlock(a.t("This session"), metrics.Summary.Totals)
				a.usageBlock(a.t("This turn"), metrics.Turns[run.ID].Totals)
				if n := len(metrics.Requests); n > 0 {
					a.usageBlock(a.t("Last request"), metrics.Requests[n-1].Totals)
				}
			}
			if a.workspace != nil && session.ID != "" {
				controlMenuDivider()
				controlContextAction(a.t("Each request"), "alt-arrow-right", true).Key("context-requests").OnClick(func() { visible.Set(false); a.workspace.OpenRequests(session.ID) })
			}
		})
	})
}

func (a *App) contextBreakdown(groups []contextGroup, open *ui.Signal[string]) {
	controlMenuDivider()
	a.contextText(a.t("Estimated by source"), false)
	selection := ui.NewSelector(open)
	for _, g := range groups {
		title := a.t(g.label)
		ui.Dynamic(func() {
			selected := selection.Is(g.label)
			controlContextCategory(title, footerCount(uint64(g.segment.Tokens)), g.segment.Color, selected).Key("context-group:" + g.kind).OnClick(func() {
				if selected {
					open.Set("")
				} else {
					open.Set(g.label)
				}
			})
			if !selected {
				return
			}
			for _, part := range g.sources {
				name := part.Name
				if part.Kind == "messages" || part.Kind == "skills" {
					switch name {
					case "user":
						name = a.t("User messages")
					case "assistant":
						name = a.t("Assistant messages")
					case "reminder":
						name = a.t("System reminders")
					case "summary":
						name = a.t("Compaction summary")
					case "listing":
						name = a.t("Skill list")
					case "skill":
						name = a.t("Loaded skills")
					}
				}
				if name == "" {
					name = title
				}
				contextRow(func() {
					a.contextText(name, false).Tooltip(name)
					a.contextText(footerCount(uint64(part.Tokens)), false)
				})
			}
		})
	}
}

func (a *App) requestValues(t contracts.ModelRequestTotals) requestFigures {
	partial := t.Unrecorded || t.UnknownUsage > 0
	count := func(v int64) string {
		if t.Requests == 0 || partial && v == 0 {
			return "—"
		}
		if partial {
			return "≥" + a.metricNumber(v)
		}
		return a.metricNumber(v)
	}
	cost := i18n.EstimatedCost(t.Cost.Amount, partial || t.Cost.Incomplete || t.Requests == 0)
	if cost != "—" && !partial && !t.Cost.Incomplete {
		cost = "≈ " + cost
	}
	hit := "—"
	if t.CacheKnown && t.Input > 0 && !partial && !t.CacheIncomplete {
		hit = fmt.Sprintf("%.0f%%", 100*float64(t.Cached)/float64(t.Input))
	}
	return requestFigures{count(t.Input), count(t.Output), count(t.Input + t.Output), cost, hit}
}

func (a *App) usageBlock(title string, t contracts.ModelRequestTotals) {
	v := a.requestValues(t)
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		contextRow(func() {
			a.contextText(title, true)
			a.contextText(v.total+" tokens  "+v.cost, true).Tooltip(fmt.Sprintf(a.t("Estimated cost %s"), v.cost))
		})
		contextRow(func() {
			a.contextText(a.t("Request input")+" "+v.input, false).Tooltip(footerCount(uint64(t.Input)))
			a.contextText(a.t("Request output")+" "+v.output, false).Tooltip(footerCount(uint64(t.Output)))
			cached := a.contextText(a.t("Cache hit")+" "+v.hit, false)
			if t.CacheKnown {
				cached.Tooltip(a.t("Cache read") + " " + footerCount(uint64(t.Cached)))
			}
		})
	})
}
