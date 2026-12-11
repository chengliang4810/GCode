package desktop

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// workflowRunView draws the run detail tab: a vertical spine of the run's
// phases, the questions it escalated, the holes still waiting, and the
// artifacts it delivered.
func (a *App) workflowRunView(runID string) {
	scroll := ui.NewScrollState()
	type snapshot struct {
		run       contracts.WorkflowRun
		available bool
		successor string
	}
	current := ui.NewMemoFunc(func() snapshot {
		a.transcriptUpdates().Get()
		run, found := a.workflowRun(runID)
		result := snapshot{run: run, available: found}
		for _, candidate := range a.state.WorkflowRuns {
			if candidate.PreviousRunID == runID {
				result.successor = candidate.ID
				break
			}
		}
		return result
	}, func(before, after snapshot) bool { return reflect.DeepEqual(before, after) })
	ui.Dynamic(func() {
		value := current.Get()
		a.drawWorkflowRunView(runID, value.run, value.available, value.successor, scroll)
	})
}

func (a *App) drawWorkflowRunView(runID string, run contracts.WorkflowRun, ok bool, successor string, scroll *ui.ScrollState) {
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if !ok {
		ui.Column().Key("workflow-run:"+runID).Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("This run is no longer available.")).Style(s.TextColor(a.palette.Muted))
		})
		return
	}
	view := a.workflowProjection(run, false).view
	ui.Column().Key("workflow-run:"+runID).Label(a.workflowRunLabel(view)).Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.Gap(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(12, 16), s.Gap(4)).Children(func() {
			a.workflowRunPaneHeader(run, view)
			a.workflowRunStatusLine(run, view)
			if run.PreviousRunID != "" {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Previous run")).
					OnClick(func() { a.openWorkflowRun(run.PreviousRunID) })
			}
			if successor != "" {
				textButton(tr("Open restarted run")).
					OnClick(func() { a.openWorkflowRun(successor) })
			}
		})
		ui.Divider()
		ui.ScrollView().Key("workflow-run-scroll:"+runID).TrackScroll(scroll).Style(s.Width(s.Fill), s.MinWidth(0), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(12)).Children(func() {
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if run.Error != "" {
					a.workflowRunError(run)
				} else if result := strings.TrimSpace(run.Result); result != "" {
					ui.Column().Key("workflow-run-result:"+runID).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						ui.Text(tr("Result")).Style(s.FontWeight(600))
						ui.Text(result).Style(s.Width(s.Fill)).Selectable()
					})
				}
				a.workflowRunPhases(view)
				a.workflowRunQuestions(view)
				a.workflowRunHoles(view)
				a.workflowRunArtifacts(run)
			})
		})
	})
}

func (a *App) workflowRunPaneHeader(run contracts.WorkflowRun, view workflow.RunView) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// 没有名字的运行说它的状态：面板标题不空着，也不显示运行编号。
		title := a.workflowRunLabel(view)
		label := ui.Text(title).Style(s.Grow(1), s.MinWidth(112), s.FontSize(design.TextSize(design.TextLarge)), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"))
		label.TooltipTruncated()
		// 保存/再次运行、恢复、配置、停止走与运行卡同一个控制器：
		// 同一份运行不会一个面上写「保存」、另一个面上写「再次运行」。
		a.workflowRunControls(view, "workflow-pane")
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("chat-round-line", tr("Open conversation")).Disabled(run.SessionID == "").
			OnClick(func() { a.selectSession(run.SessionID) })
		// 从这一次运行能看到同类：这条对话里所有的工作流运行。
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("checklist", tr("All runs in this conversation")).Disabled(run.SessionID == "").
			OnClick(func() { a.openWorkflowRuns(run.SessionID) })
	})
}

// workflowRunStatusLine draws the state word, its reason, the counts, and
// how long the run has been going.
func (a *App) workflowRunStatusLine(run contracts.WorkflowRun, view workflow.RunView) {
	var parts []string
	if reason := a.workflowRunStopReason(view); reason != "" {
		parts = append(parts, reason)
	}
	parts = append(parts, tr("%d phases", len(view.Phases)))
	if view.Active() {
		parts = append(parts, tr("%d agents working", view.AgentWorking()))
	} else {
		parts = append(parts, tr("%d agents", view.AgentTotal()))
	}
	parts = append(parts, tr("%d concurrent", view.Concurrency))
	if view.ModelID != "" {
		parts = append(parts, a.workflowModelLabel(view.ModelID))
	}
	if tokens := a.workflowRunTokens(run); tokens.Known {
		parts = append(parts, fmt.Sprintf(tr("%d tokens"), tokens.Total()))
	}
	if count := len(workflow.RunArtifacts(run.Artifacts)); count > 0 {
		parts = append(parts, fmt.Sprintf(tr("%d artifacts"), count))
	}
	ui.Row().Key("workflow-run-status:"+view.RunID).Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.workflowRunStatusColor(view))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.workflowRunKindWord(view)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.workflowRunStatusColor(view))), s.SingleLine(true))
		for _, part := range parts {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			label := ui.Text(part).Style(s.MaxWidth(s.Percent(100)), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true), s.Ellipsis("…"))
			label.TooltipTruncated()
		}
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.workflowElapsed(view)).Key("workflow-run-elapsed:"+view.RunID).
			Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"), s.SingleLine(true), s.NoShrink(true))
	})
}

