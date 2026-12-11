package desktop

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): a ui.ScrollState is made with ui.NewScrollState() and bound with .TrackScroll(state); read its X(), Y(), MaxX() and MaxY(), and scroll with state.ScrollTo(x, y) (math.MaxFloat32 is the end)
// workflowUIState holds the per-run interface state: whether the card is
// expanded, which run's settings sheet is open, and which requests are in
// flight. The run facts themselves always come from the core.
type workflowUIState struct {
	projections     map[string]workflowPresentation
	directorySource []contracts.WorkflowRun
	directories     map[string]workflow.RunDirectory
	foldedPhases    map[[2]string]bool
	expanded        map[string]bool
	settings        map[string]*workflowSettingsState
	busy            map[string]bool
	// scroll remembers how far each run card's stage line was scrolled and
	// what the shared scrollbar reports back.
	scroll   map[string]*ui.ScrollState
	position map[string]*float64
	// save holds the draft of every run whose save form is open.
	save             map[string]*workflowSaveState
	artifactFolds    map[string]bool
	artifactVersions map[string]int
}

type workflowPresentation struct {
	source      contracts.WorkflowRun
	view        workflow.RunView
	timeline    workflow.Timeline
	hasTimeline bool
}

func (a *App) workflowProjection(run contracts.WorkflowRun, timeline bool) workflowPresentation {
	previous, found := a.workflowUI.projections[run.ID]
	if !found || !reflect.DeepEqual(previous.source, run) {
		previous = workflowPresentation{source: run, view: workflow.ProjectRun(run)}
	}
	if timeline && !previous.hasTimeline {
		previous.timeline, previous.hasTimeline = workflow.BuildTimeline(run), true
	}
	if a.workflowUI.projections == nil || len(a.workflowUI.projections) >= 64 && !found {
		a.workflowUI.projections = make(map[string]workflowPresentation)
	}
	a.workflowUI.projections[run.ID] = previous
	return previous
}

func (a *App) workflowDirectory(sessionID string) workflow.RunDirectory {
	source := a.state.WorkflowRuns
	previous := a.workflowUI.directorySource
	sameSource := len(source) == len(previous) && (len(source) == 0 || &source[0] == &previous[0])
	if !sameSource {
		if !reflect.DeepEqual(source, previous) {
			a.workflowUI.directories = nil
		}
		a.workflowUI.directorySource = source
	}
	if cached, ok := a.workflowUI.directories[sessionID]; ok {
		return cached
	}
	directory := workflow.BuildRunDirectory(source, sessionID, workflow.RunDirectoryLimit)
	if a.workflowUI.directories == nil || len(a.workflowUI.directories) >= 64 {
		a.workflowUI.directories = make(map[string]workflow.RunDirectory)
	}
	a.workflowUI.directories[sessionID] = directory
	return directory
}

type workflowSettingsState struct {
	open            bool
	modelID         string
	hasModel        bool
	concurrency     int
	concurrencyText string
	hasConc         bool
	errorText       string
}

func workflowLaunchBlock(blocks []contracts.Block) string {
	for _, block := range blocks {
		if block.Tool == nil || block.Tool.IsError {
			continue
		}
		switch block.Tool.Name {
		case "CreateWorkflow", "AmendWorkflow":
			return block.ID
		}
	}
	return ""
}

func (a *App) workflowActivityCards(sessionID string, blocks []contracts.Block, width float32) {
	if len(a.state.WorkflowRuns) == 0 || workflowLaunchBlock(blocks) == "" {
		return
	}
	// The transcript merges assistant continuations, but a run points to the
	// original message. Its tool block keeps its identity in the merged activity.
	for _, message := range a.state.Messages[sessionID] {
		launch := workflowLaunchBlock(message.Blocks)
		if launch == "" || !slices.ContainsFunc(blocks, func(block contracts.Block) bool { return block.ID == launch }) {
			continue
		}
		a.workflowRunCards(message.ID, width)
	}
}

// workflowRunCards renders every run this turn launched. The same run is
// never drawn twice.
func (a *App) workflowRunCards(messageID string, width float32) {
	runs := a.workflowRunsForMessage(messageID)
	if len(runs) == 0 {
		return
	}
	if width <= 0 {
		width = a.chatWidth - 48
	}
	ui.Column().Key("workflow-cards:"+messageID).Style(s.Width(s.Fill), s.Gap(8), s.Margin(8, 0, 8, 0)).Children(func() {
		for _, run := range runs {
			a.workflowRunCard(run, width)
		}
	})
}

