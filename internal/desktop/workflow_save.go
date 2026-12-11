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
	runID       string
	visible     *ui.Signal[bool]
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
	state := &workflowSaveState{
		runID: run.ID, visible: ui.NewSignal(true),
		name: draft.Name, scope: draft.Scope, description: draft.Description,
	}
	a.refreshWorkflowSaveTaken(run, state)
	a.workflowSaveSelection().Set(state)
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

func (a *App) workflowSaveSelection() *ui.Signal[*workflowSaveState] {
	if a.workflowUI.save == nil {
		a.workflowUI.save = ui.NewSignal[*workflowSaveState](nil)
	}
	return a.workflowUI.save
}

func (a *App) workflowSaveDialog() {
	selected := a.workflowSaveSelection()
	ui.DynamicOn(selected.Get, func(state *workflowSaveState) {
		if state == nil {
			return
		}
		run, ok := a.workflowRun(state.runID)
		if !ok {
			return
		}
		ui.Watch(state.visible.Get, func(open, _ bool) {
			if !open && selected.Peek() == state {
				selected.Set(nil)
			}
		})
		a.workflowSaveSheet(run, state)
	})
}

func (a *App) workflowSaveSheet(run contracts.WorkflowRun, state *workflowSaveState) {
	name := ui.NewSignal(state.name)
	scope := ui.NewSignal(state.scope)
	taken := ui.NewSignal(state.taken)
	errorText := ui.NewSignal(state.errorText)
	busy := func() bool { return a.workflowUI.busy[run.ID] }
	refreshTaken := func() {
		a.refreshWorkflowSaveTaken(run, state)
		taken.Set(state.taken)
		errorText.Set("")
	}
	normalizedName := func() string { return strings.TrimSpace(name.Get()) }
	nameInvalid := func() bool {
		return normalizedName() != "" && !workflow.ValidSavedName(normalizedName())
	}
	a.drawSettingsDialogContent("workflow-save:"+run.ID, func() string { return tr("Save workflow") }, state.visible, 480, busy, errorText.Get, func() {
		ui.Text(tr("Name")).Style(s.Width(s.Fill), s.FontWeight(500))
		ui.Text(tr("Letters, digits and dashes, dots or underscores.")).Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		nameInput := designsystem.TextInputSignal(name).Placeholder(tr("Workflow name")).OnChange(func() {
			state.name = name.Peek()
			refreshTaken()
		})
		nameInput.Element.Key("workflow-save-name:" + run.ID).Style(s.Width(s.Fill)).Label(tr("Name"))
		ui.Show(nameInvalid, func() {
			ui.Text(tr("This name cannot be a file name.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
		})
		ui.Text(tr("Scope")).Style(s.Width(s.Fill), s.FontWeight(500))
		a.workflowSaveScopeChoices(run, scope, func(value string) {
			scope.Set(value)
			state.scope = value
			refreshTaken()
		})
		ui.Text(tr("Description")).Style(s.Width(s.Fill), s.FontWeight(500))
		description := designsystem.TextInput(&state.description).Placeholder(tr("What this workflow does"))
		description.Element.Key("workflow-save-description:" + run.ID).Style(s.Width(s.Fill)).Label(tr("Description"))
		ui.Show(func() bool { return normalizedName() != "" }, func() {
			ui.Text(func() string { return workflow.SavedPathPreview(scope.Get(), normalizedName()) }).
				Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		})
		ui.Show(taken.Get, func() {
			ui.Text(tr("A workflow with this name already exists; saving replaces it.")).
				Style(s.Width(s.Fill), s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Warning)))
		})
		if run.Script == "" {
			ui.Text(tr("This run did not record a script, so there is nothing to save.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Readable(a.palette.Danger)))
		}
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			textButton(tr("Cancel")).Disabled(busy).OnClick(func() { state.visible.Set(false) })
			primaryButton(tr("Save")).Disabled(func() bool {
				return busy() || normalizedName() == "" || nameInvalid() || run.Script == ""
			}).OnClick(func() {
				state.errorText = ""
				a.saveWorkflowRun(run, state)
				errorText.Set(state.errorText)
			})
		})
	})
}

func (a *App) workflowSaveScopeChoices(run contracts.WorkflowRun, scope *ui.Signal[string], selectScope func(string)) {
	choices := []struct{ value, label string }{
		{value: workflow.SavedScopeProject, label: tr("This project")},
		{value: workflow.SavedScopeGlobal, label: tr("This machine")},
	}
	if run.HostID != "" {
		choices = choices[:1]
	}
	ui.Row().Key("workflow-save-scopes:"+run.ID).Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, choice := range choices {
			selected := func() bool { return scope.Get() == choice.value }
			controlScopeChoice(choice.label, false, a.palette.Active).Role(ui.RoleRadio).Checked(selected).
				Style(s.Grow(1), s.When(selected, s.Background(a.palette.Active))).
				OnClick(func() { selectScope(choice.value) })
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
	state.visible.Set(false)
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
