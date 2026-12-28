package desktop

import (
	"context"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) worktreeSettings() {
	a.settingsCard(func() {
		a.settingsRow("Worktree branch prefix", "", a.worktreeBranchPrefixSetting)
		line()
		a.retentionRow("worktree-cleanup", "Clean up unused worktrees after", "Counts from deletion of the last conversation. Worktrees with local changes or unmerged commits are kept.", "", &a.state.Settings.General.WorktreeCleanupAfter)
	})
	service, ok := a.service.(contracts.WorktreeService)
	if !ok {
		ui.Text(tr("Worktrees are unavailable on this host."))
		return
	}
	choices := ui.NewMemoFunc(func() []settingOption {
		a.sidebarUI.updates().Get()
		var projects []settingOption
		for _, project := range a.state.Projects {
			if project.GitDetected {
				projects = append(projects, settingOption{project.ID, project.Name})
			}
		}
		return projects
	}, slices.Equal[[]settingOption])
	current := ui.NewSignal(a.projectID)
	ui.WatchFunc(choices.Get, func(projects, _ []settingOption) {
		if len(projects) > 0 && !slices.ContainsFunc(projects, func(p settingOption) bool { return p.value == current.Peek() }) {
			current.Set(projects[0].value)
		}
	}, nil)
	ui.Dynamic(func() {
		projects := choices.Get()
		if len(projects) == 0 {
			ui.Text(tr("Open a Git project to manage its worktrees."))
			return
		}
		ui.DynamicOn(current.Get, func(id string) {
			for _, project := range a.state.Projects {
				if project.ID == id {
					a.projectWorktrees(service, project, current, projects)
					return
				}
			}
		})
	})
}

func worktreeChoice(key, title string, value *ui.Signal[string], options []settingOption, busy func() bool) {
	choice := designsystem.SelectSignal(value)
	shown := func() string {
		for _, opt := range options {
			if opt.value == value.Get() {
				return opt.label
			}
		}
		return value.Get()
	}
	choice.Trigger.Key(key).Label(tr(title)).Disabled(busy).Value(shown).Style(style.MaxWidth(200), style.MinWidth(0), style.Shrink(1)).Children(func() {
		ui.Text(shown).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		icon("alt-arrow-down", 13)
	})
	choice.Popup(func(panel ui.Element) {
		designsystem.SelectPopup(panel, choice.Trigger).Style(style.MinWidth(200), style.MaxWidth(320)).Children(func() {
			designsystem.ScrollViewport(ui.NewScrollState()).Style(style.MaxHeight(280)).Children(func() {
				for _, opt := range options {
					designsystem.SelectItem(choice.Item(opt.value)).Label(opt.label).Children(func() {
						ui.Text(opt.label).Style(style.Grow(1), style.SingleLine(true))
						ui.Show(func() bool { return opt.value == value.Get() }, func() { icon("check", 13) })
					})
				}
			})
		})
	})
}