// workflowCompletionCards attaches delivery to the finished result reply.
func (a *App) workflowCompletionCards(message contracts.Message, width float32) {
	if message.Streaming || message.TurnID == "" || len(a.state.WorkflowRuns) == 0 {
		return
	}
	turn := slices.IndexFunc(a.state.Runs, func(run contracts.Run) bool {
		return run.ID == message.TurnID && run.SessionID == message.SessionID &&
			run.Status == contracts.RunStatusCompleted
	})
	if turn < 0 {
		return
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, run := range a.state.WorkflowRuns {
		if run.SessionID == message.SessionID && run.Status == contracts.WorkflowStatusCompleted &&
			a.state.Runs[turn].RequestID == contracts.WorkflowResultRequestID(run.ID) {
			if width <= 0 {
				width = a.chatWidth - 48
			}
			ui.Column().Key("workflow-completions:"+message.ID).Style(s.Width(s.Fill), s.Margin(8, 0, 8, 0)).
				Children(func() { a.workflowCompletionCard(run, width) })
			return
		}
	}
}

// workflowRunCard renders the run card of one run: the kind word, the name,
// the summary line, the stage line, and the artifact strip.
func (a *App) workflowRunCard(run contracts.WorkflowRun, width float32) {
	projection := a.workflowProjection(run, true)
	view, timeline := projection.view, projection.timeline
	expanded := a.workflowCardExpanded(run.ID)
	p := a.palette
	// TODO(mygo 1.0): .Border(p.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(p.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("workflow-card:"+run.ID).Style(s.Width(s.Fill), s.MaxWidth(width), s.Gap(12), s.Padding(12), s.Radius(12), s.BorderWidth(1), s.BorderColor(p.Border), s.Background(p.Card)).Children(func() {
		a.workflowRunHeader(view)
		a.workflowRunSummary(view, func() { a.toggleWorkflowCard(run.ID) })
		if len(timeline.Stations) > 0 {
			a.workflowRunTimeline(view, timeline, expanded)
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if view.Truncated {
			// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Some instance details are not shown here.")).Key("workflow-card-truncated:"+run.ID).
				Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(p.Muted))
		}
		if len(view.Artifacts.Shown) > 0 {
			a.workflowArtifactStrip(view)
		}
	})
}

// workflowRunHeader draws the card head: the kind word, the name, the pending
// question and hole chips, and the controls.
func (a *App) workflowRunHeader(view workflow.RunView) {
	p := a.palette
	ui.Row().Key("workflow-card-header:"+view.RunID).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.workflowRunStatusColor(view)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.workflowRunKindWord(view)).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.workflowRunStatusColor(view)), s.SingleLine(true))
		if name := strings.TrimSpace(view.Name); name != "" {
			ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextBase)), s.SingleLine(true))
		} else {
			// 卡片头左边已经是这次的运行状态词：没有名字就不再写一遍，
			// 也不拿运行编号顶替名字。
			ui.Box().Style(s.Grow(1))
		}
		if pending := view.PendingQuestions(); pending > 0 {
			workflowStatusChip("workflow-card-questions:"+view.RunID, tr("%d questions", pending), p.Readable(p.Warning), "", func() {
				a.openWorkflowRun(view.RunID)
			})
		}
		if waiting := view.WaitingHoles(); waiting > 0 {
			// 留白芯片带笔：说的是主代理还没写这段代码。点它开的是这次运行，
			// 界面不提供写代码的输入框。
			workflowStatusChip("workflow-card-holes:"+view.RunID, tr("%d holes", waiting), p.Readable(p.Warning), "pen", func() {
				a.openWorkflowRun(view.RunID)
			})
		}
		a.workflowRunControls(view, "workflow-card")
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("alt-arrow-right", tr("Open run details")).OnClick(func() {
			a.openWorkflowRun(view.RunID)
		})
	})
}

