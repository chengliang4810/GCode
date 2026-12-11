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
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	root := ui.Column().Key(key).Style(s.Width(s.Fill), s.Margin(8, 0, 4, 0), s.Padding(8, 12), s.Radius(12), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Background(a.palette.Card))
	// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
	open := ui.Local(root, "open", func() bool { return a.expanded[key] })
	root.Children(func() {
		// TODO(mygo 1.0): ui.CollapsibleBaseWithAnimation is not in 1.0: see docs/ui/migration.md
		parts := ui.CollapsibleBaseWithAnimation(open, activityFoldAnimation).Key("reply-file-summary-toggle:" + message.ID)
		trigger := parts.Trigger.FillWidth().AlignItems(s.Center).Justify(s.Start).Label(label)
		trigger.OnClick(func() {
			if *open {
				a.expanded[key] = true
			} else {
				delete(a.expanded, key)
			}
		})
		trigger.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): activityDisclosure no longer takes a context: give the key to the element it makes with .Key
				a.activityDisclosure(parts.Progress(), a.palette.Muted, 14)
				ui.Text(label).Style(s.FontWeight(600), s.MinWidth(0), s.Shrink(1))
				a.replyFileLineCounts(additions, deletions)
			})
		})
		parts.Panel(func() {
			for _, change := range message.FileChanges {
				a.replyFileSummaryRow(message.ID, change)
			}
		})
	})
}

func (a *App) replyFileSummaryRow(messageID string, change contracts.ReplyFileChange) {
	c := ui.Current()
	if !change.HasDiff {
		a.replyFileSummaryLabel(change)
		return
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.RowButton(c.Key("reply-file-open:" + messageID + ":" + change.Path)).
		FillWidth().Label(change.Path).
		OnClick(func() { a.workspace.OpenReplyDiff(messageID, change) }).
		Children(func() { a.replyFileSummaryLabel(change) })
}

func (a *App) replyFileSummaryLabel(change contracts.ReplyFileChange) {
	ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(8)).Children(func() {
		label := ui.Text(change.Path).Style(s.SingleLine(true), s.MinWidth(0), s.Shrink(1))
		// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
		ui.TooltipWhenTruncated(label, label, change.Path)
		if !change.HasDiff {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Diff unavailable")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			return
		}
		a.replyFileLineCounts(change.Additions, change.Deletions)
	})
}

func (a *App) replyFileLineCounts(additions, deletions int) {
	if additions > 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Success) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("+%d", additions).Style(s.NoShrink(true), s.TextColor(a.palette.Success))
	}
	if deletions > 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Textf("-%d", deletions).Style(s.NoShrink(true), s.TextColor(a.palette.Danger))
	}
}
