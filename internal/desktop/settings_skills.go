package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo"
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

func (a *App) skillSettings(c *ui.Context) {
	s := &a.capabilityUI
	if s.queries == nil {
		s.queries = make(map[string]*string)
	}
	if s.queries["Skills"] == nil {
		s.queries["Skills"] = new(string)
	}
	ui.Row(c.Key("skill-toolbar")).FillWidth().Gap(8).Children(func() {
		designsystem.TextInput(c.Key("resource-search-Skills"), s.queries["Skills"]).Grow(1).Label(tr(c, "Search Skills")).Placeholder(tr(c, "Search"))
		textButton(c, tr(c, "Refresh")).OnClick(func() { a.dispatch(contracts.Command{Kind: "resource.refresh"}) })
		textButton(c, tr(c, "Import skill")).OnClick(a.importSkill)
		primaryButton(c, tr(c, "Add skill")).OnClick(func() { a.editSkill(nil) })
	})
	query := strings.ToLower(strings.TrimSpace(*s.queries["Skills"]))
	if query == "" || slices.ContainsFunc(a.state.UserResources.Skills, func(skill contracts.UserSkill) bool {
		return matchesResource(query, skill.Name, skill.Description)
	}) {
		ui.Text(c.Key("managed-skills-heading"), tr(c, "GCode skills")).FontWeight(500).Role(ui.RoleHeading)
	}
	found := 0
	for _, skill := range a.state.UserResources.Skills {
		if !matchesResource(query, skill.Name, skill.Description) {
			continue
		}
		found++
		designsystem.ResourceListRow(c.Key("skill-"+skill.ID), a.palette.Border).Children(func() {
			designsystem.RowButton(c.Key("details")).Grow(1).MinWidth(0).Label(tr(c, "Skill details") + " " + skill.Name).Children(func() {
				ui.Column(c).Grow(1).Gap(3).Children(func() {
					ui.Text(c, skill.Name).FontWeight(500)
					if skill.Description != "" {
						ui.Text(c, skill.Description).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
					}
				})
			}).OnClick(func() { a.showSkillDetails(skill) })
			enabled := skill.Enabled
			a.controlSwitch(c.Key("enabled"), &enabled, tr(c, "Enable")+" "+skill.Name, false, func(enabled bool) {
				a.dispatch(contracts.Command{Kind: "resource.skill.toggle", ID: skill.ID, Enabled: enabled})
			})
			textButton(c, tr(c, "Remove")).Label(tr(c, "Remove") + " " + skill.Name).OnClick(func() {
				a.confirmSettingsRemoval("skill", skill.ID, skill.Name)
			})
		})
	}
	if found == 0 && query == "" {
		ui.Text(c, tr(c, "No GCode skills")).TextColor(a.palette.Muted)
	}
	found += a.globalSkillSettings(c, query)
	if found == 0 && query != "" {
		ui.Text(c, tr(c, "No skills")).TextColor(a.palette.Muted)
	}
	a.skillDetailsDialog(c)
	a.settingsDialog(c, "skill-import", tr(c, "Import skill"), &s.skillImportOpen, 600, func() {
		ui.Column(c.Key("skill-import-field")).FillWidth().Gap(4).Children(func() {
			label := tr(c, "Import directory")
			ui.Text(c, label).FontSize(design.TextSize(c, design.TextBase)).TextColor(c.Theme().TextMuted)
			designsystem.TextInput(c.Key("skill-import"), &s.skillImport).FillWidth().Label(label).
				OnChange(a.skillImportPathChanged).OnSubmit(a.previewSkillDirectory)
		})
		remote := a.state.Runtime != nil && a.state.Runtime.Remote
		ui.Row(c.Key("skill-import-actions")).FillWidth().Justify(ui.Center).Gap(8).Children(func() {
			if !remote {
				textButton(c, tr(c, "Browse…")).OnClick(a.browseSkillDirectory)
			}
			textButton(c, tr(c, "Preview")).Disabled(strings.TrimSpace(s.skillImport) == "" ||
				s.skillPreview.requestID != "").OnClick(a.previewSkillDirectory)
		})
		if remote {
			ui.Text(c, tr(c, "The import directory is on the remote host.")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		}
		resourceText(c, "skill-import-name", "Skill name", &s.skill.Name)
		ui.Column(c.Key("skill-import-description-field")).FillWidth().Gap(4).Children(func() {
			label := tr(c, "Description")
			ui.Text(c, label).FontSize(design.TextSize(c, design.TextBase)).TextColor(c.Theme().TextMuted)
			designsystem.TextArea(c.Key("skill-import-description"), &s.skill.Description).FillWidth().Height(100).Label(label)
		})
		if s.skillPreview.requestID != "" {
			ui.Text(c, tr(c, "Reading %s", "SKILL.md")).TextColor(a.palette.Muted)
		} else if s.skillPreview.err != "" {
			ui.Text(c, s.skillPreview.err).FillWidth()
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c, tr(c, "Cancel")).OnClick(func() { s.skillImportOpen = false })
			primaryButton(c, tr(c, "Import")).Disabled(strings.TrimSpace(s.skillImport) == "" ||
				s.skillPreview.requestID != "" || s.skillPreview.err != "").OnClick(func() {
				value := s.skill
				s.skillImportOpen = false
				a.dispatch(contracts.Command{Kind: "resource.skill.import", Resource: &contracts.ResourceInput{
					Skill: &value, ImportPath: strings.TrimSpace(s.skillImport), MetadataReviewed: s.skillPreview.reviewed,
				}})
			})
		})
	})
	title := tr(c, "Add skill")
	for _, saved := range a.state.UserResources.Skills {
		if saved.ID == s.skill.ID {
			title = tr(c, "Edit skill")
			break
		}
	}
	a.settingsDialog(c, "skill-editor", title, &s.skillOpen, 680, func() {
		resourceText(c, "skill-name", "Skill name", &s.skill.Name)
		resourceText(c, "skill-description", "Description", &s.skill.Description)
		designsystem.TextArea(c.Key("skill-content"), &s.skill.Content).FillWidth().Height(260).Label("SKILL.md").Placeholder("SKILL.md")
		for _, file := range s.skill.Files {
			ui.Text(c, file).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c, tr(c, "Cancel")).OnClick(func() { s.skillOpen = false })
			primaryButton(c, tr(c, "Save")).OnClick(func() {
				value := s.skill
				s.skillOpen = false
				a.dispatch(contracts.Command{Kind: "resource.skill.save", Resource: &contracts.ResourceInput{Skill: &value}})
			})
		})
	})
}