// workflowRunControls draws the run's own actions: save or run again, resume,
// configure, and stop. The card and the detail head share this one controller,
// so a run never says "save" on one face and "run again" on the other.
func (a *App) workflowRunControls(view workflow.RunView, scope string) {
	run, ok := a.workflowRun(view.RunID)
	if !ok {
		return
	}
	// 两个面同时在场时 key 不能撞车：卡片与详情各带自己的前缀。
	key := ":" + scope + ":" + view.RunID
	if workflow.CanResume(run) {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Resume run")).OnClick(func() {
			a.resumeWorkflowRun(run)
		})
	}
	// 保存与再次运行只在跑完的运行上出现：跑到一半的脚本还是一次性的。
	if view.Status == contracts.WorkflowStatusCompleted {
		if saved := a.workflowSaveOf(run); saved.saved {
			a.workflowSavedChip("workflow-saved"+key, saved.definition.Name)
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Run again")).OnClick(func() {
				a.runWorkflowAgain(run)
			})
		} else {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Save workflow")).OnClick(func() {
				a.openWorkflowSave(run.ID)
			})
		}
	}
	if workflow.CanConfigure(run) {
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		trigger := iconButton("settings-minimalistic", tr("Configure run")).OnClick(func() {
			a.openWorkflowSettings(key, run.ID)
		})
		if state := a.workflowUI.settings[key]; state != nil {
			// TODO(mygo 1.0): workflowSettingsPopover no longer takes a context: give the key to the element it makes with .Key
			a.workflowSettingsPopover(trigger, run, state)
		}
	}
	if view.Active() {
		// TODO(mygo 1.0): controlStopButton no longer takes a context: give the key to the element it makes with .Key
		a.controlStopButton(tr("Stop run")).OnClick(func() {
			a.dispatch(contracts.Command{Kind: "workflow.stop", Workflow: &contracts.WorkflowCommand{RunID: run.ID}})
		})
	}
}

// markWorkflowBusy remembers that one run has a request in flight.
func (a *App) markWorkflowBusy(runID string) {
	if a.workflowUI.busy == nil {
		a.workflowUI.busy = map[string]bool{}
	}
	a.workflowUI.busy[runID] = true
}

// clearWorkflowBusy drops every in-flight mark. Workflow commands settle one at
// a time, so the whole set can go at once.
func (a *App) clearWorkflowBusy() {
	for runID := range a.workflowUI.busy {
		delete(a.workflowUI.busy, runID)
	}
}

// workflowSavedChip is the neutral "saved" badge. It reports a file fact,
// not a run outcome, and it stays even when the run can no longer be written.
func (a *App) workflowSavedChip(key, name string) {
	p := a.palette
	// TODO(mygo 1.0): .Background(p.Hover) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Row().Key(key).Style(s.Padding(2, 8), s.Radius(999), s.Background(p.Hover), s.Gap(4), s.Align(s.Center)).Children(func() {
		icon("pen-new-square", design.Controls().IconSize)
		// TODO(mygo 1.0): .TextColor(p.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(name).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(p.Muted), s.SingleLine(true))
	})
}

// workflowCardExpanded reports whether the run card shows its instance
// pills. The card starts expanded; hiding the pills never hides the stage
// line or the artifacts.
func (a *App) workflowCardExpanded(runID string) bool {
	if a.workflowUI.expanded == nil {
		return true
	}
	expanded, chosen := a.workflowUI.expanded[runID]
	if !chosen {
		return true
	}
	return expanded
}

// toggleWorkflowCard flips one card's instance pills.
func (a *App) toggleWorkflowCard(runID string) {
	if a.workflowUI.expanded == nil {
		a.workflowUI.expanded = make(map[string]bool)
	}
	a.workflowUI.expanded[runID] = !a.workflowCardExpanded(runID)
}

// workflowRunSummary draws the summary line: the phase count, the instance
// count, and the model the instances use.
func (a *App) workflowRunSummary(view workflow.RunView, toggle func()) {
	parts := []string{tr("%d phases", len(view.Phases))}
	if view.Active() {
		parts = append(parts, tr("%d agents working", view.AgentWorking()))
	} else {
		parts = append(parts, tr("%d agents", view.AgentTotal()))
	}
	if view.ModelID != "" {
		parts = append(parts, a.workflowModelLabel(view.ModelID))
	}
	ui.Row().Key("workflow-card-summary:"+view.RunID).Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, part := range parts {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(part).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted), s.SingleLine(true))
		}
		if view.AgentTotal() > 0 {
			glyph, label := "alt-arrow-right", "Show agents"
			if a.workflowCardExpanded(view.RunID) {
				glyph, label = "alt-arrow-down", "Hide agents"
			}
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton(glyph, tr(label)).OnClick(toggle)
		}
	})
}

// workflowArtifactStrip draws the delivered artifacts: at most three links
// and a static count for the rest.
func (a *App) workflowArtifactStrip(view workflow.RunView) {
	ui.Row().Key("workflow-card-artifacts:"+view.RunID).Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
		for _, artifact := range view.Artifacts.Shown {
			// TODO(mygo 1.0): workflowArtifactTag no longer takes a context: give the key to the element it makes with .Key
			workflowArtifactTag(artifact.Name).OnClick(func() {
				a.openWorkflowArtifact(view.RunID, artifact)
			})
		}
		if view.Artifacts.Overflow > 0 {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(fmt.Sprintf(tr("+%d"), view.Artifacts.Overflow)).
				OnClick(func() {
					delete(a.workflowUI.artifactFolds, view.RunID)
					a.openWorkflowRun(view.RunID)
				})
		}
	})
}

