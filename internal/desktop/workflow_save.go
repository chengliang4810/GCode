package desktop

import (
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 保存表单每份作用域最多看多少份定义，用来判断「同名」与「同脚本」。
// 这是定位已保存事实的推断上限，不是全盘扫描。
const workflowSavedScanLimit = 50

// workflowSaveState 是一次「保存」表单的草稿与状态。草稿在弹窗打开那一刻
// 冻住：背景事件更新不覆盖用户正在敲的输入。
type workflowSaveState struct {
	open        bool
	name        string
	scope       string
	description string
	errorText   string
	// taken 说明这个名字在目标作用域里已经有定义：提交因此变成一次覆盖。
	taken bool
}

// workflowSaveController 是完成卡与详情头共用的那一份「保存 / 再次运行」事实。
// 同一个 run 不能一边显示「保存」、另一边显示「再次运行」。
type workflowSaveController struct {
	// definition 是这次运行已经保存下来的定义；零值表示还没保存。
	definition contracts.WorkflowDefinition
	saved      bool
}

// openWorkflowSave 打开一次运行的保存表单。
func (a *App) openWorkflowSave(runID string) {
	run, ok := a.workflowRun(runID)
	if !ok {
		return
	}
	// 远端运行只能存进项目：家目录在宿主机器上，本机的定义读不到它。
	scope := workflow.SavedScopeProject
	draft := workflow.InitialSaveDraft(run.Name, scope)
	if a.workflowUI.save == nil {
		a.workflowUI.save = map[string]*workflowSaveState{}
	}
	a.workflowUI.save[runID] = &workflowSaveState{
		open:        true,
		name:        draft.Name,
		scope:       draft.Scope,
		description: draft.Description,
	}
	a.refreshWorkflowSaveTaken(run, a.workflowUI.save[runID])
}

// workflowSaveOf 是这次运行的保存事实。已经有定义在先（run.DefinitionID 指着一份
// 现存定义）就是已保存；否则看脚本是否与某份定义逐字相同。
func (a *App) workflowSaveOf(run contracts.WorkflowRun) workflowSaveController {
	if run.DefinitionID != "" {
		for _, definition := range a.state.WorkflowDefinitions {
			if definition.ID == run.DefinitionID && definition.HostID == run.HostID && (definition.Scope != workflow.SavedScopeProject || definition.ProjectID == run.ProjectID) {
				return workflowSaveController{definition: definition, saved: true}
			}
		}
	}
	if definition, ok := workflow.SavedByScript(run, a.state.WorkflowDefinitions, workflowSavedScanLimit); ok {
		return workflowSaveController{definition: definition, saved: true}
	}
	return workflowSaveController{}
}

// workflowSaveDialog draws every open save form.
func (a *App) workflowSaveDialog() {
	for runID, state := range a.workflowUI.save {
		if !state.open {
			continue
		}
		run, ok := a.workflowRun(runID)
		if !ok {
			state.open = false
			continue
		}
		a.workflowSaveSheet(run, state)
	}
}

// workflowSaveSheet draws the modal form that saves a finished run as a
// reusable definition. Direct saving reads the script the run actually
// executed: it never goes through a model turn.
func (a *App) workflowSaveSheet(run contracts.WorkflowRun, state *workflowSaveState) {
	c := ui.Current()
	busy := a.workflowUI.busy[run.ID]
	name := strings.TrimSpace(state.name)
	nameInvalid := name != "" && !workflow.ValidSavedName(name)
	canSave := name != "" && !nameInvalid && !busy
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	width, height := c.Size()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep state.open in a *ui.Signal and pass it
	ui.DialogBase(&state.open, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, .45))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .MaxHeight is an attribute now: put s.MaxHeight(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
		panel.Width(min(480, width-40)).MaxHeight(height - 40).Padding(20).Gap(16).Radius(12).
			Label(tr("Save workflow"))
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		panel.Background(a.palette.Dialog).Border(1, a.palette.Border)
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(tr("Save workflow")).Style(s.Grow(1), s.MinWidth(0), s.FontSize(design.TextSize(design.TextXL)), s.FontWeight(600))
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("close", tr("Close dialog")).Disabled(busy).OnClick(func() { state.open = false })
		})
		ui.ScrollView().Key("workflow-save-content:"+run.ID).Style(s.Width(s.Fill), s.MaxHeight(360), s.Gap(12)).Children(func() {
			ui.Text(tr("Name")).Style(s.Width(s.Fill), s.FontWeight(500))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Letters, digits and dashes, dots or underscores.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
			designsystem.TextInput(c.Key("workflow-save-name:"+run.ID), &state.name).
				FillWidth().Placeholder(tr("Workflow name")).Label(tr("Name")).OnChange(func() { a.refreshWorkflowSaveTaken(run, state) })
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if nameInvalid {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("This name cannot be a file name.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			ui.Text(tr("Scope")).Style(s.Width(s.Fill), s.FontWeight(500))
			a.workflowSaveScopeChoices(run, state)
			ui.Text(tr("Description")).Style(s.Width(s.Fill), s.FontWeight(500))
			designsystem.TextInput(c.Key("workflow-save-description:"+run.ID), &state.description).
				FillWidth().Placeholder(tr("What this workflow does")).Label(tr("Description"))
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if name != "" {
				// 落点预览：用户要能一眼看出这份定义会落在哪儿。
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(workflow.SavedPathPreview(state.scope, name)).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.taken {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("A workflow with this name already exists; saving replaces it.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Warning)))
			}
			if run.Script == "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("This run did not record a script, so there is nothing to save.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if state.errorText != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(state.errorText).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).Disabled(busy).OnClick(func() { state.open = false })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Disabled(!canSave || run.Script == "").OnClick(func() {
				a.saveWorkflowRun(run, state)
			})
		})
	}).Key("workflow-save:" + run.ID)

}

