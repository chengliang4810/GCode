package desktop

import (
	"fmt"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// workflowCompletionCard draws the completion card of a finished workflow run:
// the primary delivery first, the rest as an index, then what the run actually
// cost. The conversation shows it after a successful result reply.
func (a *App) workflowCompletionCard(run contracts.WorkflowRun, width float32) {
	view, ok := workflow.Completion(run, a.workflowRunTokens(run))
	if !ok {
		return
	}
	p := a.palette
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("workflow-completion:"+run.ID).Style(s.Width(s.Fill), s.MaxWidth(width), s.Gap(12), s.Padding(12), s.Radius(12), s.BorderWidth(1), s.BorderColor(p.Border), s.Background(p.Card)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text(tr("Workflow completed")).Style(s.FontWeight(600))
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if view.Delivered > 0 {
						// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Textf(tr("%d delivered"), view.Delivered).
							Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(p.Muted), s.SingleLine(true))
					}
				})
				// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(view.Name).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextBase)), s.TextColor(p.Muted))
			})
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("alt-arrow-right", tr("Open run details")).Style(s.NoShrink(true)).
				OnClick(func() { a.openWorkflowRun(run.ID) })
		})
		if view.HasPrimary {
			a.workflowCompletionPreview(run.ID, view)
		}
		a.workflowCompletionIndex(run, view)
		a.workflowCompletionStats(view)
	})
}

// workflowCompletionPreview shows the primary delivery: its name and its body.
// The body follows the type recorded at publish time, so a Markdown delivery
// reads as Markdown here too. A delivery without a primary has no preview, and
// the card says so by showing only the index.
func (a *App) workflowCompletionPreview(runID string, view workflow.CompletionView) {
	ui.Column().Key("workflow-completion-preview:"+view.RunID).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(view.Primary.Name).
			OnClick(func() { a.openWorkflowArtifact(runID, view.Primary) })
		mediaType := workflowArtifactMediaType(view.Primary)
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case mediaType == workflow.ContentTypeMarkdown && strings.TrimSpace(view.Primary.Content) != "":
			options := markdown.Options{Theme: a.md.Theme, Extensions: a.md.Extensions, CodeBlock: design.MarkdownCodeBlock}
			markdown.View(view.Primary.Content, &options).Style(s.Width(s.Fill), s.MaxHeight(240), s.Overflow(s.Clip))
		case workflow.IsTextContentType(mediaType) && view.Primary.Content != "":
			// TODO(mygo 1.0): .Font(a.state.Settings.Appearance.CodeFont) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Font(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(a.palette.CodeWash) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(view.Primary.Content).Style(s.Width(s.Fill), s.MaxLines(8), s.Font(a.state.Settings.Appearance.CodeFont), s.FontSize(design.TextSize(design.TextSmall)), s.Padding(8), s.Background(a.palette.CodeWash), s.Radius(8)).Selectable()

		case view.Primary.ContentType != "":
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(workflowArtifactTypeLabel(view.Primary)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		}
	})
}

// workflowCompletionIndex lists the deliveries that are not the preview.
func (a *App) workflowCompletionIndex(run contracts.WorkflowRun, view workflow.CompletionView) {
	if len(view.Index.Shown) == 0 && view.Index.Overflow == 0 {
		return
	}
	ui.Column().Key("workflow-completion-index:"+view.RunID).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Deliveries")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
			for _, artifact := range view.Index.Shown {
				artifact := artifact
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(artifact.Name).OnClick(func() {
					a.openWorkflowArtifact(run.ID, artifact)
				})
			}
			if view.Index.Overflow > 0 {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(fmt.Sprintf(tr("+%d"), view.Index.Overflow)).
					OnClick(func() {
						delete(a.workflowUI.artifactFolds, run.ID)
						a.openWorkflowRun(run.ID)
					})
			}
		})
	})
}

// workflowCompletionStats is the four facts the card ends with: how long it
// took, how many tokens it used, how many instances ran, and how many phases
// it entered. An unknown fact shows —.
func (a *App) workflowCompletionStats(view workflow.CompletionView) {
	unknown := "—"
	duration := unknown
	if view.KnownDuration {
		duration = i18n.Duration(a.state.Settings.General.Language, view.Duration.Milliseconds())
	}
	tokens := unknown
	if view.Tokens.Known {
		tokens = fmt.Sprintf("%d", view.Tokens.Total())
	}
	agents := unknown
	if view.Agents > 0 {
		agents = fmt.Sprintf("%d", view.Agents)
	}
	phases := unknown
	if view.Phases > 0 {
		phases = fmt.Sprintf("%d", view.Phases)
	}
	ui.Row().Key("workflow-completion-stats:"+view.RunID).Style(s.Width(s.Fill), s.Gap(14), s.Wrap(true)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, stat := range []struct{ label, value string }{
			{tr("Duration"), duration},
			{tr("Tokens"), tokens},
			{tr("Instances"), agents},
			{tr("Phases entered"), phases},
		} {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(stat.label).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true))
				// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(stat.value).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Text), s.FontFeatures("tnum"), s.SingleLine(true))
			})
		}
	})
}

// workflowRunTokens totals the tokens the run's own instances used. The run
// itself never asks a model, so the count comes from the sessions the run
// created. Without a single reported counter the total stays unknown.
func (a *App) workflowRunTokens(run contracts.WorkflowRun) workflow.TokenTotals {
	totals := workflow.TokenTotals{}
	sessions := map[string]bool{}
	for _, session := range a.state.Sessions {
		if session.ParentRunID == run.ID {
			sessions[session.ID] = true
		}
	}
	if len(sessions) == 0 {
		return totals
	}
	for _, request := range a.state.ModelRequests {
		if !sessions[request.SessionID] || !request.Usage.Known {
			continue
		}
		totals.Input += int64(request.Usage.Input)
		totals.Output += int64(request.Usage.Output)
		totals.Known = true
	}
	return totals
}
