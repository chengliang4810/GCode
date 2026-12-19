package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type automationPageState struct {
	Draft                        contracts.Automation
	Interval                     string
	Open, Busy                   bool
	Error                        string
	DeleteID                     string
	SelectedID                   string
	Filter                       string
	HistoryID                    string
	HistoryPage                  int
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

const automationHistoryPageSize = 50

func automationRunPage(runs []contracts.AutomationRun, id string, page int) ([]contracts.AutomationRun, bool) {
	result := make([]contracts.AutomationRun, 0, automationHistoryPageSize)
	skip := max(0, page) * automationHistoryPageSize
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].AutomationID != id {
			continue
		}
		if skip > 0 {
			skip--
			continue
		}
		if len(result) == automationHistoryPageSize {
			return result, true
		}
		result = append(result, runs[i])
	}
	return result, false
}

func (a *App) editAutomation(value *contracts.Automation) {
	s := &a.automationUI
	s.Draft = contracts.Automation{Name: "", Mode: "cron", Cron: "0 9 * * 1-5", Timezone: "Asia/Shanghai", Enabled: true, IntervalSeconds: 3600}
	if len(a.state.Models) > 0 {
		s.Draft.ModelID = a.state.Models[0].ID
	}
	if value != nil {
		s.Draft = *value
	}
	s.Interval = strconv.FormatInt(s.Draft.IntervalSeconds, 10)
	s.Error = ""
	s.refreshAction()
	s.showEditor(true)
}

func (a *App) automationAction(command contracts.Command, after func()) {
	s := &a.automationUI
	if s.Busy {
		return
	}
	s.Busy, s.Error = true, ""
	s.refreshAction()
	command = command.Clone()
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := a.service.Execute(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			s.Busy = false
			defer s.refreshAction()
			if err != nil {
				s.Error = err.Error()
				return
			}
			if snapshotErr != nil {
				s.Error = snapshotErr.Error()
				return
			}
			if a.sessionGenerationCurrent(generation, scope) {
				a.apply(snapshot)
			}
			if after != nil {
				after()
			}
		}
	})
}