func (a *App) workflowElapsed(view workflow.RunView) func() string {
	c := ui.Current()
	if view.StartedAt.IsZero() || !view.Active() && view.FinishedAt == nil {
		return func() string { return "—" }
	}
	if !view.Active() {
		duration := view.FinishedAt.Sub(view.StartedAt)
		return func() string {
			if duration < 0 {
				return "—"
			}
			return i18n.Duration(a.state.Settings.General.Language, duration.Milliseconds())
		}
	}
	elapsed := ui.NewSignal(c.Now().Sub(view.StartedAt))
	delay := func(value time.Duration) time.Duration {
		if value < 0 {
			return time.Second
		}
		return time.Second - value%time.Second
	}
	var cancel func()
	var tick func()
	tick = func() {
		value := c.Now().Sub(view.StartedAt)
		elapsed.Set(value)
		cancel = c.After(delay(value), tick)
	}
	cancel = c.After(delay(elapsed.Peek()), tick)
	ui.OnCleanup(func() { cancel() })
	return func() string {
		value := elapsed.Get()
		if value < 0 {
			return "—"
		}
		return i18n.Duration(a.state.Settings.General.Language, value.Milliseconds())
	}
}

// workflowRunPhases draws the vertical spine of the run's phases.
func (a *App) workflowRunPhases(view workflow.RunView) {
	controls := design.Controls()
	ui.Column().Key("workflow-run-phases:"+view.RunID).Style(s.Width(s.Fill), s.Gap(0)).Children(func() {
		for index, phase := range view.Phases {
			key := [2]string{view.RunID, phase.ID}
			folded := ui.NewSignal(a.workflowUI.foldedPhases[key])
			hasActors := len(phase.Actors) > 0
			ui.Column().Key("workflow-run-phase:"+view.RunID+":"+phase.ID).Style(s.Width(s.Fill), s.Padding(0, 0, 8, 20), s.Gap(4)).Draw(func(p *ui.Painter, r ui.Rect) {
				x, y := r.X+6, r.Y+controls.ButtonHeight/2
				if index > 0 {
					p.Line(x, r.Y, x, y-6, 1, a.palette.Border)
				}
				if index+1 < len(view.Phases) {
					p.Line(x, y+6, x, r.Y+r.H, 1, a.palette.Border)
				}
				dot := (&ui.Path{}).Circle(x, y, 5)
				if phase.Status == contracts.WorkflowPhasePending {
					p.StrokePath(dot, 1, a.palette.Muted)
				} else {
					p.FillPath(dot, a.workflowPhaseLampColor(phase.Status))
				}
			}).Children(func() {
				headerKey := "workflow-run-phase-toggle:" + view.RunID + ":" + phase.ID
				var header ui.Element
				if hasActors {
					header = designsystem.RowButton().Label(workflowPhaseLabel(phase)).Expanded(func() bool { return !folded.Get() }).OnClick(func() {
						if a.workflowUI.foldedPhases == nil {
							a.workflowUI.foldedPhases = make(map[[2]string]bool)
						}
						folded.Set(!folded.Peek())
						a.workflowUI.foldedPhases[key] = folded.Peek()
					})
				} else {
					// TODO(mygo 1.0): .MinHeight(controls.ButtonHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					header = ui.Row().Style(s.MinHeight(controls.ButtonHeight), s.Gap(8), s.Align(s.Center))
				}
				header.Key(headerKey).Style(s.Width(s.Fill)).Children(func() {
					phaseLabel := workflowPhaseLabel(phase)
					label := ui.Text(phaseLabel).Style(s.Grow(1), s.MinWidth(0), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"))
					label.TooltipTruncated()
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.workflowPhaseCountLabel(phase)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.FontFeatures("tnum"), s.SingleLine(true))
					if hasActors {
						ui.Dynamic(func() {
							glyph := "alt-arrow-down"
							if folded.Get() {
								glyph = "alt-arrow-right"
							}
							icon(glyph, controls.IconSize)
						})
					}
				})
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				ui.Show(func() bool { return hasActors && !folded.Get() }, func() {
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						for _, actor := range phase.Actors {
							a.workflowRunActorRow(view, actor)
							for _, question := range view.Questions {
								if question.ActorID == actor.ID {
									a.workflowRunQuestion(view.RunID, question)
								}
							}
						}
					})
				})
			})
		}
	})
}

