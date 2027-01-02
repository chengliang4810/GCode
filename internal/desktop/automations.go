package desktop

import (
	"slices"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type automationPageState struct {
	Draft                        contracts.Automation
	schedule                     automationSchedule
	Open, Busy                   bool
	creating                     bool
	Error                        string
	DeleteID                     string
	SelectedID                   string
	Filter                       string
	visible                      *ui.Signal[bool]
	pageRevision, actionRevision *ui.Signal[uint64]
	listScroll, detailScroll     *ui.ScrollState
}

func (s *automationPageState) visibility() *ui.Signal[bool] {
	if s.visible == nil {
		s.visible = ui.NewSignal(s.Open)
		s.pageRevision = ui.NewSignal(uint64(0))
		s.actionRevision = ui.NewSignal(uint64(0))
		s.listScroll, s.detailScroll = ui.NewScrollState(), ui.NewScrollState()
	}
	return s.visible
}

func (s *automationPageState) showEditor(open bool) {
	s.visibility()
	s.Open = open
	s.visible.Set(open)
}

func (s *automationPageState) refreshPage() {
	s.visibility()
	s.pageRevision.Update(func(n uint64) uint64 { return n + 1 })
}

func (s *automationPageState) refreshAction() {
	s.visibility()
	s.actionRevision.Update(func(n uint64) uint64 { return n + 1 })
}

func (a *App) editAutomation(value *contracts.Automation) {
	s := &a.automationUI
	if s.Busy {
		return
	}
	s.creating = value == nil
	if s.creating {
		s.Draft = contracts.Automation{ID: contracts.NewID("automation"), Cron: "0 9 * * 1-5", Timezone: "Asia/Shanghai", Enabled: true}
	} else {
		s.Draft = *value
	}
	s.schedule = readAutomationSchedule(s.Draft, time.Now())
	s.Error = ""
	s.refreshAction()
	s.showEditor(true)
}

func (a *App) automationAction(command contracts.EditAutomation) {
	s := &a.automationUI
	if s.Busy {
		return
	}
	s.Busy, s.Error = true, ""
	s.refreshAction()
	command = command.Clone()
	ctx, service := a.ctx, a.service
	a.backgroundTask(func() func() {
		err := service.EditAutomation(ctx, command)
		return func() {
			s.Busy = false
			if err != nil {
				if s.Open {
					s.Error = a.serviceError(err)
				} else {
					a.notification(toastError, a.serviceError(err))
				}
				s.refreshAction()
				return
			}
			switch command.Action {
			case contracts.SaveAutomation:
				s.SelectedID = command.Automation.ID
				s.showEditor(false)
			case contracts.DeleteAutomation:
				s.DeleteID = ""
			}
			s.refreshAction()
			s.refreshPage()
			a.refreshAutomations()
		}
	})
}

func (a *App) refreshAutomations() {
	scope, generation := a.captureSessionScope()
	ctx, service := a.ctx, a.service
	a.backgroundTask(func() func() {
		snapshot, err := service.Snapshot(ctx, scope...)
		return func() {
			if !a.sessionGenerationCurrent(generation, scope) {
				return
			}
			if err != nil {
				a.notification(toastError, a.serviceError(err))
				return
			}
			a.apply(snapshot)
		}
	})
}

// automationPage is a master/detail workspace; editing stays in the shared modal.
func (a *App) automationPage(width func() float32) {
	s := &a.automationUI
	visible := s.visibility()
	ui.Watch(visible.Get, func(open, _ bool) { s.Open = open })
	ui.Dynamic(func() {
		s.pageRevision.Get()
		a.automationWorkspace(width)
	})
	newTitle, editTitle := tr("New automation"), tr("Edit automation")
	a.drawSettingsDialogContent("automation-editor-dialog", func() string {
		if !s.creating {
			return editTitle
		}
		return newTitle
	}, visible, 800, s.busy, s.errorText, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Children(a.automationForm)
	}, a.automationFormActions)
}

func (s *automationPageState) busy() bool {
	s.actionRevision.Get()
	return s.Busy
}

func (s *automationPageState) errorText() string {
	s.actionRevision.Get()
	return s.Error
}