func (a *App) projectWorktrees(service contracts.WorktreeService, project contracts.Project, current *ui.Signal[string], projects []settingOption) {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	busy := ui.NewSignal(false)
	rows := ui.NewSignalFunc([]contracts.WorktreeStatus(nil), func(x, y []contracts.WorktreeStatus) bool { return false })
	loading := ui.NewSignal(false)
	failure := ui.NewSignal("")
	visible := ui.NewSignal(false)
	ui.Watch(visible.Get, func(open, _ bool) {
		if !open && busy.Peek() {
			visible.Set(true)
		}
	})
	creating := ui.NewSignal(false)
	target := ui.NewSignal[*contracts.WorktreeStatus](nil)
	actionError := ui.NewSignal("")
	base := ui.NewSignal(project.Branch)
	reload := func() {
		if loading.Peek() || busy.Peek() {
			return
		}
		loading.Set(true)
		a.backgroundTask(func() func() {
			next, err := service.ListWorktrees(ctx, contracts.WorktreeListRequest{ProjectID: project.ID})
			return func() {
				if ctx.Err() != nil {
					return
				}
				loading.Set(false)
				if err != nil {
					failure.Set(err.Error())
					return
				}
				failure.Set("")
				rows.Set(next)
			}
		})
	}
	disabled := func() bool { return busy.Get() || loading.Get() }
	a.settingsCard(func() {
		a.settingsRow("Project", "", func() {
			ui.Row().Style(style.Align(style.Center), style.MinWidth(0), style.Shrink(1), style.Gap(6)).Children(func() {
				worktreeChoice("worktree-project", "Choose project", current, projects, busy.Get)
				iconButton("refresh", tr("Refresh worktrees")).Key("worktree-refresh").Disabled(disabled).OnClick(reload)
				primaryButton(tr("Create")).Key("worktree-new").Label(tr("Create worktree")).Disabled(disabled).OnClick(func() {
					actionError.Set("")
					base.Set(project.Branch)
					target.Set(nil)
					creating.Set(true)
					visible.Set(true)
				})
			})
		})
		ui.Show(func() bool { return failure.Get() != "" }, func() {
			inlineError(a.palette, "worktrees-error", failure.Peek(), 120)
		})
		ui.Dynamic(func() {
			a.worktreeList(project, rows.Get(), func() bool { return disabled() || failure.Get() != "" }, func(row contracts.WorktreeStatus) {
				actionError.Set("")
				target.Set(&row)
				creating.Set(false)
				visible.Set(true)
			})
		})
	})
	submit := func() {
		if busy.Peek() {
			return
		}
		create, selected, branch := creating.Peek(), target.Peek(), base.Peek()
		if !create && (selected == nil || selected.Protection != "") {
			return
		}
		actionError.Set("")
		busy.Set(true)
		a.backgroundTask(func() func() {
			var err error
			if create {
				_, err = service.CreateWorktree(ctx, contracts.WorktreeCreateRequest{ProjectID: project.ID, Base: branch})
			} else {
				err = service.RemoveWorktree(ctx, contracts.WorktreeRemoveRequest{ProjectID: project.ID, WorktreeID: selected.Worktree.ID, Head: selected.Head})
			}
			return func() {
				if ctx.Err() != nil {
					return
				}
				busy.Set(false)
				if err != nil {
					actionError.Set(err.Error())
					return
				}
				visible.Set(false)
				reload()
			}
		})
	}
	title := func() string {
		if creating.Get() {
			return tr("Create worktree")
		}
		return tr("Remove worktree")
	}
	a.drawSettingsDialogContent("worktree-action", title, visible, 480, busy.Get, actionError.Get, func() {
		if !creating.Peek() {
			if row := target.Peek(); row != nil {
				ui.Text(row.Worktree.Branch)
				ui.Text(row.Worktree.Path)
				ui.Text(tr("The worktree directory will be removed. Its branch will be kept."))
			}
			return
		}
		var choices []settingOption
		for _, branch := range project.Branches {
			choices = append(choices, settingOption{branch, branch})
		}
		a.settingsRow("Base branch", "", func() {
			worktreeChoice("worktree-base", "Choose base branch", base, choices, busy.Get)
		})
	}, func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
			ui.Spacer()
			textButton(tr("Cancel")).Disabled(busy.Get).OnClick(func() { visible.Set(false) })
			if creating.Peek() {
				primaryButton(tr("Create")).Key("worktree-confirm-create").Disabled(func() bool { return busy.Get() || base.Get() == "" }).OnClick(submit)
			} else {
				dangerButton(tr("Remove")).Key("worktree-confirm-remove").Disabled(busy.Get).OnClick(submit)
			}
		})
	})
	reload()
}

func (a *App) worktreeList(project contracts.Project, rows []contracts.WorktreeStatus, disabled func() bool, remove func(contracts.WorktreeStatus)) {
	if rows == nil {
		for _, tree := range project.Worktrees {
			line()
			title, path := worktreeSummary(tree)
			a.settingsRowWithText("worktree-"+tree.ID, title, path, func() {}).Tooltip(tree.Path)
		}
		return
	}
	for _, row := range rows {
		line()
		a.worktreeRow(project, row, disabled, func() { remove(row) })
	}
}