// automationPage is a master/detail workspace; editing stays in the shared modal.
func (a *App) automationPage() {
	s := &a.automationUI
	visible := s.visibility()
	ui.Watch(visible.Get, func(open, _ bool) { s.Open = open })
	ui.Dynamic(func() {
		s.pageRevision.Get()
		a.automationWorkspace()
	})
	newTitle, editTitle := tr("New automation"), tr("Edit automation")
	a.drawSettingsDialogContent("automation-editor-dialog", func() string {
		if s.Draft.ID != "" {
			return editTitle
		}
		return newTitle
	}, visible, 800, s.busy, s.errorText, func() {
		ui.Column().Style(style.Width(style.Fill), style.Gap(12)).Disabled(s.busy).Children(a.automationForm)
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

func (a *App) automationWorkspace() {
	c := ui.Current()
	s := &a.automationUI
	jobs := []contracts.Automation{}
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
		}
	}
	if selected == nil && len(jobs) > 0 {
		selected = &jobs[0]
	}
	ui.Column().Key("automation-workspace").Style(style.Width(style.Fill), style.Height(style.Fill), style.Gap(0)).Children(func() {
		ui.Row().Key("automation-header").Style(style.Width(style.Fill), style.Padding(16, 20), style.Gap(10), style.Align(style.Center)).Children(func() {
			icon("widget", 18)
			ui.Text(tr("Automations")).Style(style.FontWeight(style.Bold))
			ui.Textf("%d", len(a.state.Automations)).Style(style.TextColor(style.Palette.TextMuted))
			ui.Spacer().Style(style.Grow(1))
			ui.Show(func() bool { return len(a.state.Automations) > 0 }, func() {
				// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
				buttonWithIcon(tr("New automation"), "plus", designsystem.ButtonPrimary).Key("automation-new").Disabled(s.busy).OnClick(func() { a.editAutomation(nil) })
			})
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.Show(func() bool { return s.errorText() != "" && !s.visibility().Get() }, func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.errorText).Style(style.Margin(12, 20), style.TextColor(a.palette.Readable(a.palette.Danger)))
		})
		if len(a.state.Automations) == 0 {
			ui.Box().Key("automation-empty").Style(style.Width(style.Fill), style.Grow(1), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ui.Column().Style(style.Align(style.Center), style.Gap(12), style.Padding(24)).Children(func() {
					icon("widget", 28)
					ui.Text(tr("No automations")).Style(style.TextColor(style.Palette.TextMuted))
					// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
					buttonWithIcon(tr("New automation"), "plus", designsystem.ButtonPrimary).Key("automation-new").Disabled(s.busy).OnClick(func() { a.editAutomation(nil) })
				})
			})
			return
		}
		viewport := c.Size()
		narrow := func() bool { return viewport.Get().Width < 800 }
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
						return style.Of(style.Width(style.Fill), style.Height(190))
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
				ui.ScrollView().Key("automation-task-list").Label(tr("Automations")).TrackScroll(s.listScroll).Style(style.Grow(1), style.Width(style.Fill), style.Gap(8)).Children(func() {
					lastGroup := "\x00"
					for _, value := range jobs {
						job := value
						project := tr("No project")
						for _, p := range a.state.Projects {
							if p.ID == job.ProjectID {
								project = p.Name
							}
						}
						// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
						if lastGroup != project {
							ui.Text(project).Style(style.TextColor(style.Palette.TextMuted), style.Margin(0, 0, 4, 0))
							lastGroup = project
						}
						// TODO(mygo 1.0): controlTileButton no longer takes a context: give the key to the element it makes with .Key
						controlTileButton(selected != nil && selected.ID == job.ID).Style(style.Width(style.Fill)).Label(job.Name).OnClick(func() { s.SelectedID = job.ID; s.detailScroll.ScrollTo(0, 0); s.refreshPage() }).Children(func() {
							ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
								ui.Text(job.Name).Style(style.FontWeight(style.Bold), style.SingleLine(true))
								ui.Row().Style(style.Gap(8)).Children(func() { automationSummaryTexts(a.automationSummary(job)...) })
							})
						})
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
			ui.ScrollView().Key("automation-detail").TrackScroll(s.detailScroll).Style(style.Grow(1), style.MinWidth(0), style.Padding(24), style.Gap(20), style.Justify(style.Start)).Children(func() {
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
						automationSummaryTexts(slices.Concat(a.automationSummary(job), []string{job.ModelID})...)
					})
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
						// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
						buttonWithIcon(tr("Run now"), "action-play", designsystem.ButtonPlain).Key("automation-run-" + job.ID).Disabled(s.busy).OnClick(func() { a.automationAction(contracts.Command{Kind: "automation.run", ID: job.ID}, nil) })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Edit")).Disabled(s.busy).OnClick(func() { a.editAutomation(&job) })
						label := "Resume"
						if job.Enabled {
							label = "Pause"
						}
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr(label)).Disabled(s.busy).OnClick(func() {
							a.automationAction(contracts.Command{Kind: "automation.toggle", ID: job.ID, Enabled: !job.Enabled}, nil)
						})
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Delete")).Disabled(s.busy).OnClick(func() { s.DeleteID = job.ID; s.refreshPage() })
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if s.DeleteID == job.ID {
						ui.Text(tr("Delete this automation and its run history? Conversations are kept."))
						ui.Row().Key("automation-delete-confirm-"+job.ID).Style(style.Gap(8)).
							OnShortcut(0, ui.KeyEscape, func() { s.DeleteID = ""; s.refreshPage() }).Children(func() {
							textButton(tr("Cancel")).AutoFocus().OnClick(func() { s.DeleteID = ""; s.refreshPage() })
							textButton(tr("Confirm delete")).Disabled(s.busy).OnClick(func() {
								a.automationAction(contracts.Command{Kind: "automation.delete", ID: job.ID}, func() { s.DeleteID = "" })
							})
						})
					}
				})
				ui.Text(tr("Prompt")).Style(style.TextColor(style.Palette.TextMuted))
				ui.Text(job.Prompt)
				ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
				ui.Text(tr("Recent runs")).Style(style.FontWeight(style.Bold))
				if s.HistoryID != job.ID {
					s.HistoryID, s.HistoryPage = job.ID, 0
				}
				runs, older := automationRunPage(a.state.AutomationRuns, job.ID, s.HistoryPage)
				if len(runs) == 0 && s.HistoryPage > 0 {
					s.HistoryPage = 0
					runs, older = automationRunPage(a.state.AutomationRuns, job.ID, 0)
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if s.HistoryPage > 0 || older {
					ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Newer runs")).Disabled(s.HistoryPage == 0).OnClick(func() { s.HistoryPage--; s.refreshPage() })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Older runs")).Disabled(!older).OnClick(func() { s.HistoryPage++; s.refreshPage() })
					})
				}
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, run := range runs {
					ui.Column().Key("automation-history-"+run.ID).Style(style.Width(style.Fill), style.Padding(16), style.Gap(12), style.Radius(10), style.BorderWidth(1), style.BorderColor(style.Palette.Border), style.Background(style.Palette.Surface)).Children(func() {
						ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
							ui.Text(run.StartedAt.Local().Format("2006-01-02 15:04:05")).Style(style.FontWeight(style.Bold))
							ui.Spacer().Style(style.Grow(1))
							ui.Text(tr(run.Status)).Style(style.TextColor(style.Palette.TextMuted))
						})
						if !run.FinishedAt.IsZero() {
							ui.Text(i18n.Duration(a.state.Settings.General.Language, run.FinishedAt.Sub(run.StartedAt).Milliseconds())).Style(style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted))
						}
						if run.Error != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(run.Error).Style(style.TextColor(a.palette.Readable(a.palette.Danger)))
						}
						if run.SessionID != "" {
							// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
							textButton(tr("Open session")).OnClick(func() { a.selectSession(run.SessionID); a.navigate("chat/" + run.SessionID) })
						}
					})
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(runs) == 0 {
					ui.Text(tr("No runs yet")).Style(style.TextColor(style.Palette.TextMuted))
				}
			})
		})
	})
}

