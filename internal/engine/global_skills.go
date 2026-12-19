package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"gcode/internal/contracts"
	"gcode/internal/resources"
)

func globalResourceID(relative string) string {
	digest := sha256.Sum256([]byte(filepath.ToSlash(relative)))
	return hex.EncodeToString(digest[:16])
}

func discoverGlobalMarkdownResources(dir string) ([]contracts.GlobalResource, error) {
	if dir == "" {
		return nil, nil
	}
	entries, _ := resources.MarkdownDir(dir, false)
	var items []contracts.GlobalResource
	for _, m := range entries {
		items = append(items, contracts.GlobalResource{
			ID: globalResourceID(filepath.Base(m.Path)), Name: m.Name, Description: m.Description, Path: m.Path,
		})
	}
	return items, nil
}

func fileAgentProfiles(root, cwd string, catalog userResourceCatalog) []contracts.SubagentProfile {
	profiles, _ := readAgentProfiles(root, cwd, catalog.Settings)
	return profiles
}

func readAgentProfiles(root, cwd string, settings resources.Settings) ([]contracts.SubagentProfile, []string) {
	var profiles []contracts.SubagentProfile
	var warnings []string
	add := func(dir string, source contracts.SubagentProfileSource) {
		files, issues := resources.MarkdownDir(dir, false)
		warnings = append(warnings, issues...)
		for _, file := range files {
			if source == contracts.SubagentProfileSourceGlobal && settings.DisabledGlobalAgents[globalResourceID(filepath.Base(file.Path))] {
				continue
			}
			profile := markdownAgentProfile(file, source)
			if profile.ModelError != "" {
				warnings = append(warnings, file.Name+": "+profile.ModelError)
			}
			profiles = contracts.MergeSubagentProfiles(profiles, []contracts.SubagentProfile{profile})
		}
	}
	if root != "" && !settings.GlobalAgentsDisabled {
		add(globalAgentsDirectory(root), contracts.SubagentProfileSourceGlobal)
	}
	if cwd != "" {
		add(filepath.Join(cwd, ".gcode", "agents"), contracts.SubagentProfileSourceProject)
	}
	return profiles, warnings
}

func markdownAgentProfile(c resources.Markdown, source contracts.SubagentProfileSource) contracts.SubagentProfile {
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
