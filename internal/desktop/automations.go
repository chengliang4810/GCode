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
	Draft       contracts.Automation
	Interval    string
	Open, Busy  bool
	Error       string
	DeleteID    string
	SelectedID  string
	Filter      string
	HistoryID   string
	HistoryPage int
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
	s.Open, s.Error = true, ""
}

func (a *App) automationAction(command contracts.Command, after func()) {
	s := &a.automationUI
	if s.Busy {
		return
	}
	s.Busy, s.Error = true, ""
	command = command.Clone()
	scope, generation := a.captureSessionScope()
	a.backgroundTask(func() func() {
		err := a.service.Execute(a.ctx, command)
		snapshot, snapshotErr := a.service.Snapshot(a.ctx, scope...)
		return func() {
			s.Busy = false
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
			// TODO(mygo 1.0): buttonWithIcon no longer takes a context: give the key to the element it makes with .Key
			buttonWithIcon(tr("New automation"), "plus", designsystem.ButtonPrimary).Disabled(s.Busy).OnClick(func() { a.editAutomation(nil) })
		})
		ui.Box().Style(style.Width(style.Fill), style.Height(1), style.Background(style.Palette.Border))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.Error != "" && !s.Open {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.Error).Style(style.Margin(12, 20), style.TextColor(a.palette.Readable(a.palette.Danger)))
		}
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		width, _ := c.Size()
		narrow := width < 800
		var body ui.Element
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if narrow {
			body = ui.Column().Key("automation-body").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		} else {
			body = ui.Row().Key("automation-body").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0))
		}
		// TODO(mygo 1.0): .AlignItems is an attribute now: put s.Align(…) in the element's Style, given a signal or a function of the state
		body.AlignItems(style.Stretch).Children(func() {
			list := ui.Column().Key("automation-list").Style(style.Gap(12), style.Padding(16), style.MinHeight(0))
			if narrow {
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				list.FillWidth().Height(190)
			} else {
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				list.Width(280).FillHeight().Shrink(0)
			}
			list.Children(func() {
				ui.Row().Style(style.Width(style.Fill), style.Gap(4), style.Wrap(true)).Children(func() {
					for _, option := range []struct{ value, label string }{{"", "All"}, {"active", "Active"}, {"paused", "Paused"}} {
						label, active := tr(option.label), s.Filter == option.value
						variant := designsystem.ButtonPlain
						if active {
							variant = designsystem.ButtonSecondary
						}
						// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
						designsystem.Button(c.Key("automation-filter-"+option.value), label, variant).Checked(active).
							Children(func() { ui.Text(label).Style(style.SingleLine(true)) }).OnClick(func() { s.Filter = option.value })
					}
				})
				ui.ScrollView().Key("automation-task-list").Style(style.Grow(1), style.Width(style.Fill), style.Gap(8)).Children(func() {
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
						controlTileButton(selected != nil && selected.ID == job.ID).Style(style.Width(style.Fill)).Label(job.Name).OnClick(func() { s.SelectedID = job.ID }).Children(func() {
							ui.Column().Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
								ui.Text(job.Name).Style(style.FontWeight(style.Bold), style.SingleLine(true))
								ui.Row().Style(style.Gap(8)).Children(func() { automationSummaryTexts(a.automationSummary(job)...) })
							})
						})
					}
					if len(jobs) == 0 {
						label := "No automations"
						switch s.Filter {
						case "active":
							label = "No active automations"
						case "paused":
							label = "No paused automations"
						}
						ui.Text(tr(label)).Style(style.TextColor(style.Palette.TextMuted))
					}
				})
			})
			divider := ui.Box().Style(style.Background(style.Palette.Border), style.NoShrink(true))
			if narrow {
				// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
				divider.FillWidth().Height(1)
			} else {
				// TODO(mygo 1.0): .FillHeight is an attribute now: put s.Height(s.Fill) in the element's Style, given a signal or a function of the state
				// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
				divider.Width(1).FillHeight()
			}
			ui.ScrollView().Key("automation-detail").Style(style.Grow(1), style.MinWidth(0), style.Padding(24), style.Gap(20), style.Justify(style.Start)).Children(func() {
				if selected == nil {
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
						buttonWithIcon(tr("Run now"), "action-play", designsystem.ButtonPlain).Disabled(s.Busy).OnClick(func() { a.automationAction(contracts.Command{Kind: "automation.run", ID: job.ID}, nil) })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Edit")).Disabled(s.Busy).OnClick(func() { a.editAutomation(&job) })
						label := "Resume"
						if job.Enabled {
							label = "Pause"
						}
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr(label)).Disabled(s.Busy).OnClick(func() {
							a.automationAction(contracts.Command{Kind: "automation.toggle", ID: job.ID, Enabled: !job.Enabled}, nil)
						})
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Delete")).Disabled(s.Busy).OnClick(func() { s.DeleteID = job.ID })
					})
					// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					if s.DeleteID == job.ID {
						ui.Text(tr("Delete this automation and its run history? Conversations are kept."))
						ui.Row().Key("automation-delete-confirm-"+job.ID).Style(style.Gap(8)).
							OnShortcut(0, ui.KeyEscape, func() { s.DeleteID = "" }).Children(func() {
							textButton(tr("Cancel")).AutoFocus().OnClick(func() { s.DeleteID = "" })
							textButton(tr("Confirm delete")).Disabled(s.Busy).OnClick(func() {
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
						textButton(tr("Newer runs")).Disabled(s.HistoryPage == 0).OnClick(func() { s.HistoryPage-- })
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						textButton(tr("Older runs")).Disabled(!older).OnClick(func() { s.HistoryPage++ })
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
	title := "New automation"
	if s.Draft.ID != "" {
		title = "Edit automation"
	}
	a.settingsEditorDialog("automation-editor-dialog", title, &s.Open, s.Busy, 800, s.Error, func() { a.automationForm() }, func() { a.automationFormActions() })
}

// automationSummary returns the schedule reading in parts so the caller renders
// one text per part and the row gap divides them.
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
	c := ui.Current()
	s := &a.automationUI
	d := &s.Draft
	resourceText("automation-name", "Automation name", &d.Name)
	ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("Prompt")).Style(style.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextArea(c.Key("automation-prompt"), &d.Prompt).Height(140).FillWidth().Label(tr("Automation prompt"))
	})
	projects := []settingOption{{"", "No project"}}
	for _, p := range a.state.Projects {
		projects = append(projects, settingOption{p.ID, p.Name})
	}
	models := []settingOption{}
	for _, m := range a.state.Models {
		models = append(models, settingOption{m.ID, m.Label})
	}
	levels := []settingOption{{"", "Default"}}
	for _, m := range a.state.Models {
		if m.ID == d.ModelID {
			for _, level := range m.ReasoningLevels {
				levels = append(levels, settingOption{level, level})
			}
		}
	}
	ui.Row().Key("automation-context-fields").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
		automationField(160, func() { a.automationSelect("automation-project", "Project", &d.ProjectID, projects) })
		automationField(220, func() { a.automationSelect("automation-model", "Model", &d.ModelID, models) })
		automationField(150, func() { a.automationSelect("automation-reasoning", "Reasoning effort", &d.ReasoningLevel, levels) })
	})
	targets := []settingOption{{"", "Create a session"}}
	for _, session := range a.state.Sessions {
		if !session.Archived && session.SubagentType == "" {
			targets = append(targets, settingOption{session.ID, session.Title})
		}
	}
	automationSection("Session behavior", func() {
		a.automationSelect("automation-target", "Bind existing session", &d.TargetSessionID, targets)
		designsystem.Checkbox(c.Key("automation-continuous"), &d.Continuous, tr("Continue the same session"))
	})
	automationSection("Trigger settings", func() {
		ui.Row().Key("automation-trigger-fields").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
			automationField(150, func() {
				a.automationSelect("automation-mode", "Schedule", &d.Mode, []settingOption{{"cron", "Cron"}, {"interval", "After completion"}, {"manual", "Manual"}})
			})
			switch d.Mode {
			case "cron":
				automationField(200, func() { resourceText("automation-cron", "Cron expression (five fields)", &d.Cron) })
				automationField(150, func() { resourceText("automation-timezone", "Timezone", &d.Timezone) })
			case "interval":
				automationField(230, func() { resourceText("automation-interval", "Interval in seconds (minimum 60)", &s.Interval) })
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if d.Mode == "cron" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Example: 0 9 * * 1-5 runs at 09:00 on weekdays.")).Style(style.TextColor(a.palette.Muted))
		}
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
			designsystem.Checkbox(c.Key("automation-once"), &d.Once, tr("Run once"))
			designsystem.Checkbox(c.Key("automation-enabled"), &d.Enabled, tr("Enabled"))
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

func (a *App) automationSelect(key, label string, value *string, options []settingOption) {
	ui.Column().Key(key+"-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr(label)).Style(style.TextColor(a.palette.Muted))
		a.resourceSelect(key, label, value, options)
	})
}

func (a *App) automationsView() { a.automationPage() }

func (a *App) automationFormActions() {
	s := &a.automationUI
	d := &s.Draft
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Cancel")).Disabled(s.Busy).OnClick(func() { s.Open = false })
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		primaryButton(tr("Save")).Disabled(s.Busy).OnClick(func() {
			if d.Mode == "interval" {
				n, err := strconv.ParseInt(s.Interval, 10, 64)
				if err != nil {
					s.Error = fmt.Sprint(err)
					return
				}
				d.IntervalSeconds = n
			}
			a.automationAction(contracts.Command{Kind: "automation.save", Automation: d}, func() { s.Open = false })
		})
	})
}