func worktreeSummary(tree contracts.Worktree) (string, string) {
	title := tree.Branch
	if title == "" {
		title = tree.Name
	}
	path := tree.Path
	if last := strings.LastIndexAny(path, `/\`); last > 0 && len([]rune(path)) > 42 {
		if before := strings.LastIndexAny(path[:last], `/\`); before > 0 && len([]rune(path[before:])) <= 24 {
			last = before
		}
		path = "…" + path[last:]
	}
	return title, path
}

func (a *App) worktreeRow(project contracts.Project, row contracts.WorktreeStatus, disabled func() bool, remove func()) {
	tree := row.Worktree
	title, path := worktreeSummary(tree)
	details := ui.NewSignal(false)
	key := "worktree-" + tree.ID
	reason := worktreeProtectionText(row)
	if len(row.Sessions) != 0 {
		var names []string
		for _, item := range row.Sessions[:min(2, len(row.Sessions))] {
			names = append(names, item.Title)
		}
		path += "\n" + strings.Join(names, " — ")
		if len(row.Sessions) > 2 {
			path += " …"
		}
	}
	a.settingsRowWithText(key, title, path, func() {
		ui.Row().Style(style.Gap(4), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			status := "check"
			switch {
			case row.Protection == contracts.WorktreeLocked || row.Protection == contracts.WorktreeUnavailable || row.Dirty || row.Protection == contracts.WorktreeUnmerged:
				status = "danger-triangle"
			case len(row.Sessions) > 0:
				status = "chat-round-line"
			case row.Protection == contracts.WorktreePrimary:
				status = "git-branch"
			case row.Protection == contracts.WorktreeExternal:
				status = "worktree"
			}
			iconButton(status, tr("Worktree details")+" — "+title).Key(key + "-details").Tooltip(reason).OnClick(func() { details.Set(true) })
			if a.localProjectFolder(project) {
				iconButton("folder", tr("Open folder")+" — "+title).Key(key + "-folder").Disabled(func() bool { return row.Protection == contracts.WorktreeUnavailable }).OnClick(func() {
					folder := project
					folder.Path = tree.Path
					a.openProjectFolder(folder)
				})
			}
			iconButton("pen-new-square", tr("New chat in worktree")+" — "+title).Key(key + "-open").Disabled(func() bool { return disabled() || tree.Branch == "" || row.Protection == contracts.WorktreeUnavailable }).OnClick(func() {
				a.newWorktreeConversation(project.ID, tree)
			})
			if row.Protection != contracts.WorktreePrimary && row.Protection != contracts.WorktreeExternal {
				tooltip := tr("Remove worktree")
				if row.Protection != "" {
					tooltip = reason
				}
				iconButton("trash-bin-minimalistic", tr("Remove worktree")+" — "+title).Key(key + "-remove").Tooltip(tooltip).Disabled(func() bool { return disabled() || row.Protection != "" }).OnClick(remove)
			}
		})
	}).Tooltip(tree.Path)
	a.drawSettingsDialogContent(key+"-dialog", func() string { return title }, details, 520, func() bool { return false }, nil, func() {
		ui.Text(tree.Path).Selectable()
		ui.Text(reason)
		for _, session := range row.Sessions {
			label := session.Title
			if label == "" {
				label = tr("Untitled")
			}
			textButton(label).Key(key + "-session-" + session.ID).OnClick(func() { details.Set(false); a.selectSession(session.ID) })
		}
		if row.TotalChanges > 0 {
			ui.Text(tr("Changed files (%d)", row.TotalChanges))
			for _, change := range row.Changes {
				ui.Text(change.Status + "   " + change.Path)
			}
			if row.TotalChanges > len(row.Changes) {
				ui.Text(tr("Showing the first %d files.", len(row.Changes)))
			}
		}
	}, nil)
}

func worktreeProtectionText(row contracts.WorktreeStatus) string {
	switch row.Protection {
	case contracts.WorktreePrimary:
		return tr("Main worktree")
	case contracts.WorktreeExternal:
		return tr("Worktree created outside GCode")
	case contracts.WorktreeUnavailable:
		return tr("Worktree is unavailable")
	case contracts.WorktreeInUse:
		return tr("Worktree is in use")
	case contracts.WorktreeDirty:
		return tr("Local changes or ignored files are present.")
	case contracts.WorktreeLocked:
		return tr("Worktree is locked")
	case contracts.WorktreeUnmerged:
		return tr("Commits have not been merged into %s.", row.Worktree.BaseRef)
	}
	return tr("No uncommitted changes")
}

func (a *App) newWorktreeConversation(projectID string, tree contracts.Worktree) {
	draft := a.sessionStates[""]
	if a.pendingNew || a.drafts[""] != "" || draft.Draft != "" || len(draft.Attachments)+len(draft.Annotations) > 0 ||
		a.sessionID == "" && (a.draft != "" || len(a.attachments)+len(a.annotations) > 0) {
		a.notification(toastError, a.t("Finish your current draft before starting another chat."))
		return
	}
	if !slices.ContainsFunc(a.state.Projects, func(p contracts.Project) bool { return p.ID == projectID }) {
		return
	}
	a.newProjectConversation(projectID)
	a.syncComposerFooterGit()
	a.footerGit.Kind = contracts.CheckoutCurrent
	a.footerGit.Branch = tree.Branch
	a.ensureComposerFooterRefs(true)
	a.footerGit.refreshRefView()
}