// workflowSaveScopeChoices draws the two places a definition can live.
func (a *App) workflowSaveScopeChoices(run contracts.WorkflowRun, state *workflowSaveState) {
	choices := []struct{ value, label string }{
		{value: workflow.SavedScopeProject, label: tr("This project")},
		{value: workflow.SavedScopeGlobal, label: tr("This machine")},
	}
	if run.HostID != "" {
		// 远端运行不给全局档：家目录在宿主机器上，本机的定义读不到它。
		choices = choices[:1]
	}
	ui.Row().Key("workflow-save-scopes:"+run.ID).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, choice := range choices {
			option := controlScopeChoice(choice.label, state.scope == choice.value, a.palette.Active).Style(s.Grow(1))
			chosen := choice.value
			option.OnClick(func() {
				state.scope = chosen
				a.refreshWorkflowSaveTaken(run, state)
			})
		}
	})
}

// refreshWorkflowSaveTaken 更新「这个名字已经被占用」的事实，据此决定提交是
// 新建还是覆盖。它不假装保存失败：真正的裁决仍在核心。
func (a *App) refreshWorkflowSaveTaken(run contracts.WorkflowRun, state *workflowSaveState) {
	name := strings.TrimSpace(state.name)
	state.taken = false
	if name == "" {
		return
	}
	state.taken = slices.ContainsFunc(a.state.WorkflowDefinitions, func(definition contracts.WorkflowDefinition) bool {
		return definition.Scope == state.scope && definition.HostID == run.HostID && (state.scope != workflow.SavedScopeProject || definition.ProjectID == run.ProjectID) && strings.EqualFold(definition.Name, name)
	})
}

// saveWorkflowRun sends the definition of one finished run. It reads the
// script the run actually executed, so the saved definition is the one that
// ran, not a re-derivation.
func (a *App) saveWorkflowRun(run contracts.WorkflowRun, state *workflowSaveState) {
	a.refreshWorkflowSaveTaken(run, state)
	definition := workflow.SavedDefinition(run, workflow.SaveDraft{
		Name:        state.name,
		Scope:       state.scope,
		Description: state.description,
	})
	if !workflow.ValidSavedName(definition.Name) {
		state.errorText = a.t("This name cannot be a file name.")
		return
	}
	if definition.Scope == workflow.SavedScopeProject && definition.ProjectID == "" {
		state.errorText = a.t("A project workflow needs a project.")
		return
	}
	if definition.Scope == workflow.SavedScopeGlobal {
		// 全局定义不属于任何项目：项目字段留着会把一份全局定义钉在某个项目上。
		definition.ProjectID = ""
	}
	if state.taken {
		// 覆盖写的是同一份定义：身份沿用，名字与内容更新。
		for _, existing := range a.state.WorkflowDefinitions {
			if existing.Scope == definition.Scope && existing.HostID == definition.HostID && (definition.Scope != workflow.SavedScopeProject || existing.ProjectID == definition.ProjectID) && strings.EqualFold(existing.Name, definition.Name) {
				definition.ID = existing.ID
				break
			}
		}
	}
	a.markWorkflowBusy(run.ID)
	state.open = false
	a.dispatch(contracts.Command{Kind: "workflow.save", Workflow: &contracts.WorkflowCommand{
		Definition: &contracts.WorkflowDefinitionSave{
			ID:          definition.ID,
			Name:        definition.Name,
			Description: definition.Description,
			Scope:       definition.Scope,
			ProjectID:   definition.ProjectID,
			HostID:      definition.HostID,
			Script:      definition.Script,
			Program:     definition.Program,
			Arguments:   definition.Arguments,
		},
	}})
}

// workflowCommandFinished 收拾工作流命令的界面状态：清掉在途标记，把失败
// 放回原表单，并在保存成功后播一次无障碍通知。
func (a *App) workflowCommandFinished(cmd contracts.Command, err error) {
	if cmd.Workflow == nil {
		return
	}
	switch cmd.Kind {
	case "workflow.save":
		a.clearWorkflowBusy()
		if err != nil {
			a.notification(toastError, err.Error())
			return
		}
		a.notification(toastSuccess, a.t("Workflow saved"))
	case "workflow.launch", "workflow.resume":
		a.clearWorkflowBusy()
		if err != nil {
			a.notification(toastError, err.Error())
		}
	}
}

// runWorkflowAgain starts a new run of the saved definition. It is not
// Resume: a new session and a new run, with the definition's identity and the
// run's own args carried over.
func (a *App) runWorkflowAgain(run contracts.WorkflowRun) {
	controller := a.workflowSaveOf(run)
	if !controller.saved {
		return
	}
	request := workflow.LaunchRequest(run, controller.definition, "")
	a.markWorkflowBusy(run.ID)
	a.dispatch(contracts.Command{Kind: "workflow.launch", Workflow: &contracts.WorkflowCommand{Run: &request}})
}

// resumeWorkflowRun resumes a stopped run that the core says can continue.
// Resume keeps the same run: settled phases stay, the interrupted one runs
// again.
func (a *App) resumeWorkflowRun(run contracts.WorkflowRun) {
	a.markWorkflowBusy(run.ID)
	a.dispatch(contracts.Command{Kind: "workflow.resume", Workflow: &contracts.WorkflowCommand{RunID: run.ID}})
}
