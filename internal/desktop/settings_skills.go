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

type skillDialogKind uint8

const (
	skillDialogClosed skillDialogKind = iota
	skillDialogEdit
	skillDialogDetails
	skillDialogImport
)

func (state *capabilitySettingsState) skillDialogSelection() *ui.Signal[skillDialogKind] {
	if state.skillDialog == nil {
		state.skillDialog = ui.NewSignal(skillDialogClosed)
	}
	return state.skillDialog
}

func (state *capabilitySettingsState) refreshSkillImport() {
	if revision := state.skillImportUpdates; revision != nil {
		revision.Set(revision.Peek() + 1)
	}
}

func (a *App) editSkill(skill *contracts.UserSkill) {
	s := &a.capabilityUI
	s.skillImport = ""
	s.skill = contracts.UserSkill{ID: "skill-" + rand.Text(), Enabled: true, Content: "---\nname: my-skill\ndescription: Describe when to use this skill.\n---\n\n# Instructions\n"}
	if skill != nil {
		s.skill = *skill
		s.skill.Files = slices.Clone(skill.Files)
	}
	s.skillDialogSelection().Set(skillDialogEdit)
}

func (a *App) showSkillDetails(skill contracts.UserSkill) {
	s := &a.capabilityUI
	s.skill = skill
	s.skill.Files = slices.Clone(skill.Files)
	s.skillDialogSelection().Set(skillDialogDetails)
}

func (a *App) importSkill() {
	s := &a.capabilityUI
	s.skill = contracts.UserSkill{ID: "skill-" + rand.Text(), Enabled: true}
	s.skillImport = ""
	s.skillPreview = skillPreviewState{}
	s.skillDialogSelection().Set(skillDialogImport)
}

func (a *App) skillSettings() {
	s := &a.capabilityUI
	savedQuery := a.capabilityQuery("Skills")
	search := ui.NewSignal(*savedQuery)
	if s.skillListUpdates == nil {
		s.skillListUpdates = ui.NewSignal(uint64(0))
	}
	ui.Row().Key("skill-toolbar").Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
		input := designsystem.TextInputSignal(search).Placeholder(tr("Search"))
		input.OnChange(func() { *savedQuery = search.Peek() })
		input.Element.Key("resource-search-Skills").Style(style.Grow(1)).Label(tr("Search Skills"))
		textButton(tr("Refresh")).OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.refresh"}) })
		textButton(tr("Import skill")).OnClick(a.importSkill)
		primaryButton(tr("Add skill")).OnClick(func() { a.editSkill(nil) })
	})
	ui.Dynamic(func() {
		s.skillListUpdates.Get()
		query := strings.ToLower(strings.TrimSpace(search.Get()))
		if query == "" || slices.ContainsFunc(a.state.UserResources.Skills, func(skill contracts.UserSkill) bool {
			return matchesResource(query, skill.Name, skill.Description)
		}) {
			ui.Text(tr("GCode skills")).Key("managed-skills-heading").Style(style.FontWeight(500)).Role(ui.RoleHeading)
		}
		found := 0
		for _, skill := range a.state.UserResources.Skills {
			if !matchesResource(query, skill.Name, skill.Description) {
				continue
			}
			found++
			designsystem.ResourceListRow(a.palette.Border).Key("skill-" + skill.ID).Children(func() {
				designsystem.RowButton().Key("details").Style(style.Grow(1), style.MinWidth(0)).Label(tr("Skill details") + " " + skill.Name).Children(func() {
					ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
						ui.Text(skill.Name).Style(style.FontWeight(500))
						if skill.Description != "" {
							ui.Text(skill.Description).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
						}
					})
				}).OnClick(func() { a.showSkillDetails(skill) })
				enabled := skill.Enabled
				a.controlSwitch(&enabled, tr("Enable")+" "+skill.Name, false, func(enabled bool) {
					a.dispatch(contracts.Command{Kind: "resource.skill.toggle", ID: skill.ID, Enabled: enabled})
				})
				textButton(tr("Remove")).Label(tr("Remove") + " " + skill.Name).OnClick(func() {
					a.confirmSettingsRemoval("skill", skill.ID, skill.Name)
				})
			})
		}
		if found == 0 && query == "" {
			ui.Text(tr("No GCode skills")).Style(style.TextColor(a.palette.Muted))
		}
		found += a.pluginComponentSettings("skills", query)
		found += a.globalResourceSettings(query, a.state.UserResources.GlobalSkills, globalSkillLabels)
		if found == 0 && query != "" {
			ui.Text(tr("No skills")).Style(style.TextColor(a.palette.Muted))
		}
	})
	dialog := s.skillDialogSelection()
	ui.DynamicOn(dialog.Get, func(kind skillDialogKind) {
		if kind == skillDialogClosed {
			return
		}
		visible := ui.NewSignal(true)
		ui.Watch(visible.Get, func(open, _ bool) {
			if !open && dialog.Peek() == kind {
				dialog.Set(skillDialogClosed)
			}
		})
		switch kind {
		case skillDialogDetails:
			a.skillDetailsDialog(visible)
		case skillDialogImport:
			a.skillImportDialog(visible)
		case skillDialogEdit:
			a.skillEditDialog(visible)
		}
	})
}

