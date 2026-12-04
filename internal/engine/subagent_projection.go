package engine

import (
	"path/filepath"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/plugins"
)

// fileSubagentProjectionLocked derives the settings-facing catalog from the
// cached file definitions. It is intentionally cheap: settings snapshots are
// emitted for every live event, so discovery belongs to an explicit resource
// refresh command instead of this path.
func (e *Engine) fileSubagentProjectionLocked() []contracts.SubagentProfile {
	base := fileSubagentDefinitions(e.state.UserResources.FileAgents)
	return e.mergeFileSubagentSettingsLocked(base)
}

func (e *Engine) refreshFileSubagentsLocked(cwd string) {
	if e.storage == nil {
		return
	}
	base := e.discoverFileSubagentDefinitionsLocked(cwd)
	e.fileAgentsCWD = cwd
	e.state.UserResources.FileAgents = e.mergeFileSubagentSettingsLocked(base)
}

func (e *Engine) resourceProjectionCWDLocked(command contracts.Command) string {
	if command.SessionID != "" {
		for _, session := range e.state.Sessions {
			if session.ID == command.SessionID {
				if session.CWD != "" {
					return session.CWD
				}
				break
			}
		}
	}
	if command.ProjectID != "" {
		for _, project := range e.state.Projects {
			if project.ID == command.ProjectID {
				return project.Path
			}
		}
	}
	if command.Kind == "resource.fileAgents.list" {
		return ""
	}
	return e.fileAgentsCWD
}

func (e *Engine) discoverFileSubagentDefinitionsLocked(cwd string) []contracts.SubagentProfile {
	var discovered []contracts.SubagentProfile
	if e.plugins != nil {
		if bundles, err := e.plugins.Bundles(); err == nil {
			for _, bundle := range bundles {
				bundle = bundle.Clone().FilterComponents()
				for _, component := range bundle.Agents {
					profile := markdownAgentProfile(component, contracts.SubagentProfileSourcePlugin)
					if bundle.Installation != nil {
						profile.PluginComponentID = bundle.MarkdownComponentID("agents", component)
					}
					discovered = append(discovered, profile)
				}
			}
		}
	}

	if !e.resources.GlobalAgentsDisabled {
		_, _ = walkGlobalMarkdownResources(globalAgentsDirectory(e.storage.ConfigDirectory()), "agents", e.resources.DisabledGlobalAgents,
			func(_ string, component plugins.MarkdownComponent) {
				discovered = append(discovered, markdownAgentProfile(component, contracts.SubagentProfileSourceGlobal))
			})
	}
	if cwd != "" {
		for _, source := range []struct{ root, kind string }{
			{root: ".claude", kind: "agents"},
			{root: ".agents", kind: "agents"},
		} {
			directory := filepath.Join(cwd, source.root, source.kind)
			_ = walkMarkdownResources(directory, source.kind, true, nil,
				func(_ string, component plugins.MarkdownComponent) {
					discovered = append(discovered, markdownAgentProfile(component, contracts.SubagentProfileSourceProject))
				}, new([]string))
		}
	}

	profiles := make([]contracts.SubagentProfile, 0, len(discovered))
	for _, profile := range discovered {
		profiles = contracts.MergeSubagentProfiles(profiles, []contracts.SubagentProfile{profile})
	}
	return profiles
}

func fileSubagentDefinitions(profiles []contracts.SubagentProfile) []contracts.SubagentProfile {
	result := contracts.CloneSubagentProfiles(profiles)
	for i := range result {
		result[i].Model = result[i].FileModel
		result[i].ModelSet = false
		if result[i].FileModel != nil {
			result[i].ModelSource = contracts.SubagentModelSourceFile
		} else {
			result[i].ModelSource = ""
		}
	}
	return result
}

func (e *Engine) mergeFileSubagentSettingsLocked(profiles []contracts.SubagentProfile) []contracts.SubagentProfile {
	if len(profiles) == 0 {
		return nil
	}
	fileIDs := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		fileIDs[profile.ID] = true
	}
	settings := contracts.CloneSubagentProfiles(e.state.Settings.Subagents)
	for i := range settings {
		settings[i].Source = contracts.SubagentProfileSourceSettings
		if settings[i].Model != nil || settings[i].ModelSet {
			settings[i].ModelSource = contracts.SubagentModelSourceSettings
		}
	}
	merged := contracts.MergeSubagentProfiles(profiles, settings)
	merged = slices.DeleteFunc(merged, func(profile contracts.SubagentProfile) bool { return !fileIDs[profile.ID] })
	for i := range merged {
		merged[i].ModelStatus = e.fileSubagentModelStatusLocked(merged[i])
		// Settings receives a metadata projection only. Prompts and tool/skill
		// policy remain in the Markdown file and are loaded by the runtime when
		// a session starts; they must not cross the snapshot boundary.
		merged[i].Prompt = ""
		merged[i].Tools = nil
		merged[i].DisallowedTools = nil
		merged[i].Skills = nil
		merged[i].SkipProjectInstructions = false
	}
	return merged
}

func (e *Engine) fileSubagentModelStatusLocked(profile contracts.SubagentProfile) contracts.SubagentModelStatus {
	if profile.ModelError != "" {
		return contracts.SubagentModelStatusInvalid
	}
	selection := profile.FileModel
	if profile.ModelSource == contracts.SubagentModelSourceSettings {
		selection = profile.Model
	}
	if selection == nil || strings.TrimSpace(selection.ModelID) == "" || strings.EqualFold(selection.ModelID, contracts.SubagentInheritModel) {
		return contracts.SubagentModelStatusInherit
	}
	if contracts.IsVirtualModel(selection.ModelID) {
		if _, ok := contracts.FindVirtualRoute(e.state.VirtualRoutes, selection.ModelID, false); ok {
			return contracts.SubagentModelStatusResolved
		}
		return contracts.SubagentModelStatusMissing
	}
	if profile.ModelSource == contracts.SubagentModelSourceFile {
		if _, ok := contracts.FindVirtualRoute(e.state.VirtualRoutes, selection.ModelID, false); ok {
			return contracts.SubagentModelStatusResolved
		}
		return contracts.SubagentModelStatusMissing
	}
	if slices.ContainsFunc(e.state.Models, func(model contracts.Model) bool { return model.ID == selection.ModelID }) {
		return contracts.SubagentModelStatusResolved
	}
	return contracts.SubagentModelStatusMissing
}
