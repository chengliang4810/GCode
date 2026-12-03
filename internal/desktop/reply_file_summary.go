package desktop

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

func (a *App) replyFileSummary(c *ui.Context, message contracts.Message) {
	if len(message.FileChanges) == 0 {
		return
	}
	additions, deletions := 0, 0
	for _, change := range message.FileChanges {
		additions += change.Additions
		deletions += change.Deletions
	}
	label := tr(c, "%d files changed", len(message.FileChanges))
	if len(message.FileChanges) == 1 {
		label = tr(c, "1 file changed")
	}
	key := "reply-file-summary:" + message.ID
	root := ui.Column(c.Key(key)).FillWidth().
		Margin(8, 0, 4, 0).Padding(8, 12).Radius(12).
		Border(1, a.palette.Border).Background(a.palette.Card)
	open := ui.Local(root, "open", func() bool { return a.expanded[key] })
	root.Children(func() {
		parts := ui.CollapsibleBaseWithAnimation(c.Key("reply-file-summary-toggle:"+message.ID), open, activityFoldAnimation)
		trigger := parts.Trigger.FillWidth().AlignItems(ui.Center).Justify(ui.Start).Label(label)
		trigger.OnClick(func() {
			if *open {
				a.expanded[key] = true
			} else {
				delete(a.expanded, key)
			}
		})
		trigger.Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				a.activityDisclosure(c.Key("reply-file-summary-chevron"), parts.Progress(), a.palette.Muted, 14)
				ui.Text(c, label).FontWeight(600).MinWidth(0).Shrink(1)
				a.replyFileLineCounts(c, additions, deletions)
			})
		})
		parts.Panel(func() {
			for _, change := range message.FileChanges {
				a.replyFileSummaryRow(c, message.ID, change)
			}
		})
	})
}

func (a *App) replyFileSummaryRow(c *ui.Context, messageID string, change contracts.ReplyFileChange) {
	if !change.HasDiff {
		a.replyFileSummaryLabel(c, change)
		return
	}
	designsystem.RowButton(c.Key("reply-file-open:" + messageID + ":" + change.Path)).
		FillWidth().Label(change.Path).
		OnClick(func() { a.workspace.OpenReplyDiff(messageID, change) }).
		Children(func() { a.replyFileSummaryLabel(c, change) })
}

func (a *App) replyFileSummaryLabel(c *ui.Context, change contracts.ReplyFileChange) {
	ui.Row(c).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
		label := ui.Text(c, change.Path).SingleLine().MinWidth(0).Shrink(1)
		ui.TooltipWhenTruncated(label, label, change.Path)
		if !change.HasDiff {
			ui.Text(c, tr(c, "Diff unavailable")).FontSize(design.TextSize(c, design.TextSmall)).
				TextColor(a.palette.Muted)
			return
		}
		a.replyFileLineCounts(c, change.Additions, change.Deletions)
	})
}

func (a *App) replyFileLineCounts(c *ui.Context, additions, deletions int) {
	if additions > 0 {
		ui.Text(c, fmt.Sprintf("+%d", additions)).Shrink(0).TextColor(a.palette.Success)
	}
	if deletions > 0 {
		ui.Text(c, fmt.Sprintf("-%d", deletions)).Shrink(0).TextColor(a.palette.Danger)
	}
}
