package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

func (a *app) callTrajectorySheet(c *ui.Context, k tokens, p *trajectoryPanel) {
	if a.currentTrajectoryConnection(p) == nil {
		p.close()
		return
	}
	title := a.t("Call trajectory")
	phoneBottomSheet(c.Key("call-trajectory-dialog"), k, &p.open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Trailing: func() {
			barIcon(c.Key("call-trajectory-close"), k, "close", a.t("Close"), false, func() { p.close() })
		}})
		ui.Row(c).FillWidth().Shrink(0).PaddingX(k.PagePadding).Justify(ui.End).Children(func() {
			actionButton(c.Key("call-trajectory-refresh"), k, actionOptions{
				Label: a.t("Refresh"), Disabled: p.request != nil, OnClick: func() { a.refreshCallTrajectory(p) },
			})
		})
		ui.Scroll(c.Key("call-trajectory-scroll:" + p.sessionID)).Grow(1).Basis(0).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(k.PagePadding).Gap(k.GapMid).Children(func() {
				a.callTrajectoryRows(c, k, p)
			})
		})
	})
	if !p.open {
		// DialogBase also closes through native Back or backdrop dismissal.
		p.close()
	}
}

func (a *app) callTrajectoryRows(c *ui.Context, k tokens, p *trajectoryPanel) {
	if p.request != nil {
		cardNote(c.Key("call-trajectory-loading"), k, a.t("Loading call trajectory…"), k.Muted)
	}
	if p.problem != "" {
		cardNote(c.Key("call-trajectory-error"), k, a.t(p.problem), k.Danger)
	}
	if len(p.data.Calls) == 0 && p.request == nil && p.problem == "" {
		cardNote(c.Key("call-trajectory-empty"), k, a.t("No recorded model calls"), k.Muted)
	}
	if p.data.Truncated {
		cardNote(c.Key("call-trajectory-truncated"), k, a.t("Some older or oversized trace content was omitted."), k.Muted)
	}
	for _, call := range slices.Backward(p.data.Calls) {
		key := "call-trajectory-record:" + call.ID + ":" + strconv.Itoa(call.Attempt)
		card(c.Key(key), k, func() { a.callTrajectoryRow(c, k, call) })
	}
}

func (a *app) callTrajectoryRow(c *ui.Context, k tokens, call contracts.ModelCallSummary) {
	modelName := call.ModelID
	if modelName == "" {
		modelName = a.t("Unknown model")
	}
	cardRow(c.Key("model"), k, cardRowOptions{Label: modelName, Value: a.callTrajectoryStatus(call.Status)})
	metadata := make([]string, 0, 6)
	if call.Provider != "" {
		metadata = append(metadata, call.Provider)
	}
	if source := a.callTrajectorySource(call.Source); source != "" {
		metadata = append(metadata, source)
	}
	if !call.StartedAt.IsZero() {
		metadata = append(metadata, i18n.Date(a.language, call.StartedAt.Local(), "Jan 2, 2006 15:04"))
	}
	duration := "—"
	if call.DurationMS != nil {
		duration = i18n.Duration(a.language, *call.DurationMS)
	}
	metadata = append(metadata, a.t("Time taken")+" "+duration)
	if call.HTTPStatus > 0 {
		metadata = append(metadata, fmt.Sprintf("HTTP %d", call.HTTPStatus))
	}
	if call.Attempt > 1 {
		metadata = append(metadata, a.t("Attempt %d", call.Attempt))
	}
	cardNote(c.Key("metadata"), k, strings.Join(metadata, " · "), k.Muted)
	if usage := call.Usage; usage != nil {
		label := a.t("Usage unavailable or incomplete")
		switch {
		case usage.Known && usage.CacheKnown:
			label = a.t("Input %d, output %d, cached %d", usage.Input, usage.Output, usage.Cached)
		case usage.Known:
			label = a.t("Input Token") + " " + strconv.Itoa(usage.Input) + " · " +
				a.t("Output Token") + " " + strconv.Itoa(usage.Output)
		}
		cardNote(c.Key("usage"), k, label, k.Muted)
	}
}

func (a *app) callTrajectoryStatus(status contracts.ModelCallStatus) string {
	switch status {
	case contracts.ModelCallRunning:
		return a.t("Running")
	case contracts.ModelCallCompleted:
		return a.t("Completed")
	case contracts.ModelCallFailed:
		return a.t("Failed")
	default:
		return "—"
	}
}

func (a *app) callTrajectorySource(source string) string {
	switch source {
	case "main":
		return a.t("Main conversation")
	case "subagent":
		return a.t("Subagent")
	case "compact":
		return a.t("Context compaction")
	case "naming":
		return a.t("Conversation naming")
	default:
		return ""
	}
}
