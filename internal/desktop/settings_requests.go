package desktop

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/diagnostics"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type requestPage struct {
	query   diagnostics.RequestQuery
	record  *diagnostics.ModelRequest
	view    diagnostics.RequestView
	loading bool
	failed  bool
	content string
	pages   []string
	index   int
}

type requestInspector struct {
	visible  *ui.Signal[bool]
	page     *ui.Signal[*requestPage]
	requests diagnostics.RequestList
	service  contracts.DiagnosticsService
	cancel   context.CancelFunc
}

func (a *App) modelRequestsButton() {
	service, ok := a.service.(contracts.DiagnosticsService)
	inspector := &requestInspector{visible: ui.NewSignal(false), page: ui.NewSignal(&requestPage{}), service: service}
	textButton(tr("View requests")).Key("settings-model-requests").Disabled(!ok).OnClick(func() {
		inspector.visible.Set(true)
		inspector.load(a, requestPage{})
	})
	ui.OnCleanup(inspector.stop)
	ui.Watch(inspector.visible.Get, func(open, _ bool) {
		if !open {
			inspector.stop()
			inspector.requests = diagnostics.RequestList{}
			inspector.page.Set(&requestPage{})
		}
	})
	a.drawSettingsDialogFrame("model-requests-dialog", func() string {
		if inspector.page.Get().record != nil {
			return tr("Request details")
		}
		return tr("Model requests")
	}, inspector.visible, 820, func() bool { return false }, func() string {
		if inspector.page.Get().failed {
			return tr("Could not load the request. Refresh the list and try again.")
		}
		return ""
	}, func(limit func() float32) {
		ui.DynamicOn(func() bool { return inspector.page.Get().record != nil }, func(detail bool) {
			if !detail {
				designsystem.ScrollViewport(ui.NewScrollState()).Key("dialog-content").Style(s.Width(s.Fill), s.MaxHeight(limit), s.Gap(4)).Children(func() {
					ui.DynamicOn(inspector.page.Get, func(page *requestPage) { inspector.list(a, page) })
				})
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Height(limit), s.Gap(12)).Children(func() {
				inspector.tabs(a)
				ui.DynamicOn(inspector.page.Get, func(page *requestPage) {
					designsystem.ScrollViewport(ui.NewScrollState()).Key("request-scroll").Style(s.Width(s.Fill), s.Grow(1), s.MinHeight(0), s.Gap(12)).Children(func() {
						inspector.detail(a, page)
					})
				})
			})
		})
	}, func() {
		ui.DynamicOn(inspector.page.Get, func(page *requestPage) { inspector.actions(a, page) })
	})
}

func (r *requestInspector) stop() {
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
}

func (r *requestInspector) load(a *App, page requestPage) {
	r.stop()
	if page.record != nil && page.view == "" {
		r.page.Set(&page)
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	r.cancel = cancel
	r.page.Set(&requestPage{record: page.record, view: page.view, loading: true})
	a.backgroundTask(func() func() {
		var requests diagnostics.RequestList
		var err error
		if page.record == nil {
			requests, err = r.service.ListModelRequests(ctx, page.query)
		} else {
			page.content, err = r.service.ReadModelRequest(ctx, page.record.ID, page.view)
			if err == nil {
				page.pages = requestPages(page.content)
			}
		}
		page.failed = err != nil
		return func() {
			if ctx.Err() != nil || !r.visible.Peek() {
				return
			}
			r.stop()
			if page.record == nil && err == nil {
				r.requests = requests
			}
			r.page.Set(&page)
		}
	})
}

func requestPages(text string) []string {
	const limit = 4096
	var pages []string
	for len(text) > limit {
		end := limit
		if line := strings.LastIndexByte(text[:limit], '\n'); line >= limit/2 {
			end = line + 1
		}
		for !utf8.RuneStart(text[end]) {
			end--
		}
		pages = append(pages, text[:end])
		text = text[end:]
	}
	return append(pages, text)
}

func (r *requestInspector) list(a *App, page *requestPage) {
	if page.loading {
		ui.Text(tr("Loading requests…"))
		return
	}
	if page.failed {
		return
	}
	notice := requestDiskNotice(r.requests.Disk)
	if notice != "" {
		ui.Row().Key("model-requests-space").Role(ui.RoleStatus).Label(notice).Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			icon("info-circle", design.Controls().IconSize)
			ui.Text(notice).Style(s.Grow(1), s.MinWidth(0))
		})
	}
	if len(r.requests.Records) == 0 {
		message := tr("No requests recorded.")
		if notice == "" {
			message = tr("No requests recorded. Enable detailed diagnostics and send a message.")
		}
		ui.Text(message).Key("model-requests-empty").Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
		return
	}
	for i := range r.requests.Records {
		record := &r.requests.Records[i]
		title := record.Provider + "/" + record.Model
		info := record.CreatedAt.Local().Format("2006-01-02 15:04:05") + "  " + record.Protocol
		designsystem.ResourceListRow(a.palette.Border).Key("model-request-" + record.ID).Children(func() {
			designsystem.RowButton().Key(fmt.Sprintf("model-request-open-%d", i)).Label(title+", "+info).Style(s.Grow(1), s.MinWidth(0)).OnClick(func() {
				r.load(a, requestPage{record: record})
			}).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
					ui.Text(title).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontWeight(500)).TooltipTruncated()
					ui.Text(info).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(a.palette.Muted), s.FontSize(design.TextSize(design.TextSmall)), s.FontFeatures("tnum")).TooltipTruncated()
				})
				controlResourceBadge(requestStatus(record))
				icon("alt-arrow-right", design.Controls().IconSize)
			})
		})
	}
}