// workflowPhaseCountLabel counts what the phase actually observed and how
// many of them settled. It is not the static definition total.
func (a *App) workflowPhaseCountLabel(phase workflow.RunPhaseView) string {
	if phase.Observed == 0 {
		return ""
	}
	return tr("%d/%d settled", phase.Settled, phase.Observed)
}

// workflowRunActorRow draws one instance row of the detail spine. The row's
// tooltip names the model the instance ran on, so two unnamed instances stay
// distinguishable without inventing a role for either.
func (a *App) workflowRunActorRow(view workflow.RunView, actor workflow.RunActorView) {
	label := workflowActorLabel(actor.Order, actor.Name)
	model := actor.ModelID
	if model == "" {
		model = view.ModelID
	}
	tooltip := tr("Open agent conversation")
	if model != "" {
		tooltip = a.workflowModelLabel(model)
	}
	var row ui.Element
	if actor.SessionID != "" {
		row = designsystem.RowButton().Label(label).Tooltip(tooltip).
			OnClick(func() { a.workspace.OpenSession(actor.SessionID) })
	} else {
		// TODO(mygo 1.0): .MinHeight(design.Controls().ButtonHeight) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.MinHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row = ui.Row().Style(s.MinHeight(design.Controls().ButtonHeight), s.Gap(8), s.Align(s.Center))
	}
	row.Key("workflow-run-actor:" + view.RunID + ":" + actor.ID).Style(s.Width(s.Fill)).Children(func() {
		// TODO(mygo 1.0): controlResourceAvatar no longer takes a context: give the key to the element it makes with .Key
		controlResourceAvatar("bot")
		ui.Text(label).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextSmall)))
		// TODO(mygo 1.0): .TextColor(a.workflowActorDotColor(actor.Status)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(a.workflowActorStatusWord(actor.Status))).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.workflowActorDotColor(actor.Status)), s.SingleLine(true))
	})
}

// workflowActorStatusWord names an instance's state.
func (a *App) workflowActorStatusWord(status string) string {
	switch status {
	case contracts.WorkflowActorRunning:
		return "Running"
	case contracts.WorkflowActorAsking:
		return "Waiting for an answer"
	case contracts.WorkflowActorDone:
		return "Completed"
	case contracts.WorkflowActorFailed:
		return "Failed"
	default:
		return "Pending"
	}
}

// workflowRunQuestions draws the questions an instance escalated to the main
// agent. The answer is never asked for here: the main agent answers them.
func (a *App) workflowRunQuestions(view workflow.RunView) {
	var unassigned []contracts.WorkflowQuestion
	for _, question := range view.Questions {
		assigned := false
		for _, phase := range view.Phases {
			for _, actor := range phase.Actors {
				assigned = assigned || question.ActorID == actor.ID
			}
		}
		if !assigned {
			unassigned = append(unassigned, question)
		}
	}
	if len(unassigned) == 0 {
		return
	}
	ui.Column().Key("workflow-run-questions:"+view.RunID).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(tr("Questions for the agent")).Style(s.FontWeight(600))
		for _, question := range unassigned {
			a.workflowRunQuestion(view.RunID, question)
		}
	})
}

func (a *App) workflowRunQuestion(runID string, question contracts.WorkflowQuestion) {
	// TODO(mygo 1.0): .Background(a.palette.Raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("workflow-run-question:"+runID+":"+question.ID).Style(s.Width(s.Fill), s.Gap(4), s.Padding(10), s.Radius(8), s.Background(a.palette.Raised)).Children(func() {
		ui.Text(question.Text).Style(s.Width(s.Fill))
		if question.Answer != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(question.Answer).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
		}
	})
}

// workflowRunHoles draws the holes of the run: the ones still waiting for
// their fill first, then the ones already filled. A filled hole keeps its
// title and its text: the fill extended this same run.
func (a *App) workflowRunHoles(view workflow.RunView) {
	var waiting, filled []contracts.WorkflowHole
	for _, hole := range view.Holes {
		switch hole.Status {
		case contracts.WorkflowHoleWaiting:
			waiting = append(waiting, hole)
		case contracts.WorkflowHoleFilled:
			filled = append(filled, hole)
		}
	}
	if len(waiting) > 0 {
		a.workflowRunHoleGroup(view, "workflow-run-holes:"+view.RunID, tr("Holes waiting to be filled"), waiting, true)
	}
	if len(filled) > 0 {
		a.workflowRunHoleGroup(view, "workflow-run-filled-holes:"+view.RunID, tr("Filled holes"), filled, false)
	}
}

