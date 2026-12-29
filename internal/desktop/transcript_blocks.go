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
			ui.Row().Key("question-record-"+q.ID).Style(s.Width(s.Fill), s.Padding(6, 8), s.Radius(design.Controls().InputRadius), s.BorderWidth(1), s.BorderColor(a.palette.Border), s.Gap(8), s.Align(s.Center)).Children(func() {
				icon("chat-round-line", design.Controls().IconSize)
				ui.Text(tr("Question")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
				ui.Text(value).Style(s.SingleLine(true), s.Grow(1), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			})
		}
	case "subagent":
		if b.Subagent != nil {
			a.transcriptSubagent(*b.Subagent)
		}
	case "html-render":
		if b.Attachment != nil {
			a.transcriptHTML(b.Text, *b.Attachment)
		}
	case "attachment", "image":
		if b.Attachment != nil {
			if strings.HasPrefix(b.Attachment.MIME, "image/") {
				a.imageAttachment(*b.Attachment)
			} else {
				a.attachmentChip(*b.Attachment, false)
			}
		}
	case "annotation":
		if b.Annotation != nil {
			annotation := *b.Annotation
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
	button := ui.ButtonBase().Style(s.Width(s.Fill), s.Height(30), s.Padding(0, 8), s.Gap(8), s.Radius(9), s.BorderWidth(1), s.BorderColor(a.activityInk(.07)), s.Background(a.activityInk(.03)), s.TextColor(color), s.Align(s.Center), s.Justify(s.Start)).Label(tr("Open agent: ") + agent.Name + " (" + tr(taskStatusLabel(agent.Status)) + ")")
	if agent.SessionID != "" {
		button.Key("transcript-agent:" + agent.SessionID).OnClick(func() { a.workspace.OpenSession(agent.SessionID) })
	}
	button.Children(func() {
		ui.Row().Style(s.Width(18), s.Height(18), s.Radius(5), s.Background(a.activityInk(.08)), s.Align(s.Center), s.Justify(s.Center)).Children(func() { icon("bot", 12) })
		ui.Text(tr("Agent")).Style(s.FontWeight(500), s.FontSize(design.TextSize(design.TextBase)), s.SingleLine(true), s.TextColor(color))
		task := firstNonempty(agent.Task, agent.Name)
		title := ui.Text(task).Style(s.FontSize(design.TextSize(design.TextBase)), s.SingleLine(true), s.Grow(1), s.MinWidth(0), s.TextColor(color))
		title.TooltipTruncated()
		if agent.Status == "working" || agent.Status == "running" {
			ui.Spinner().Style(s.Width(11), s.Height(11))
		}
		icon("arrow-up-right", 11)
	})
}