func (a *App) skillImportDialog(visible *ui.Signal[bool]) {
	s := &a.capabilityUI
	if s.skillImportUpdates == nil {
		s.skillImportUpdates = ui.NewSignal(uint64(0))
	}
	path, name, description := ui.NewSignal(s.skillImport), ui.NewSignal(s.skill.Name), ui.NewSignal(s.skill.Description)
	ui.Watch(s.skillImportUpdates.Get, func(_, _ uint64) {
		path.Set(s.skillImport)
		name.Set(s.skill.Name)
		description.Set(s.skill.Description)
	})
	a.drawSettingsDialogSignal("skill-import", "Import skill", visible, 600, false, "", func() {
		ui.Column().Key("skill-import-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			label := tr("Import directory")
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			input := designsystem.TextInputSignal(path).OnChange(func() {
				s.skillImport = path.Peek()
				a.skillImportPathChanged()
			}).OnSubmit(a.previewSkillDirectory)
			input.Element.Key("skill-import").Style(style.Width(style.Fill)).Label(label)
		})
		remote := a.state.Runtime != nil && a.state.Runtime.Remote
		ui.Row().Key("skill-import-actions").Style(style.Width(style.Fill), style.Justify(style.Center), style.Gap(8)).Children(func() {
			if !remote {
				textButton(tr("Browse…")).OnClick(a.browseSkillDirectory)
			}
			textButton(tr("Preview")).Disabled(func() bool {
				s.skillImportUpdates.Get()
				return strings.TrimSpace(path.Get()) == "" || s.skillPreview.requestID != ""
			}).OnClick(a.previewSkillDirectory)
		})
		if remote {
			ui.Text(tr("The import directory is on the remote host.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		ui.Column().Key("skill-import-name-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			label := tr("Skill name")
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			input := designsystem.TextInputSignal(name).OnChange(func() { s.skill.Name = name.Peek() })
			input.Element.Key("skill-import-name").Style(style.Width(style.Fill)).Label(label)
		})
		ui.Column().Key("skill-import-description-field").Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
			label := tr("Description")
			ui.Text(label).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(style.Palette.TextMuted))
			input := designsystem.TextAreaSignal(description).OnChange(func() { s.skill.Description = description.Peek() })
			input.Element.Key("skill-import-description").Style(style.Width(style.Fill), style.Height(100)).Label(label)
		})
		ui.Dynamic(func() {
			s.skillImportUpdates.Get()
			if s.skillPreview.requestID != "" {
				ui.Text(tr("Reading %s", "SKILL.md")).Style(style.TextColor(a.palette.Muted))
			} else if s.skillPreview.err != "" {
				ui.Text(s.skillPreview.err).Style(style.Width(style.Fill))
			}
		})
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).OnClick(func() { visible.Set(false) })
			primaryButton(tr("Import")).Disabled(func() bool {
				s.skillImportUpdates.Get()
				return strings.TrimSpace(path.Get()) == "" || s.skillPreview.requestID != "" || s.skillPreview.err != ""
			}).OnClick(func() {
				value := s.skill
				s.skillDialogSelection().Set(skillDialogClosed)
				a.dispatch(contracts.Command{Kind: "resource.skill.import", Resource: &contracts.ResourceInput{
					Skill: &value, ImportPath: strings.TrimSpace(s.skillImport), MetadataReviewed: s.skillPreview.reviewed,
				}})
			})
		})
	}, nil)
}