func requestDiskNotice(state diagnostics.DiskState) string {
	switch state {
	case diagnostics.DiskLimited:
		return tr("Low disk space. The host may remove older requests before 24 hours.")
	case diagnostics.DiskPaused:
		return tr("Log recording paused. Recording resumes when the host has at least 512 MiB free.")
	case diagnostics.DiskUnknown:
		return tr("The host could not check disk space. Log recording is paused until the next successful check.")
	default:
		return ""
	}
}

func requestStatus(record *diagnostics.ModelRequest) string {
	if record.HTTPStatus == 0 {
		return tr("Failed")
	}
	status := fmt.Sprintf("HTTP %d", record.HTTPStatus)
	if !record.Succeeded && record.HTTPStatus >= 200 && record.HTTPStatus < 300 {
		return status + " (" + tr("Failed") + ")"
	}
	return status
}

func (r *requestInspector) tabs(a *App) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
		for _, tab := range []struct {
			view  diagnostics.RequestView
			label string
		}{
			{"", "Summary"}, {diagnostics.System, "System prompt"}, {diagnostics.Tools, "Tool definitions"}, {diagnostics.History, "Message history"}, {diagnostics.Raw, "Raw request"},
		} {
			label := tr(tab.label)
			controlNavButton(label, func() bool { return r.page.Get().view == tab.view }).Key("request-tab-" + tab.label).OnClick(func() {
				if page := r.page.Peek(); page.record != nil && page.view != tab.view {
					r.load(a, requestPage{record: page.record, view: tab.view})
				}
			}).Children(func() { ui.Text(label) })
		}
	})
}

func (r *requestInspector) detail(a *App, page *requestPage) {
	if page.record == nil {
		return
	}
	if page.loading {
		ui.Text(tr("Loading request…"))
		return
	}
	if page.failed {
		return
	}
	if page.view == "" {
		requestOverview(a, page.record)
		return
	}
	if page.content == "" || page.content == "[]" {
		ui.Text(tr("No content")).Style(s.TextColor(a.palette.Muted))
		return
	}
	ui.Text(page.pages[page.index]).Key("request-content").Style(s.Width(s.Fill)).Selectable()
}

