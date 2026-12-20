package resources

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"gcode/internal/contracts"
)

func globalResourceID(relative string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(relative)))
	return hex.EncodeToString(digest[:16])
}

func globalAgents(root string) ([]Markdown, []string) {
	if root == "" {
		return nil, nil
	}
	return MarkdownDir(filepath.Join(root, "agents"), false)
}

func globalAgentItems(entries []Markdown) []contracts.GlobalResource {
	items := make([]contracts.GlobalResource, 0, len(entries))
	for _, m := range entries {
		items = append(items, contracts.GlobalResource{ID: globalResourceID(filepath.Base(m.Path)), Name: m.Name, Description: m.Description, Path: m.Path})
	}
	return items
}

func agentProfiles(projectDir string, settings Settings, globals []Markdown) ([]contracts.SubagentProfile, []string) {
	var profiles []contracts.SubagentProfile
	var warnings []string
	add := func(files []Markdown, source contracts.SubagentProfileSource) {
		for _, file := range files {
			if source == contracts.SubagentProfileSourceGlobal && settings.DisabledGlobalAgents[globalResourceID(filepath.Base(file.Path))] {
				continue
			}
			profile := AgentProfile(file, source)
			if profile.ModelError != "" {
				warnings = append(warnings, file.Name+": "+profile.ModelError)
			}
			profiles = contracts.MergeSubagentProfiles(profiles, []contracts.SubagentProfile{profile})
		}
	}
	if !settings.GlobalAgentsDisabled {
		add(globals, contracts.SubagentProfileSourceGlobal)
	}
	if projectDir != "" {
		files, issues := MarkdownDir(filepath.Join(projectDir, "agents"), false)
		warnings = append(warnings, issues...)
		add(files, contracts.SubagentProfileSourceProject)
	}
	return profiles, warnings
}

func AgentProfile(c Markdown, source contracts.SubagentProfileSource) contracts.SubagentProfile {
	profile := contracts.SubagentProfile{
		ID: c.Name, Name: c.Name, Description: c.Description, Prompt: c.Body, Source: source, SourcePath: c.Path,
		Tools:           frontmatterNames(c.Fields["tools"]),
		DisallowedTools: frontmatterNames(c.Fields["disallowedTools"]),
	}
	profile.SkipProjectInstructions, _ = c.Fields["skipProjectInstructions"].(bool)
	var issues []string
	field := func(key string, normalize func(string) (string, error)) string {
		value, ok := c.Fields[key]
		if !ok || value == nil {
			return ""
		}
		text, ok := value.(string)
		if !ok {
			issues = append(issues, key+": declaration must be text")
			return ""
		}
		if strings.TrimSpace(text) == "" {
			return ""
		}
		normalized, err := normalize(text)
		if err != nil {
			issues = append(issues, key+": "+err.Error())
			return ""
		}
		return normalized
	}
	selection := contracts.ModelSelection{
		ModelID:   field("model", contracts.NormalizeSubagentModelName),
		Reasoning: field("effort", contracts.NormalizeSubagentEffort),
	}
	profile.ModelError = strings.Join(issues, "; ")
	if selection.ModelID != "" || selection.Reasoning != "" {
		chosen := selection
		profile.FileModel = &selection
		profile.Model = &chosen
		profile.ModelSource = contracts.SubagentModelSourceFile
	}
	return profile
}

func frontmatterNames(value any) []string {
	var result []string
	switch list := value.(type) {
	case string:
		result = strings.FieldsFunc(list, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	case []any:
		for _, entry := range list {
			if name, ok := entry.(string); ok && strings.TrimSpace(name) != "" {
				result = append(result, strings.TrimSpace(name))
			}
		}
	}
	return slices.Compact(result)
}

func mergeAgentProfiles(files, profiles []contracts.SubagentProfile) []contracts.SubagentProfile {
	all := contracts.DefaultSubagentProfiles()
	for _, p := range files {
		all = contracts.MergeSubagentProfiles(all, []contracts.SubagentProfile{p})
	}
	settings := contracts.CloneSubagentProfiles(profiles)
	settings = slices.DeleteFunc(settings, func(profile contracts.SubagentProfile) bool {
		return contracts.IsFileSubagentProfile(profile) && !slices.ContainsFunc(all, func(discovered contracts.SubagentProfile) bool {
			return discovered.ID == profile.ID && discovered.Source == profile.Source
		})
	})
	for i := range settings {
		settings[i].Source = contracts.SubagentProfileSourceSettings
		if settings[i].Model != nil || settings[i].ModelSet {
			settings[i].ModelSource = contracts.SubagentModelSourceSettings
		}
	}
	return contracts.MergeSubagentProfiles(all, settings)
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

func ProjectAgents(files, overrides []contracts.SubagentProfile, models []contracts.Model) []contracts.SubagentProfile {
	profiles := fileSubagentDefinitions(files)
	if len(profiles) == 0 {
		return nil
	}
	fileIDs := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		fileIDs[profile.ID] = true
	}
	settings := contracts.CloneSubagentProfiles(overrides)
	for i := range settings {
		settings[i].Source = contracts.SubagentProfileSourceSettings
		if settings[i].Model != nil || settings[i].ModelSet {
			settings[i].ModelSource = contracts.SubagentModelSourceSettings
		}
	}
	merged := contracts.MergeSubagentProfiles(profiles, settings)
	merged = slices.DeleteFunc(merged, func(profile contracts.SubagentProfile) bool { return !fileIDs[profile.ID] })
	for i := range merged {
		merged[i].ModelStatus = fileModelStatus(merged[i], models)
		// Prompt bodies and execution policy stay on the host.
		merged[i].Prompt = ""
		merged[i].Tools = nil
		merged[i].DisallowedTools = nil
		merged[i].Skills = nil
		merged[i].SkipProjectInstructions = false
	}
	return merged
}

func fileModelStatus(profile contracts.SubagentProfile, models []contracts.Model) contracts.SubagentModelStatus {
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
	if slices.ContainsFunc(models, func(model contracts.Model) bool { return model.ID == selection.ModelID }) {
		return contracts.SubagentModelStatusResolved
	}
	return contracts.SubagentModelStatusMissing
}