// workflowModelLabel names a run's instance model the way the composer names
// providers, never by a bare id when the catalog knows the pair.
func (a *App) workflowModelLabel(modelID string) string {
	for _, model := range a.state.Models {
		if model.ID == modelID {
			return a.runtimeModelLabel(model)
		}
	}
	return modelID
}

// workflowStatusChip draws the warning chip of a pending question or hole.
// Both chips open the run they belong to: the answer is written by the main
// agent, so the chip is a way there, not a place to type.
func workflowStatusChip(key, label string, color s.Color, glyph string, action func()) ui.Element {
	// TODO(mygo 1.0): .Background(color.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	chip := ui.ButtonBase().Key(key).Style(s.Padding(2, 8), s.Radius(999), s.Background(color.Alpha(.12)), s.Gap(4), s.Align(s.Center))
	chip.Children(func() {
		if glyph != "" {
			icon(glyph, design.Controls().IconSize)
		}
		ui.Text(label).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(color), s.SingleLine(true))
	})
	if action != nil {
		chip.OnClick(action)
	}
	return chip
}

// workflowRunKindWord is the one word that names the run's state. A run that
// was superseded says so instead of saying stopped.
func (a *App) workflowRunKindWord(view workflow.RunView) string {
	if view.StopReason == contracts.WorkflowStopSuperseded {
		return tr("Workflow superseded")
	}
	switch view.Status {
	case contracts.WorkflowStatusPending:
		return tr("Pending")
	case contracts.WorkflowStatusRunning:
		return tr("Running")
	case contracts.WorkflowStatusCompleted:
		return tr("Completed")
	case contracts.WorkflowStatusErrored:
		return tr("Failed")
	case contracts.WorkflowStatusStopped:
		return tr("Stopped")
	default:
		return tr("Workflow ended")
	}
}

// workflowRunStatusColor is the color of the state lamp.
func (a *App) workflowRunStatusColor(view workflow.RunView) s.Color {
	switch view.Status {
	case contracts.WorkflowStatusPending:
		return a.palette.Muted
	case contracts.WorkflowStatusRunning:
		return a.palette.Readable(a.palette.Warning)
	case contracts.WorkflowStatusCompleted:
		return a.palette.Readable(a.palette.Success)
	case contracts.WorkflowStatusErrored:
		return a.palette.Readable(a.palette.Danger)
	default:
		return a.palette.Muted
	}
}

// workflowRunStopReason is the reason word that follows the state word.
func (a *App) workflowRunStopReason(view workflow.RunView) string {
	switch view.StopReason {
	case contracts.WorkflowStopUser:
		return a.t("Stopped by you")
	case contracts.WorkflowStopModel:
		return a.t("Stopped by the agent")
	case contracts.WorkflowStopProvider:
		return a.t("Provider error")
	case contracts.WorkflowStopInterrupted:
		return a.t("Process exited")
	case contracts.WorkflowStopSuperseded:
		return a.t("Superseded")
	default:
		return ""
	}
}

// workflowRunsForMessage returns the runs a message launched. The same run
// never appears twice.
func (a *App) workflowRunsForMessage(messageID string) []contracts.WorkflowRun {
	if messageID == "" {
		return nil
	}
	var runs []contracts.WorkflowRun
	seen := map[string]bool{}
	for _, run := range a.state.WorkflowRuns {
		if run.MessageID != messageID || seen[run.ID] {
			continue
		}
		seen[run.ID] = true
		runs = append(runs, run)
	}
	slices.SortFunc(runs, func(left, right contracts.WorkflowRun) int {
		return strings.Compare(left.StartedAt.Format("2006-01-02T15:04:05.000000000"), right.StartedAt.Format("2006-01-02T15:04:05.000000000"))
	})
	return runs
}

// workflowRun finds one run in the snapshot.
func (a *App) workflowRun(runID string) (contracts.WorkflowRun, bool) {
	for _, run := range a.state.WorkflowRuns {
		if run.ID == runID {
			return run, true
		}
	}
	return contracts.WorkflowRun{}, false
}

// openWorkflowRun opens the run detail tab beside the conversation.
func (a *App) openWorkflowRun(runID string) {
	run, ok := a.workflowRun(runID)
	if !ok {
		return
	}
	a.workspace.OpenWorkflow(run.ID, run.Name)
}

// openWorkflowArtifact opens the artifact in the run detail tab. The tab title
// is the published name itself: it is what the card showed.
func (a *App) openWorkflowArtifact(runID string, artifact contracts.WorkflowArtifact) {
	a.workspace.OpenWorkflowArtifact(runID+"/"+artifact.Name, artifact.Name)
}