func requestOverview(a *App, record *diagnostics.ModelRequest) {
	ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(285)).Children(func() {
			controlMetricPanel(tr("Request information")).Children(func() {
				controlMetricHeading("server", tr("Request information"), requestStatus(record))
				controlMetricField(tr("Model"), record.Model)
				controlMetricField(tr("Provider"), record.Provider)
				controlMetricField(tr("Protocol"), record.Protocol)
				controlMetricField(tr("Request time"), record.CreatedAt.Local().Format("2006-01-02 15:04:05"))
				if record.Attempt > 1 {
					controlMetricField(tr("Attempt"), strconv.Itoa(record.Attempt))
				}
				if record.ProviderRequestID != "" {
					controlMetricField(tr("Request ID"), record.ProviderRequestID)
				}
			})
		})
		ui.Column().Style(s.Grow(1), s.MinWidth(285)).Children(func() {
			controlMetricPanel(tr("Reported usage")).Children(func() {
				controlMetricHeading("metrics-database", tr("Reported usage"), tr("Tokens"))
				controlMetricField(tr("Input tokens"), requestTokens(record.Input)).Key("request-input")
				controlMetricField(tr("Output tokens"), requestTokens(record.Output)).Key("request-output")
				controlMetricField(tr("Cached input tokens"), requestTokens(record.Cached)).Key("request-cached")
				rate := "—"
				if record.Cached != nil && record.Input != nil && *record.Input > 0 {
					rate = fmt.Sprintf("%.1f%%", 100*float64(*record.Cached)/float64(*record.Input))
				}
				controlMetricField(tr("Cache hit rate"), rate).Key("request-cache-rate")
			})
		})
	})
	total := 0
	for _, part := range record.Parts {
		total += part.Tokens
	}
	controlMetricPanel(tr("Estimated input")).Children(func() {
		controlMetricHeading("document", tr("Estimated input"), fmt.Sprintf(tr("%s Token"), strconv.Itoa(total)))
		for _, part := range record.Parts {
			label := tr(requestPartName(part.Kind))
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Key("request-part-" + part.Kind).Children(func() {
				ui.Text(label).Style(s.FontSize(design.TextSize(design.TextSmall)), s.NoShrink(true))
				if part.Dynamic {
					controlResourceBadge(tr("Dynamic"))
				}
				ui.Text(part.Source).Style(s.MinWidth(0), s.Grow(1), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true), s.Ellipsis("…")).Selectable().TooltipTruncated()
				ui.Text(strconv.Itoa(part.Tokens)).Style(s.FontFeatures("tnum"), s.NoShrink(true)).Selectable()
			})
		}
	})
}

var requestPartLabels = map[string]string{
	"base": "Base prompt", "tools": "Tool summaries", "rules": "Tool guidelines", "shell": "Shell", "background": "Background tasks",
	"global": "Global instructions", "project": "Project instructions", "skills": "Skills", "model": "Model", "cwd": "Working directory",
	"side_chat": "Side chat", "child": "Subagent", "readonly": "Read only", "delegates": "Delegation", "mcp": "MCP servers",
	"warnings": "Resource warnings", "goal": "Goal", "definitions": "Tool definitions", "history": "Message history", "input": "Current input", "system": "System prompt"}

func requestPartName(kind string) string {
	if name := requestPartLabels[kind]; name != "" {
		return name
	}
	return kind
}

func requestTokens(n *int) string {
	if n == nil {
		return "—"
	}
	return strconv.Itoa(*n)
}

func (r *requestInspector) actions(a *App, page *requestPage) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
		if page.record == nil {
			if r.requests.Pages > 1 {
				current, last := r.requests.Page, r.requests.Pages-1
				move := func(index int) {
					r.load(a, requestPage{query: diagnostics.RequestQuery{Page: index, Until: r.requests.Until}})
				}
				if last > 1 {
					textButton(tr("First page")).Key("requests-first").Disabled(page.loading || current == 0).OnClick(func() { move(0) })
				}
				iconButton("alt-arrow-left", tr("Previous page")).Key("requests-prev").Disabled(page.loading || current == 0).OnClick(func() { move(current - 1) })
				ui.Text(fmt.Sprintf("%d / %d", current+1, last+1)).Key("requests-page").Style(s.FontFeatures("tnum"))
				iconButton("alt-arrow-right", tr("Next page")).Key("requests-next").Disabled(page.loading || current == last).OnClick(func() { move(current + 1) })
				if last > 1 {
					textButton(tr("Last page")).Key("requests-last").Disabled(page.loading || current == last).OnClick(func() { move(last) })
				}
			}
			ui.Spacer().Style(s.Grow(1))
			textButton(tr("Refresh")).Key("requests-refresh").Disabled(page.loading).OnClick(func() { r.load(a, requestPage{}) })
			return
		}
		textButton(tr("Back to list")).Key("requests-back").OnClick(func() { r.stop(); r.page.Set(&requestPage{}) })
		ui.Spacer().Style(s.Grow(1))
		if len(page.pages) > 1 {
			move := func(by int) { next := *page; next.index += by; r.page.Set(&next) }
			iconButton("alt-arrow-left", tr("Previous page")).Key("request-prev").Disabled(page.index == 0).OnClick(func() { move(-1) })
			ui.Text(fmt.Sprintf("%d / %d", page.index+1, len(page.pages))).Style(s.FontFeatures("tnum"))
			iconButton("alt-arrow-right", tr("Next page")).Key("request-next").Disabled(page.index+1 == len(page.pages)).OnClick(func() { move(1) })
		}
		if page.content != "" {
			label := tr("Copy all")
			controlCopyFeedback(controlIconButton(label).Key("request-copy"), label, design.Controls().IconSize, func() string { return page.content })
		}
	})
}