func (a *App) automationWorkspace(width func() float32) {
	s := &a.automationUI
	jobs := make([]contracts.Automation, 0, len(a.state.Automations))
	for _, job := range a.state.Automations {
		if s.Filter == "active" && !job.Enabled || s.Filter == "paused" && job.Enabled {
			continue
		}
		jobs = append(jobs, job)
	}
	slices.SortStableFunc(jobs, func(a, b contracts.Automation) int { return strings.Compare(a.ProjectID, b.ProjectID) })
	var selected *contracts.Automation
	for i := range jobs {
		if jobs[i].ID == s.SelectedID {
			selected = &jobs[i]
			break
		}
	}
	if selected == nil && len(jobs) > 0 {
		selected = &jobs[0]
	}
	workspace := ui.Column().Key("automation-workspace").Style(style.Width(style.Fill), style.Height(style.Fill), style.MinWidth(0))
	workspace.Children(func() {
		ui.Row().Key("automation-header").Style(style.Width(style.Fill), style.Padding(16, 20), style.Gap(10), style.Align(style.Center)).Children(func() {
			icon("action-play", 18)
			ui.Text(tr("Automations")).Style(style.FontWeight(style.Bold))
			if n := len(a.state.Automations); n > 0 {
				ui.Textf("%d", n).Style(style.TextColor(style.Palette.TextMuted), style.FontFeatures("tnum"))
			}
			ui.Spacer().Style(style.Grow(1))
			ui.Show(func() bool { return len(a.state.Automations) > 0 }, func() {
				buttonWithIcon(tr("New automation"), "plus", designsystem.ButtonPrimary).Key("automation-new").Disabled(s.busy).OnClick(func() { a.editAutomation(nil) })
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		if len(a.state.Automations) == 0 {
			controlEmptyWorkspace("automation-empty", "action-play", tr("No automations"), func() {
				buttonWithIcon(tr("New automation"), "plus", designsystem.ButtonPrimary).Key("automation-new").Disabled(s.busy).OnClick(func() { a.editAutomation(nil) })
			})
			return
		}
		narrow := func() bool { return width() < 800 }
		body := ui.Box().Key("automation-body").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Align(style.Stretch),
			style.Dynamic(func() style.Attr {
				if narrow() {
					return style.Direction(style.Vertical)
				}
				return style.Direction(style.Horizontal)
			}))
		body.Children(func() {
			list := ui.Column().Key("automation-list").Style(style.Gap(12), style.Padding(16), style.MinHeight(0),
				style.Dynamic(func() style.Attr {
					if narrow() {
						return style.Of(style.Width(style.Fill), style.Height(212))
					}
					return style.Of(style.Width(280), style.Height(style.Fill), style.Shrink(0))
				}))
			list.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Wrap(true)).Children(func() {
					for _, option := range []struct{ value, label string }{{"", "All"}, {"active", "Active"}, {"paused", "Paused"}} {
						label, active := tr(option.label), s.Filter == option.value
						variant := designsystem.ButtonPlain
						if active {
							variant = designsystem.ButtonSecondary
						}
						designsystem.Button(label, variant).Key("automation-filter-" + option.value).Checked(active).
							Children(func() { ui.Text(label).Style(style.SingleLine(true)) }).OnClick(func() { s.Filter = option.value; s.refreshPage() })
					}
				})
				designsystem.ScrollViewport(s.listScroll).Key("automation-task-list").Label(tr("Automations")).Style(style.Grow(1), style.Width(style.Fill), style.Gap(8)).Children(func() {
					projects := make(map[string]string, len(a.state.Projects))
					for _, p := range a.state.Projects {
						projects[p.ID] = p.Name
					}
					for i, job := range jobs {
						if i == 0 || jobs[i-1].ProjectID != job.ProjectID {
							project, ok := projects[job.ProjectID]
							if !ok {
								project = tr("No project")
							}
							ui.Text(project).Style(style.TextColor(style.Palette.TextMuted), style.Margin(0, 0, 4, 0))
						}
						a.automationListItem(job, selected != nil && selected.ID == job.ID)
					}
				})
			})
			divider := ui.Box().Style(style.Background(style.Palette.Border), style.NoShrink(true))
			divider.Style(style.Dynamic(func() style.Attr {
				if narrow() {
					return style.Of(style.Width(style.Fill), style.Height(1))
				}
				return style.Of(style.Width(1), style.Height(style.Fill))
			}))
			detail := designsystem.ScrollViewport(s.detailScroll).Key("automation-detail")
			detail.Style(style.Grow(1), style.MinWidth(0), style.Justify(style.Start), style.Dynamic(func() style.Attr {
				if narrow() {
					return style.Of(style.Padding(16), style.Gap(10))
				}
				return style.Of(style.Padding(24), style.Gap(20))
			})).Children(func() {
				if selected == nil {
					ui.Box().Key("automation-detail-empty").Style(style.Width(style.Fill), style.Height(220), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(tr(automationEmptyLabel(s.Filter))).Style(style.TextColor(style.Palette.TextMuted))
					})
					return
				}
				job := *selected
				ui.Column().Key("automation-"+job.ID).Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
					ui.Text(job.Name).Style(style.FontWeight(style.Bold))
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
						summary, _ := automationSummary(job)
						automationSummaryTexts(summary)
					})
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
						textButton(tr("Edit")).Key("automation-edit-" + job.ID).Disabled(s.busy).OnClick(func() { a.editAutomation(&job) })
						label := "Resume"
						if job.Enabled {
							label = "Pause"
						}
						textButton(tr(label)).Key("automation-toggle-" + job.ID).Disabled(s.busy).OnClick(func() {
							a.automationAction(contracts.EditAutomation{Action: contracts.ToggleAutomation, ID: job.ID, Enabled: !job.Enabled})
						})
						textButton(tr("Delete")).Disabled(s.busy).OnClick(func() { s.DeleteID = job.ID; s.refreshPage() })
					})
					if s.DeleteID == job.ID {
						ui.Text(tr("Delete this automation? Conversations are kept."))
						ui.Row().Key("automation-delete-confirm-"+job.ID).Style(style.Gap(8)).
							OnShortcut(0, ui.KeyEscape, func() { s.DeleteID = ""; s.refreshPage() }).Children(func() {
							textButton(tr("Cancel")).AutoFocus().OnClick(func() { s.DeleteID = ""; s.refreshPage() })
							dangerButton(tr("Confirm delete")).Disabled(s.busy).OnClick(func() {
								a.automationAction(contracts.EditAutomation{Action: contracts.DeleteAutomation, ID: job.ID})
							})
						})
					}
				})
				ui.Text(tr("Prompt")).Style(style.TextColor(style.Palette.TextMuted))
				ui.Text(job.Prompt)
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
				directory := tr("No project")
				for _, p := range a.state.Projects {
					if p.ID == job.ProjectID {
						directory = p.Path
						break
					}
				}
				ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
					ui.Text(tr("Working directory")).Style(style.TextColor(style.Palette.TextMuted))
					ui.Text(directory).Selectable()
				})
				ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
					ui.Text(tr("Schedule")).Style(style.TextColor(style.Palette.TextMuted))
					ui.Text(job.Cron + "   " + job.Timezone).Style(style.FontFeatures("tnum")).Selectable()
					if job.Once {
						ui.Text(tr("Run once"))
					}
				})
				if job.Error != "" {
					ui.Text(job.Error).Style(style.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
				}
				if job.LastSessionID != "" && a.state.SessionIndex(job.LastSessionID) >= 0 {
					textButton(tr("Open session")).Key("automation-session-" + job.ID).OnClick(func() { a.selectSession(job.LastSessionID); a.navigate("chat/" + job.LastSessionID) })
				}
			})
		})
	})
}

