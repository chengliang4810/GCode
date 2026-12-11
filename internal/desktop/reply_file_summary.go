package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) replyFileSummary(message contracts.Message) {
	if len(message.FileChanges) == 0 {
		return
	}
	additions, deletions := 0, 0
	for _, change := range message.FileChanges {
		additions += change.Additions
		deletions += change.Deletions
	}
	label := tr("%d files changed", len(message.FileChanges))
	if len(message.FileChanges) == 1 {
		label = tr("1 file changed")
	}
	key := "reply-file-summary:" + message.ID
	root := ui.Column().Key(key).Style(s.Width(s.Fill), s.Margin(8, 0, 4, 0), s.Padding(8, 12), s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Card))
	open := ui.NewSignal(a.expanded[key])
	motion := a.activityMotion
	root.Children(func() {
		parts := ui.CollapsibleBase(open)
		trigger := parts.Trigger.Key("reply-file-summary-toggle:"+message.ID).
			Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Start)).Label(label)
		trigger.OnChange(func() {
			if motion != nil {
				motion.hold()
			}
			if open.Peek() {
				a.expanded[key] = true
			} else {
				delete(a.expanded, key)
			}
		})
		trigger.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				progress := ui.NewAnimated(disclosureOpacity(open.Peek()), activityFoldAnimation)
				chevron := ui.Box().Style(s.Width(18), s.Height(18), s.NoShrink(true))
				ui.Watch(open.Get, func(on, _ bool) { progress.Set(disclosureOpacity(on)) })
				ui.Effect(func() { progress.Get(); chevron.Repaint() })
				chevron.Draw(func(p *ui.Painter, r ui.Rect) {
					activityChevron(p, r.X+(r.W-14)/2, r.Y+(r.H-14)/2, 14, progress.Get(), a.palette.Muted)
				})
				ui.Text(label).Style(s.FontWeight(600), s.MinWidth(0), s.Shrink(1))
				a.replyFileLineCounts(additions, deletions)
			})
		})
		parts.Panel(func(panel ui.Element) {
			panel.Style(ui.Animate(&ui.Transition{Animation: activityFoldAnimation}), s.Enter(s.Collapse(true)), s.Exit(s.Collapse(true)))
			for _, change := range message.FileChanges {
				a.replyFileSummaryRow(message.ID, change)
			}
		})
	})
}

func (a *App) replyFileSummaryRow(messageID string, change contracts.ReplyFileChange) {
	if !change.HasDiff {
		a.replyFileSummaryLabel(change)
		return
	}
	designsystem.RowButton().Key("reply-file-open:" + messageID + ":" + change.Path).
		Style(s.Width(s.Fill)).Label(change.Path).
		OnClick(func() { a.workspace.OpenReplyDiff(messageID, change) }).
		Children(func() { a.replyFileSummaryLabel(change) })
}

func (a *App) replyFileSummaryLabel(change contracts.ReplyFileChange) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
		label := ui.Text(change.Path).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		label.TooltipTruncated()
		if !change.HasDiff {
			ui.Text(tr("Diff unavailable")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			return
		}
		a.replyFileLineCounts(change.Additions, change.Deletions)
	})
}

func (a *App) replyFileLineCounts(additions, deletions int) {
	if additions > 0 {
		ui.Textf("+%d", additions).Style(s.NoShrink(true), s.TextColor(a.palette.Success))
	}
	if deletions > 0 {
		ui.Textf("-%d", deletions).Style(s.NoShrink(true), s.TextColor(a.palette.Danger))
	}
}
