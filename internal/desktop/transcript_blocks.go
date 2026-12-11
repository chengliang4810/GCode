package desktop

import (
	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/linktarget"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"slices"
	"strings"
)

func (a *App) transcriptUpdates() *ui.Signal[uint64] {
	if a.transcriptStreamUpdates == nil {
		a.transcriptStreamUpdates = ui.NewSignal(uint64(0))
	}
	return a.transcriptStreamUpdates
}

func (a *App) publishTranscriptUpdates() {
	if revision := a.transcriptStreamUpdates; revision != nil {
		revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// transcriptBlock retains native specialized content outside ordinary activity trees.
func (a *App) transcriptBlock(m contracts.Message, b contracts.Block) {
	switch b.Kind {
	case "text":
		source := linktarget.NormalizeMarkdown(b.Text)
		options := a.transcriptOptions(m.SessionID, false)
		if !m.Streaming {
			markdown.View(source, options)
			break
		}
		type streamBlock struct {
			source string
			done   bool
		}
		current := ui.NewMemo(func() streamBlock {
			a.transcriptUpdates().Get()
			// Presentation joins continuation messages and prefixes side-pane
			// entry IDs. The block ID still identifies the original stream.
			for _, message := range slices.Backward(a.state.Messages[m.SessionID]) {
				for _, block := range message.Blocks {
					if block.ID == b.ID {
						return streamBlock{source: linktarget.NormalizeMarkdown(block.Text), done: !message.Streaming}
					}
				}
			}
			return streamBlock{source: source}
		})
		// Render the mounted snapshot immediately. The native stream will
		// reveal subsequent deltas starting after that snapshot.
		initial := current.Peek().source
		markdown.Stream(func() string { return current.Get().source }, func() bool {
			value := current.Get()
			return value.done || value.source == initial
		}, options)
	case "code":
		fence := strings.Repeat(string(rune(96)), 3)
		markdown.View(fence+b.Language+"\n"+b.Text+"\n"+fence, &a.md)
	case "error":
		a.activityTextDetail(b, false)
	case "question":
		if b.Question != nil {
			q := b.Question
			waiting := tr("Awaiting your answer…")
			value := ui.NewMemo(func() string {
				a.transcriptUpdates().Get()
				question := q
			findQuestion:
				for _, message := range slices.Backward(a.state.Messages[m.SessionID]) {
					for _, block := range message.Blocks {
						if current := block.Question; block.ID == b.ID && current != nil && current.ID == q.ID {
							question = current
							break findQuestion
						}
					}
				}
				if question.Resolved && len(question.Pages) > 0 {
					return question.Pages[0].Header
				}
				return waiting
			})
			// TODO(mygo 1.0): .Radius(design.Controls().InputRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Key("question-record-"+q.ID).Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(design.Controls().InputRadius), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Gap(8), s.Align(s.Center)).Children(func() {
				icon("chat-round-line", design.Controls().IconSize)
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Question")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(value).Style(s.SingleLine(true), s.Grow(1), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		}
	case "subagent":
		if b.Subagent != nil {
			a.transcriptSubagent(*b.Subagent)
		}
	case "attachment", "image", "appshot":
		if b.Attachment != nil {
			if strings.HasPrefix(b.Attachment.MIME, "image/") {
				a.imageAttachment(*b.Attachment)
			} else {
				a.attachmentChip(*b.Attachment, false)
			}
		}
	case "math", "diagram":
		if b.Artifact != nil {
			a.artifactView(*b.Artifact, b.Kind)
		}
	case "annotation":
		if b.Annotation != nil {
			annotation := *b.Annotation
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.ButtonBase().Style(s.Padding(5, 8), s.Radius(8), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Label(a.annotationLabel(annotation.Index)).OnClick(func() { a.workspace.FocusAnnotation(annotation.Index) }).Children(func() {
				icon("cursor-square", 14)
				ui.Text(a.annotationLabel(annotation.Index)).Style(s.FontSize(design.TextSize(design.TextBase)))
			})
		}
	default:
		if b.Text != "" {
			ui.Text(b.Text).Selectable()
		}
	}
}

func (a *App) transcriptSubagent(agent contracts.Subagent) {
	color := a.palette.Muted
	if agent.Status == "failed" || agent.Status == "errored" {
		color = a.palette.Danger
	}
	// TODO(mygo 1.0): .Border(a.activityInk(.07)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(a.activityInk(.03)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Gap(8), s.Radius(9), s.BorderWidth(1), s.BorderColor(a.activityInk(.07)), s.Background(a.activityInk(.03)), s.TextColor(color), s.Align(s.Center), s.Justify(s.Start)).Label(tr("Open agent: ") + agent.Name)
	if agent.SessionID != "" {
		button.OnClick(func() { a.workspace.OpenSession(agent.SessionID) })
	}
	button.Children(func() {
		// TODO(mygo 1.0): .Background(a.activityInk(.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Row().Style(s.Width(18), s.Height(18), s.Radius(5), s.Background(a.activityInk(.08)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon("bot", 12) })
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Agent")).Style(s.FontWeight(500), s.FontSize(design.TextSize(design.TextBase)), s.SingleLine(true), s.TextColor(color))
		task := firstNonempty(agent.Task, agent.Name)
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		title := ui.Text(task).Style(s.FontSize(design.TextSize(design.TextBase)), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(color))
		// TODO(mygo 1.0): ui.TooltipWhenTruncated is not in 1.0: see docs/ui/migration.md
		title.TooltipTruncated()
		if agent.Status == "working" || agent.Status == "running" {
			ui.Spinner().Style(s.Width(11), s.Height(11))
		}
		icon("arrow-up-right", 11)
	})
}