func automationEmptyLabel(filter string) string {
	switch filter {
	case "active":
		return "No active automations"
	case "paused":
		return "No paused automations"
	}
	return "No automations"
}

func (a *App) automationListItem(job contracts.Automation, selected bool) {
	status, next := automationSummary(job)
	button := controlTileButton(selected).Key("automation-task-" + job.ID).Label(job.Name).Value(status)
	button.Style(style.Width(style.Fill)).Tooltip(job.Name + "\n" + status).OnClick(func() {
		a.automationUI.SelectedID = job.ID
		a.automationUI.detailScroll.ScrollTo(0, 0)
		a.automationUI.refreshPage()
	}).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			if job.Enabled {
				icon("action-play", 14)
			} else {
				icon("action-pause", 14)
			}
			ui.Text(job.Name).Style(style.FontWeight(style.Bold), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			if next != "" {
				ui.Text(next).Style(style.TextColor(style.Palette.TextMuted), style.SingleLine(true), style.NoShrink(true))
			}
		})
	})
}

func automationSummary(job contracts.Automation) (status, next string) {
	if !job.Enabled {
		return tr("Paused"), ""
	}
	if job.NextAt.IsZero() {
		return job.Cron + " " + job.Timezone, ""
	}
	loc, err := time.LoadLocation(job.Timezone)
	if err != nil {
		loc = time.Local
	}
	next = job.NextAt.In(loc).Format("01-02 15:04")
	return tr("Next run") + " " + next, next
}

