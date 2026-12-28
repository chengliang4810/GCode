package workbench

import (
	"context"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"

	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (s *State) gitCommitButton() {
	service, ok := s.backend.(contracts.GitCommitService)
	if !ok {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	ui.OnCleanup(cancel)
	visible := ui.NewSignal(false)
	pending := ui.NewSignal(false)
	loading := ui.NewSignal(false)
	includeAll := ui.NewSignal(false)
	message := ui.NewSignal("")
	failure := ui.NewSignal("")
	status := ui.NewSignal[*contracts.GitStatus](nil)
	currentScope := func() contracts.GitHistoryRequest {
		return contracts.GitHistoryRequest{SessionID: s.scopeID, ProjectID: s.ProjectID}
	}
	var scope contracts.GitHistoryRequest
	busy := func() bool { return pending.Get() || loading.Get() }
	refresh := func() {
		if pending.Peek() || loading.Peek() {
			return
		}
		scope = currentScope()
		request := scope
		includeAll.Set(false)
		loading.Set(true)
		failure.Set("")
		status.Set(nil)
		s.gitTask(ctx, func() func() {
			next, err := service.GitStatus(ctx, request)
			return func() {
				loading.Set(false)
				if err != nil {
					failure.Set(err.Error())
					return
				}
				status.Set(&next)
			}
		})
	}
	disabled := func() bool {
		state := status.Get()
		if busy() || state == nil || strings.TrimSpace(message.Get()) == "" {
			return true
		}
		if includeAll.Get() {
			return state.IncludeAllError != "" || len(state.Unstaged) == 0
		}
		return len(state.Staged) == 0
	}
	submit := func() {
		if disabled() {
			return
		}
		if scope != currentScope() {
			failure.Set(tr("The workspace changed. Refresh to review the files."))
			status.Set(nil)
			return
		}
		request := contracts.GitCommitRequest{Scope: scope, Revision: status.Peek().Revision, Message: message.Peek(), IncludeAll: includeAll.Peek()}
		pending.Set(true)
		failure.Set("")
		s.gitTask(ctx, func() func() {
			_, err := service.CommitGit(ctx, request)
			return func() {
				pending.Set(false)
				if err != nil {
					status.Set(nil)
					failure.Set(err.Error())
					return
				}
				visible.Set(false)
				message.Set("")
				s.refreshGitHistory(true)
			}
		})
	}
	designsystem.TextButton(tr("Commit"), designsystem.ButtonPlain).Key("history-commit").Label(tr("Commit changes")).Disabled(func() bool {
		s.historyRevision.Get()
		return busy() || s.gitHistory.loading || !s.gitHistory.result.Repository
	}).OnClick(func() {
		if scope != currentScope() {
			message.Set("")
		}
		visible.Set(true)
		refresh()
	})
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && pending.Peek() {
			visible.Set(true)
		}
	})
	viewport := ui.Current().Size()
	p := s.palette()
	designsystem.Dialog(visible, p, func(panel ui.Element) {
		panel.Style(style.Padding(20), style.Gap(12), style.MinWidth(280), style.MaxWidth(560))
		panel.Key("git-commit-dialog").Label(tr("Commit changes")).Style(style.Gap(12),
			style.Width(func() float32 { return max(1, min(560, viewport.Get().Width-40)) }),
			style.MaxHeight(func() float32 { return max(1, viewport.Get().Height-40) }))
		ui.Text(tr("Commit changes"))
		designsystem.ScrollViewport(ui.NewScrollState()).Key("git-commit-content").Style(style.Width(style.Fill), style.Gap(10), style.MaxHeight(func() float32 { return max(1, viewport.Get().Height-200) })).Children(func() {
			input := designsystem.TextAreaSignal(message).Placeholder(tr("Commit message"))
			input.Element.Key("git-commit-message").Label(tr("Commit message")).Disabled(pending.Get).AutoFocus().Style(style.Width(style.Fill), style.Height(90))
			ui.Show(loading.Get, func() { ui.Text(tr("Loading changes…")) })
			ui.Show(func() bool { return failure.Get() != "" }, func() { ui.Text(failure).Role(ui.RoleAlert).Style(style.TextColor(style.Palette.Danger)) })
			ui.DynamicOn(status.Get, func(state *contracts.GitStatus) {
				if state == nil {
					return
				}
				ui.Text(tr("Branch") + " — " + state.Branch)
				if len(state.Staged)+len(state.Unstaged) == 0 && state.IncludeAllError == "" {
					ui.Text(tr("No changes to commit."))
					return
				}
				if len(state.Unstaged) > 0 || state.IncludeAllError != "" {
					designsystem.CheckboxSignal(includeAll, tr("Include all unstaged and untracked files")).Key("git-commit-all").
						Disabled(func() bool { return pending.Get() || state.IncludeAllError != "" })
				}
				if state.IncludeAllError != "" {
					ui.Column().Style(style.Width(style.Fill), style.Padding(0, design.SpaceMD, 0, 0)).Children(func() {
						ui.Text(state.IncludeAllError).Key("git-commit-all-error").Role(ui.RoleAlert).Label(state.IncludeAllError).
							Selectable().Style(style.Width(style.Fill), style.TextColor(p.Readable(p.Danger)))
					})
				}
				if len(state.Staged) > 0 {
					ui.Text(tr("Staged changes"))
					ui.Text(strings.Join(state.Staged, "\n")).Selectable()
				}
				if len(state.Unstaged) > 0 {
					ui.Text(tr("Unstaged changes"))
					ui.Text(strings.Join(state.Unstaged, "\n")).Selectable()
				}
			})
		})
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			designsystem.TextButton(tr("Refresh"), designsystem.ButtonPlain).Key("git-commit-refresh").Disabled(busy).OnClick(refresh)
			ui.Spacer()
			designsystem.TextButton(tr("Cancel"), designsystem.ButtonPlain).Key("git-commit-cancel").Disabled(pending.Get).OnClick(func() { visible.Set(false) })
			designsystem.TextButton(tr("Commit"), designsystem.ButtonPrimary).Key("git-commit-confirm").Disabled(disabled).OnClick(submit)
		})
	})
}