func (a *App) globalSkillSettings(c *ui.Context, query string) int {
	global := a.state.UserResources.GlobalSkills
	matches := func(skill contracts.GlobalSkill) bool {
		return matchesResource(query, skill.Name, skill.Description, skill.Path)
	}
	if query != "" && !slices.ContainsFunc(global.Items, matches) {
		return 0
	}
	ui.Text(c.Key("global-skills-heading"), tr(c, "Global skills")).FontWeight(500).Role(ui.RoleHeading)
	designsystem.ResourceListRow(c.Key("global-skills-toggle"), a.palette.Border).Children(func() {
		label := tr(c, "Load global skills")
		ui.Text(c, label).Grow(1).MinWidth(0).Wrap()
		enabled := !global.Disabled
		a.controlSwitch(c.Key("global-skills-enabled"), &enabled, label, false, func(enabled bool) {
			a.dispatch(contracts.Command{Kind: "resource.global-skills.toggle", Enabled: enabled})
		})
	})
	found := 0
	for _, skill := range global.Items {
		if !matches(skill) {
			continue
		}
		found++
		designsystem.ResourceListRow(c.Key("global-skill-"+skill.ID), a.palette.Border).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, skill.Name).Wrap().FontWeight(500)
				if skill.Description != "" {
					ui.Text(c, skill.Description).Wrap().TextColor(a.palette.Muted)
				}
				location := ui.Text(c, skill.Path).FillWidth().SingleLine().Ellipsis("…").TextColor(a.palette.Muted)
				ui.TooltipWhenTruncated(location, location, skill.Path)
			})
			enabled := !global.Disabled && !skill.Disabled
			a.controlSwitch(c.Key("global-skill-enabled-"+skill.ID), &enabled, tr(c, "Enable global skill %s", skill.Name), global.Disabled, func(enabled bool) {
				a.dispatch(contracts.Command{Kind: "resource.global-skill.toggle", ID: skill.ID, Enabled: enabled})
			})
		})
	}
	if found == 0 {
		ui.Text(c, tr(c, "No global skills found in ~/.agents/skills")).TextColor(a.palette.Muted).Wrap()
	}
	return found
}

func (a *App) skillDetailsDialog(c *ui.Context) {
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
	a.settingsDialog(c, "skill-details", s.skill.Name, &s.skillDetailsOpen, 600, func() {
		if s.skill.Description != "" {
			ui.Text(c, s.skill.Description)
		}
		status := "Disabled"
		if s.skill.Enabled {
			status = "Enabled"
		}
		ui.Row(c).FillWidth().Gap(12).Children(func() {
			ui.Text(c, tr(c, "Status")).TextColor(a.palette.Muted)
			ui.Text(c, tr(c, status))
		})
		if s.skill.Path != "" {
			ui.Text(c, s.skill.Path).FillWidth().FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		} else {
			ui.Text(c, "SKILL.md").FontWeight(500)
		}
		for _, file := range s.skill.Files {
			ui.Text(c, file).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
		}
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c, tr(c, "Close")).OnClick(func() { s.skillDetailsOpen = false })
			textButton(c, tr(c, "Edit skill")).OnClick(func() {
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