func (a *App) skillEditDialog(visible *ui.Signal[bool]) {
	s := &a.capabilityUI
	title := "Add skill"
	for _, saved := range a.state.UserResources.Skills {
		if saved.ID == s.skill.ID {
			title = "Edit skill"
			break
		}
	}
	a.drawSettingsDialogSignal("skill-editor", title, visible, 680, false, "", func() {
		resourceText("skill-name", "Skill name", &s.skill.Name)
		resourceText("skill-description", "Description", &s.skill.Description)
		input := designsystem.TextArea(&s.skill.Content).Placeholder("SKILL.md")
		input.Element.Key("skill-content").Style(style.Width(style.Fill), style.Height(260)).Label("SKILL.md")
		for _, file := range s.skill.Files {
			ui.Text(file).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Cancel")).OnClick(func() { visible.Set(false) })
			primaryButton(tr("Save")).OnClick(func() {
				value := s.skill
				s.skillDialogSelection().Set(skillDialogClosed)
				a.dispatch(contracts.Command{Kind: "resource.skill.save", Resource: &contracts.ResourceInput{Skill: &value}})
			})
		})
	}, nil)
}

func (a *App) skillDetailsDialog(visible *ui.Signal[bool]) {
	s := &a.capabilityUI
	for _, current := range a.state.UserResources.Skills {
		if current.ID == s.skill.ID {
			s.skill = current
			s.skill.Files = slices.Clone(current.Files)
			break
		}
	}
	a.drawSettingsDialogContent("skill-details", func() string { return s.skill.Name }, visible, 600, func() bool { return false }, func() string { return "" }, func() {
		if s.skill.Description != "" {
			ui.Text(s.skill.Description)
		}
		status := "Disabled"
		if s.skill.Enabled {
			status = "Enabled"
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(12)).Children(func() {
			ui.Text(tr("Status")).Style(style.TextColor(a.palette.Muted))
			ui.Text(tr(status))
		})
		if s.skill.Path != "" {
			ui.Text(s.skill.Path).Style(style.Width(style.Fill), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		} else {
			ui.Text("SKILL.md").Style(style.FontWeight(500))
		}
		for _, file := range s.skill.Files {
			ui.Text(file).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		}
		ui.Row().Style(style.Width(style.Fill), style.Justify(style.End), style.Gap(8)).Children(func() {
			textButton(tr("Close")).OnClick(func() { visible.Set(false) })
			textButton(tr("Edit skill")).OnClick(func() {
				value := s.skill
				a.editSkill(&value)
			})
		})
	}, nil)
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
			if a.closed || a.capabilityUI.skillDialogSelection().Peek() != skillDialogImport || a.capabilityUI.skill.ID != skillID {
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
	s.refreshSkillImport()
}

func (a *App) previewSkillDirectory() {
	a.skillImportPathChanged()
	s := &a.capabilityUI
	path := strings.TrimSpace(s.skillImport)
	if s.skillDialogSelection().Peek() != skillDialogImport || path == "" || s.skillPreview.requestID != "" {
		return
	}
	p := &s.skillPreview
	p.requestID, p.path, p.err = rand.Text(), path, ""
	s.refreshSkillImport()
	a.dispatch(contracts.Command{
		Kind: "resource.skill.preview", ID: p.requestID, Resource: &contracts.ResourceInput{ImportPath: path},
	})
}

func (a *App) applySkillImportPreview(preview *contracts.SkillImportPreview) {
	s := &a.capabilityUI
	p := &s.skillPreview
	if s.skillDialogSelection().Peek() != skillDialogImport || preview == nil || p.requestID != preview.RequestID ||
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
	s.refreshSkillImport()
}