// workflowRunHoleGroup draws one group of holes under its heading.
func (a *App) workflowRunHoleGroup(view workflow.RunView, key, heading string, holes []contracts.WorkflowHole, waiting bool) {
	ui.Column().Key(key).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Text(heading).Style(s.FontWeight(600))
		for _, hole := range holes {
			// TODO(mygo 1.0): .Background(a.palette.Raised) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Key("workflow-run-hole:"+view.RunID+":"+hole.ID).Style(s.Width(s.Fill), s.Gap(4), s.Padding(10), s.Radius(8), s.Background(a.palette.Raised)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					title := hole.Title
					if title == "" {
						title = hole.Text
					}
					ui.Text(title).Style(s.Grow(1), s.MinWidth(0))
					if waiting {
						// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(tr("Waiting for fill")).
							Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Warning)), s.SingleLine(true))
						return
					}
					icon("pen", design.Controls().IconSize)
				})
				if !waiting && hole.Text != "" {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(hole.Text).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
				}
			})
		}
	})
}

func (a *App) workflowRunArtifacts(run contracts.WorkflowRun) {
	artifacts := workflow.RunArtifacts(run.Artifacts)
	if len(artifacts) == 0 {
		return
	}
	folded := ui.NewSignal(a.workflowUI.artifactFolds[run.ID])
	primary, hasPrimary := workflow.PrimaryArtifact(artifacts)
	ui.Divider()
	ui.Column().Key("workflow-run-artifacts:" + run.ID).Style(s.Width(s.Fill)).Children(func() {
		designsystem.RowButton().Key("workflow-artifacts-toggle:" + run.ID).Style(s.Width(s.Fill)).
			Label(tr("Artifacts")).Expanded(func() bool { return !folded.Get() }).OnClick(func() {
			if a.workflowUI.artifactFolds == nil {
				a.workflowUI.artifactFolds = make(map[string]bool)
			}
			folded.Set(!folded.Peek())
			a.workflowUI.artifactFolds[run.ID] = folded.Peek()
		}).Children(func() {
			ui.Text(tr("Artifacts")).Style(s.FontWeight(600))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(fmt.Sprint(len(artifacts))).Style(s.TextColor(a.palette.Muted), s.FontFeatures("tnum"))
			ui.Spacer().Style(s.Grow(1))
			ui.Dynamic(func() {
				glyph := "alt-arrow-down"
				if folded.Get() {
					glyph = "alt-arrow-right"
				}
				icon(glyph, design.Controls().IconSize)
			})
		})
		ui.Show(func() bool { return !folded.Get() }, func() {
			ui.Column().Key("workflow-artifact-list:"+run.ID).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				if hasPrimary {
					a.workflowRunArtifactEntry(run.ID, primary, true)
					if len(artifacts) > 1 {
						ui.Divider()
					}
				}
				for _, artifact := range artifacts {
					if !hasPrimary || artifact.Name != primary.Name {
						a.workflowRunArtifactEntry(run.ID, artifact, false)
					}
				}
			})
		})
	})
}

func (a *App) workflowRunArtifactEntry(runID string, artifact contracts.WorkflowArtifact, primary bool) {
	key := runID + ":" + artifact.ID
	row := designsystem.RowButton().Key("workflow-run-artifact:" + key).Style(s.Width(s.Fill)).Label(artifact.Name)
	hasPathDetail := artifact.Path != "" && artifact.Path != artifact.Name
	if hasPathDetail {
		row.Tooltip(artifact.Path)
	}
	row.OnClick(func() {
		a.openWorkflowArtifact(runID, artifact)
	}).Children(func() {
		if primary && strings.TrimSpace(artifact.Content) != "" {
			// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Column().Style(s.Width(112), s.MinWidth(0), s.Padding(8), s.Gap(4), s.Radius(6), s.Background(a.palette.Card), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Children(func() {
				ui.Text(artifact.Content).Style(s.Width(s.Fill), s.MaxLines(3), s.FontSize(design.TextSize(design.TextSmall)))
			})
		} else {
			icon("document", design.Controls().IconSize)
		}
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			label := ui.Text(artifact.Name).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
			if !hasPathDetail {
				label.TooltipTruncated()
			}
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(workflowArtifactTypeLabel(artifact)).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		})
	})
}

// workflowRunError draws the run's recorded error, never invented.
func (a *App) workflowRunError(run contracts.WorkflowRun) {
	ui.Column().Key("workflow-run-error:"+run.ID).Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Text(tr("Error")).Style(s.FontWeight(600))
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(run.Error).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
	})
}