// automationSummary returns the schedule reading in parts so the caller renders
// one text per part and the row gap divides them.
func automationEmptyLabel(filter string) string {
	switch filter {
	case "active":
		return "No active automations"
	case "paused":
		return "No paused automations"
	}
	return "No automations"
}

func (a *App) automationSummary(job contracts.Automation) []string {
	if !job.Enabled {
		return []string{tr("Paused")}
	}
	if !job.NextAt.IsZero() {
		loc, err := time.LoadLocation(job.Timezone)
		if err != nil {
			loc = time.Local
		}
		return []string{tr("Next run"), job.NextAt.In(loc).Format("01-02 15:04")}
	}
	switch job.Mode {
	case "cron":
		return []string{job.Cron, job.Timezone}
	case "interval":
		return []string{tr("After completion"), i18n.Duration(a.state.Settings.General.Language, job.IntervalSeconds*1000)}
	default:
		return []string{tr("Manual")}
	}
}

func automationSummaryTexts(parts ...string) {
	for _, part := range parts {
		ui.Text(part).Style(style.TextColor(style.Palette.TextMuted))
	}
}

func (a *App) automationForm() {
	s := &a.automationUI
	d := &s.Draft
	resourceText("automation-name", "Automation name", &d.Name)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Prompt")).Style(style.TextColor(a.palette.Muted))
		designsystem.TextArea(&d.Prompt).Key("automation-prompt").Style(style.Height(140), style.Width(style.Fill)).Label(tr("Automation prompt"))
	})
	projects := []settingOption{{"", "No project"}}
	for _, p := range a.state.Projects {
		projects = append(projects, settingOption{p.ID, p.Name})
	}
	models := []settingOption{}
	for _, m := range a.state.Models {
		models = append(models, settingOption{m.ID, m.Label})
	}
	ui.Row().Key("automation-context-fields").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
		automationField(160, func() { a.automationSelect("automation-project", "Project", &d.ProjectID, projects) })
		var providerModel *ui.Signal[string]
		automationField(220, func() { providerModel = a.automationSelect("automation-model", "Model", &d.ModelID, models) })
		ui.DynamicOn(providerModel.Get, func(id string) {
			levels := []settingOption{{"", "Default"}}
			for _, m := range a.state.Models {
				if m.ID == id {
					for _, level := range m.ReasoningLevels {
						levels = append(levels, settingOption{level, level})
					}
					break
				}
			}
			automationField(150, func() { a.automationSelect("automation-reasoning", "Reasoning effort", &d.ReasoningLevel, levels) })
		})
	})
	targets := []settingOption{{"", "Create a session"}}
	for _, session := range a.state.Sessions {
		if !session.Archived && !session.ManagedExecution() {
			targets = append(targets, settingOption{session.ID, session.Title})
		}
	}
	automationSection("Session behavior", func() {
		a.automationSelect("automation-target", "Bind existing session", &d.TargetSessionID, targets)
		designsystem.Checkbox(&d.Continuous, tr("Continue the same session")).Key("automation-continuous")
	})
	automationSection("Trigger settings", func() {
		var mode *ui.Signal[string]
		ui.Row().Key("automation-trigger-fields").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
			automationField(150, func() {
				mode = a.automationSelect("automation-mode", "Schedule", &d.Mode, []settingOption{{"cron", "Cron"}, {"interval", "After completion"}, {"manual", "Manual"}})
			})
			ui.DynamicOn(mode.Get, func(value string) {
				switch value {
				case "cron":
					automationField(200, func() { resourceText("automation-cron", "Cron expression (five fields)", &d.Cron) })
					automationField(150, func() { resourceText("automation-timezone", "Timezone", &d.Timezone) })
				case "interval":
					automationField(230, func() { resourceText("automation-interval", "Interval in seconds (minimum 60)", &s.Interval) })
				}
			})
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		ui.Show(func() bool { return mode.Get() == "cron" }, func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Example: 0 9 * * 1-5 runs at 09:00 on weekdays.")).Style(style.TextColor(a.palette.Muted))
		})
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
			designsystem.Checkbox(&d.Once, tr("Run once")).Key("automation-once")
			designsystem.Checkbox(&d.Enabled, tr("Enabled")).Key("automation-enabled")
		})
	})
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
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(style.TextColor(a.palette.Muted))
		selected = a.resourceSelect(key, label, value, options)
	})
	return selected
}

func (a *App) automationsView() { a.automationPage() }

func (a *App) automationFormActions() {
	s := &a.automationUI
	d := &s.Draft
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Cancel")).Disabled(s.busy).OnClick(func() { s.showEditor(false) })
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		primaryButton(tr("Save")).Key("automation-save").Disabled(s.busy).OnClick(func() {
			if d.Mode == "interval" {
				n, err := strconv.ParseInt(s.Interval, 10, 64)
				if err != nil {
					s.Error = fmt.Sprint(err)
					s.refreshAction()
					return
				}
				d.IntervalSeconds = n
			}
			a.automationAction(contracts.Command{Kind: "automation.save", Automation: d}, func() { s.showEditor(false) })
		})
	})
}
