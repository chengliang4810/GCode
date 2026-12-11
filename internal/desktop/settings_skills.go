package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type skillPreviewState struct {
	requestID, path, name, description, err string
	reviewed                                bool
}

func (a *App) editSkill(skill *contracts.UserSkill) {
	s := &a.capabilityUI
	s.skillOpen, s.skillDetailsOpen, s.skillImportOpen = true, false, false
	s.skillImport = ""
	s.skill = contracts.UserSkill{ID: "skill-" + rand.Text(), Enabled: true, Content: "---\nname: my-skill\ndescription: Describe when to use this skill.\n---\n\n# Instructions\n"}
	if skill != nil {
		s.skill = *skill
		s.skill.Files = slices.Clone(skill.Files)
	}
}

func (a *App) showSkillDetails(skill contracts.UserSkill) {
	s := &a.capabilityUI
	s.skill = skill
	s.skill.Files = slices.Clone(skill.Files)
	s.skillDetailsOpen, s.skillOpen, s.skillImportOpen = true, false, false
}

func (a *App) importSkill() {
	s := &a.capabilityUI
	s.skill = contracts.UserSkill{ID: "skill-" + rand.Text(), Enabled: true}
	s.skillImport = ""
	s.skillPreview = skillPreviewState{}
	s.skillImportOpen, s.skillDetailsOpen, s.skillOpen = true, false, false
}

func (a *App) skillSettings() {
	c := ui.Current()
	s := &a.capabilityUI
	search := a.capabilityQuery("Skills")
	ui.Row().Key("skill-toolbar").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextInput(c.Key("resource-search-Skills"), search).Grow(1).Label(tr("Search Skills")).Placeholder(tr("Search"))
		textButton(tr("Refresh")).OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.refresh"}) })
		textButton(tr("Import skill")).OnClick(a.importSkill)
		primaryButton(tr("Add skill")).OnClick(func() { a.editSkill(nil) })
	})
	query := strings.ToLower(strings.TrimSpace(*search))
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if query == "" || slices.ContainsFunc(a.state.UserResources.Skills, func(skill contracts.UserSkill) bool {
		return matchesResource(query, skill.Name, skill.Description)
	}) {
		ui.Text(tr("GCode skills")).Key("managed-skills-heading").Style(style.FontWeight(500)).Role(ui.RoleHeading)
	}
	found := 0
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, skill := range a.state.UserResources.Skills {
		if !matchesResource(query, skill.Name, skill.Description) {
			continue
		}
		found++
		designsystem.ResourceListRow(c.Key("skill-"+skill.ID), a.palette.Border).Children(func() {
			designsystem.RowButton(c.Key("details")).Grow(1).MinWidth(0).Label(tr("Skill details") + " " + skill.Name).Children(func() {
				ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
					ui.Text(skill.Name).Style(style.FontWeight(500))
					if skill.Description != "" {
						// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						ui.Text(skill.Description).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
					}
				})
			}).OnClick(func() { a.showSkillDetails(skill) })
			enabled := skill.Enabled
			// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
			a.controlSwitch(&enabled, tr("Enable")+" "+skill.Name, false, func(enabled bool) {
				a.dispatch(contracts.Command{Kind: "resource.skill.toggle", ID: skill.ID, Enabled: enabled})
			})
			textButton(tr("Remove")).Label(tr("Remove") + " " + skill.Name).OnClick(func() {
				a.confirmSettingsRemoval("skill", skill.ID, skill.Name)
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if found == 0 && query == "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No GCode skills")).Style(style.TextColor(a.palette.Muted))
	}
	found += a.pluginComponentSettings("skills", query)
	found += a.globalResourceSettings(query, a.state.UserResources.GlobalSkills, globalSkillLabels)
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if found == 0 && query != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No skills")).Style(style.TextColor(a.palette.Muted))
	}
	a.skillDetailsDialog()
	a.settingsDialog("skill-import", tr("Import skill"), &s.skillImportOpen, 600, func() {
		ui.Column().Key("skill-import-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			label := tr("Import directory")
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			designsystem.TextInput(c.Key("skill-import"), &s.skillImport).FillWidth().Label(label).
				OnChange(a.skillImportPathChanged).OnSubmit(a.previewSkillDirectory)
		})
		remote := a.state.Runtime != nil && a.state.Runtime.Remote
		ui.Row().Key("skill-import-actions").Style(style.Width(style.Fill), style.Justify(style.Center), style.Gap(8)).Children(func() {
			if !remote {
				textButton(tr("Browse…")).OnClick(a.browseSkillDirectory)
			}
			textButton(tr("Preview")).Disabled(strings.TrimSpace(s.skillImport) == "" ||
				s.skillPreview.requestID != "").OnClick(a.previewSkillDirectory)
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if remote {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("The import directory is on the remote host.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		resourceText("skill-import-name", "Skill name", &s.skill.Name)
		ui.Column().Key("skill-import-description-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			label := tr("Description")
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			designsystem.TextArea(c.Key("skill-import-description"), &s.skill.Description).FillWidth().Height(100).Label(label)
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.skillPreview.requestID != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Reading %s", "SKILL.md")).Style(style.TextColor(a.palette.Muted))
		} else if s.skillPreview.err != "" {
			ui.Text(s.skillPreview.err).Style(style.Width(style.Fill))
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).OnClick(func() { s.skillImportOpen = false })
			primaryButton(tr("Import")).Disabled(strings.TrimSpace(s.skillImport) == "" ||
				s.skillPreview.requestID != "" || s.skillPreview.err != "").OnClick(func() {
				value := s.skill
				s.skillImportOpen = false
				a.dispatch(contracts.Command{Kind: "resource.skill.import", Resource: &contracts.ResourceInput{
					Skill: &value, ImportPath: strings.TrimSpace(s.skillImport), MetadataReviewed: s.skillPreview.reviewed,
				}})
			})
		})
	})
	title := tr("Add skill")
	for _, saved := range a.state.UserResources.Skills {
		if saved.ID == s.skill.ID {
			title = tr("Edit skill")
			break
		}
	}
	a.settingsDialog("skill-editor", title, &s.skillOpen, 680, func() {
		resourceText("skill-name", "Skill name", &s.skill.Name)
		resourceText("skill-description", "Description", &s.skill.Description)
		designsystem.TextArea(c.Key("skill-content"), &s.skill.Content).FillWidth().Height(260).Label("SKILL.md").Placeholder("SKILL.md")
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, file := range s.skill.Files {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(file).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).OnClick(func() { s.skillOpen = false })
			primaryButton(tr("Save")).OnClick(func() {
				value := s.skill
				s.skillOpen = false
				a.dispatch(contracts.Command{Kind: "resource.skill.save", Resource: &contracts.ResourceInput{Skill: &value}})
			})
		})
	})
}