func automationSummaryTexts(parts ...string) {
	for _, part := range parts {
		ui.Text(part).Style(style.TextColor(style.Palette.TextMuted))
	}
}

func (a *App) automationForm() {
	s := &a.automationUI
	d := &s.Draft
	retainDialogFocus(resourceText("automation-name", "Automation name", &d.Name), s.busy)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(tr("Prompt")).Style(style.TextColor(a.palette.Muted))
		prompt := designsystem.TextArea(&d.Prompt).Element.Key("automation-prompt").Style(style.Height(140), style.Width(style.Fill)).Label(tr("Automation prompt"))
		retainDialogFocus(prompt, s.busy)
	})
	projects := []settingOption{{"", "No project"}}
	for _, p := range a.state.Projects {
		projects = append(projects, settingOption{p.ID, p.Path})
	}
	a.automationSelect("automation-project", "Working directory", &d.ProjectID, projects)
	automationSection("Trigger settings", a.automationScheduleEditor)
}

func automationField(basis float32, draw func()) {
	ui.Column().Style(style.Basis(basis), style.Grow(1), style.MinWidth(0)).Children(draw)
}

func automationSection(title string, draw func()) {
	ui.Column().Key(title).Style(style.Width(style.Fill), style.Padding(8, 0, 0, 0), style.Gap(8)).Children(func() {
		ui.Text(tr(title)).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(600))
		draw()
	})
}

func (a *App) automationSelect(key, label string, value *string, options []settingOption) *ui.Signal[string] {
	var selected *ui.Signal[string]
	ui.Column().Key(key+"-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		ui.Text(tr(label)).Style(style.TextColor(a.palette.Muted))
		selected = ui.NewSignal(*value)
		sel := designsystem.SelectSignal(selected)
		shown := func() string {
			current := selected.Get()
			for _, option := range options {
				if current == option.value {
					return tr(option.label)
				}
			}
			return current
		}
		sel.Trigger.Key(key).Label(tr(label)).Value(shown).Style(style.Width(style.Fill)).OnChange(func() { *value = selected.Peek() }).Children(func() {
			ui.Text(shown).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			icon("alt-arrow-down", 13)
		})
		sel.Popup(func(panel ui.Element) {
			designsystem.SelectPopup(panel, sel.Trigger).Children(func() {
				designsystem.ScrollViewport(ui.NewScrollState()).Key(key + "-choices").Style(style.MaxHeight(240)).Children(func() {
					for _, option := range options {
						name := tr(option.label)
						designsystem.SelectItem(sel.Item(option.value)).Label(name).Children(func() { ui.Text(name).Style(style.SingleLine(true)) })
					}
				})
			})
		})
	})
	return selected
}

func (a *App) automationFormActions() {
	s := &a.automationUI
	d := &s.Draft
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
		textButton(tr("Cancel")).OnClick(func() { s.showEditor(false) })
		primaryButton(tr("Save")).Key("automation-save").OnClick(func() {
			if message := s.schedule.apply(d); message != "" {
				s.Error = tr(message)
				s.refreshAction()
				return
			}
			a.automationAction(contracts.EditAutomation{Action: contracts.SaveAutomation, Create: s.creating, Automation: d})
		})
	})
}