func (a *App) skillDetailsDialog() {
	s := &a.capabilityUI
	if !s.skillDetailsOpen {
		return
	}
	for _, current := range a.state.UserResources.Skills {
		if current.ID == s.skill.ID {
			s.skill = current
			s.skill.Files = slices.Clone(current.Files)
			break
		}
	}
	a.settingsDialog("skill-details", s.skill.Name, &s.skillDetailsOpen, 600, func() {
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.skill.Description != "" {
			ui.Text(s.skill.Description)
		}
		status := "Disabled"
		if s.skill.Enabled {
			status = "Enabled"
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Status")).Style(style.TextColor(a.palette.Muted))
			ui.Text(tr(status))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if s.skill.Path != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(s.skill.Path).Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		} else {
			ui.Text("SKILL.md").Style(style.FontWeight(500))
		}
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, file := range s.skill.Files {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(file).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Close")).OnClick(func() { s.skillDetailsOpen = false })
			textButton(tr("Edit skill")).OnClick(func() {
				value := s.skill
				a.editSkill(&value)
			})
		})
	})
}

func (a *App) browseSkillDirectory() {
	window := a.win
	if window == nil {
		return
	}
	skillID := a.capabilityUI.skill.ID
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: window, Directory: true})
		window.Update(func() {
			if a.closed || !a.capabilityUI.skillImportOpen || a.capabilityUI.skill.ID != skillID {
				return
			}
			if err != nil {
				a.errorText = err.Error()
			} else if len(paths) > 0 {
				a.selectSkillImportDirectory(paths[0])
			}
		})
	}()
}

func (a *App) selectSkillImportDirectory(path string) {
	a.capabilityUI.skillImport = path
	a.skillImportPathChanged()
	a.previewSkillDirectory()
}

func (a *App) skillImportPathChanged() {
	s := &a.capabilityUI
	p := s.skillPreview
	if p.path == strings.TrimSpace(s.skillImport) {
		return
	}
	if p.reviewed && s.skill.Name == p.name {
		s.skill.Name = ""
	}
	if p.reviewed && s.skill.Description == p.description {
		s.skill.Description = ""
	}
	s.skillPreview = skillPreviewState{}
}

func (a *App) previewSkillDirectory() {
	a.skillImportPathChanged()
	s := &a.capabilityUI
	path := strings.TrimSpace(s.skillImport)
	if !s.skillImportOpen || path == "" || s.skillPreview.requestID != "" {
		return
	}
	p := &s.skillPreview
	p.requestID, p.path, p.err = rand.Text(), path, ""
	a.dispatch(contracts.Command{
		Kind: "resource.skill.preview", ID: p.requestID, Resource: &contracts.ResourceInput{ImportPath: path},
	})
}

func (a *App) applySkillImportPreview(preview *contracts.SkillImportPreview) {
	s := &a.capabilityUI
	p := &s.skillPreview
	if !s.skillImportOpen || preview == nil || p.requestID != preview.RequestID ||
		p.path != strings.TrimSpace(s.skillImport) {
		return
	}
	if s.skill.Name == "" || p.reviewed && s.skill.Name == p.name {
		s.skill.Name = preview.Name
	}
	if s.skill.Description == "" && !p.reviewed || p.reviewed && s.skill.Description == p.description {
		s.skill.Description = preview.Description
	}
	p.requestID, p.reviewed = "", true
	p.name, p.description = preview.Name, preview.Description
}
