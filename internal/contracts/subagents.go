package contracts

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
)

// SubagentProfileSource identifies who owns a profile's body. A file-backed
// profile keeps its prompt and tool policy when Settings supplies a model
// override; treating all profiles as one flat map would otherwise erase the
// file definition.
type SubagentProfileSource string

const (
	SubagentProfileSourceBuiltin  SubagentProfileSource = "builtin"
	SubagentProfileSourceSettings SubagentProfileSource = "settings"
	SubagentProfileSourcePlugin   SubagentProfileSource = "plugin"
	SubagentProfileSourceGlobal   SubagentProfileSource = "global"
	SubagentProfileSourceProject  SubagentProfileSource = "project"
)

// SubagentModelSource identifies the layer that supplied a profile's model
// selection. Settings is a manual choice, while file is a declaration from an
// agent Markdown file. The distinction is required for team/template priority.
type SubagentModelSource string

const (
	SubagentModelSourceSettings SubagentModelSource = "settings"
	SubagentModelSourceFile     SubagentModelSource = "file"
)

// SubagentModelStatus describes the file declaration as seen by the current
// host. It is a projection hint for settings and team pickers; runtime route
// resolution still owns the final fallback decision at task admission.
type SubagentModelStatus string

const (
	SubagentModelStatusInherit  SubagentModelStatus = "inherit"
	SubagentModelStatusResolved SubagentModelStatus = "resolved"
	SubagentModelStatusMissing  SubagentModelStatus = "missing"
	SubagentModelStatusInvalid  SubagentModelStatus = "invalid"
)

// SubagentInheritModel is an explicit declaration. A nil Model means that no
// layer selected a model; this value means a higher-priority layer selected
// the invoking conversation model and must not fall through to a file default.
const SubagentInheritModel = "inherit"

// SubagentProfile is a task identity and an optional explicit model selection.
// A nil Model inherits the invoking session's model and reasoning together.
type SubagentProfile struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Prompt      string          `json:"prompt"`
	Model       *ModelSelection `json:"model,omitempty"`
	// ModelSet preserves an explicit Settings choice of "inherit", which is
	// represented by a nil Model for the UI and differs from an omitted choice.
	ModelSet    bool                `json:"modelSet,omitempty"`
	ModelSource SubagentModelSource `json:"modelSource,omitempty"`
	ModelError  string              `json:"modelError,omitempty"`
	// FileModel preserves the declaration owned by the Markdown file after a
	// Settings model overlay has been applied to Model.
	FileModel               *ModelSelection       `json:"fileModel,omitempty"`
	ModelStatus             SubagentModelStatus   `json:"modelStatus,omitempty"`
	Source                  SubagentProfileSource `json:"source,omitempty"`
	SourcePath              string                `json:"sourcePath,omitempty"`
	Disabled                bool                  `json:"disabled"`
	Tools                   []string              `json:"tools,omitempty"`
	DisallowedTools         []string              `json:"disallowedTools,omitempty"`
	Skills                  []string              `json:"skills,omitempty"`
	SkipProjectInstructions bool                  `json:"skipProjectInstructions"`
	PluginComponentID       string                `json:"pluginComponentId,omitempty"`
}

func CloneSubagentProfiles(profiles []SubagentProfile) []SubagentProfile {
	result := slices.Clone(profiles)
	for i := range result {
		result[i].Model = copyPointer(result[i].Model)
		result[i].FileModel = copyPointer(result[i].FileModel)
		result[i].Tools = slices.Clone(result[i].Tools)
		result[i].DisallowedTools = slices.Clone(result[i].DisallowedTools)
		result[i].Skills = slices.Clone(result[i].Skills)
	}
	return result
}

func ValidateSubagentProfiles(profiles []SubagentProfile) error {
	seen := make(map[string]bool, len(profiles))
	for _, profile := range profiles {
		if strings.TrimSpace(profile.ID) == "" || seen[profile.ID] ||
			strings.ContainsAny(profile.ID, "/\\ \t\r\n") {
			return fmt.Errorf("subagent IDs must be nonempty, unique and contain no spaces or slashes")
		}
		seen[profile.ID] = true
		if strings.TrimSpace(profile.Name) == "" || strings.TrimSpace(profile.Description) == "" {
			return fmt.Errorf("subagent %q needs a name and description", profile.ID)
		}
		if profile.Model != nil && strings.TrimSpace(profile.Model.ModelID) == "" &&
			profile.ModelSource != SubagentModelSourceFile {
			return fmt.Errorf("subagent %q needs a configured model or an inherited selection", profile.ID)
		}
		if profile.ModelSet && profile.ModelSource != "" && profile.ModelSource != SubagentModelSourceSettings {
			return fmt.Errorf("subagent %q has a model ownership marker without Settings ownership", profile.ID)
		}
		if IsFileSubagentProfile(profile) && profile.ModelSource == SubagentModelSourceSettings && profile.Model != nil &&
			!IsVirtualModel(profile.Model.ModelID) {
			return fmt.Errorf("file agent %q can only select a virtual route or inherit the conversation model", profile.ID)
		}
		toolSeen := map[string]bool{}
		for _, name := range profile.Tools {
			if strings.TrimSpace(name) == "" || toolSeen[name] {
				return fmt.Errorf("subagent %q tool names must be nonempty and unique", profile.ID)
			}
			toolSeen[name] = true
			if IsReadOnlySubagent(profile.ID) && !slices.Contains([]string{"Read", "ListDirectory", "Glob", "Grep"}, name) {
				return fmt.Errorf("%s only supports Read, ListDirectory, Glob and Grep", profile.ID)
			}
		}
	}
	return nil
}

// NormalizeSubagentModelName validates the model declaration accepted in an
// agent file or team template. Provider/model IDs are deliberately rejected:
// those are a Settings-only concern. Route names may contain spaces, but not
// path or control separators.
func NormalizeSubagentModelName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if strings.EqualFold(value, SubagentInheritModel) {
		return SubagentInheritModel, nil
	}
	if strings.ContainsAny(value, "/\\:") {
		return "", errors.New("file and team model declarations must name a virtual route or inherit")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", errors.New("model declaration contains a control character")
		}
	}
	return value, nil
}

// NormalizeSubagentEffort validates and canonicalizes a declared effort.
func NormalizeSubagentEffort(value string) (string, error) {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "extra high" {
		value = "xhigh"
	}
	if value == "" {
		return "", nil
	}
	switch value {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		return value, nil
	default:
		return "", fmt.Errorf("unsupported subagent effort %q", value)
	}
}

// SubagentModelDeclaration converts a file/template declaration into the
// existing runtime selection shape. A non-nil selection records that effort
// was explicitly declared even when the model name is omitted.
func SubagentModelDeclaration(modelName, effort string) (*ModelSelection, error) {
	modelName, err := NormalizeSubagentModelName(modelName)
	if err != nil {
		return nil, err
	}
	effort, err = NormalizeSubagentEffort(effort)
	if err != nil {
		return nil, err
	}
	if modelName == "" && effort == "" {
		return nil, nil
	}
	return &ModelSelection{ModelID: modelName, Reasoning: effort}, nil
}

// MergeSubagentProfiles applies later catalog entries while preserving the
// ownership boundary between a file body and a Settings model override.
// Built-ins, plugins and file sources replace one another in discovery order;
// Settings overlays a file profile's execution selection only.
func MergeSubagentProfiles(base, overlays []SubagentProfile) []SubagentProfile {
	result := CloneSubagentProfiles(base)
	for _, overlay := range CloneSubagentProfiles(overlays) {
		index := slices.IndexFunc(result, func(candidate SubagentProfile) bool { return candidate.ID == overlay.ID })
		if index < 0 {
			result = append(result, overlay)
			continue
		}
		if overlay.Source == SubagentProfileSourceSettings && IsFileSubagentProfile(result[index]) {
			result[index] = mergeSettingsModelOverride(result[index], overlay)
			continue
		}
		result[index] = overlay
	}
	return result
}

// IsFileSubagentProfile reports whether the profile body belongs to Markdown.
func IsFileSubagentProfile(profile SubagentProfile) bool {
	return profile.Source == SubagentProfileSourcePlugin || profile.Source == SubagentProfileSourceGlobal ||
		profile.Source == SubagentProfileSourceProject || profile.ModelSource == SubagentModelSourceFile ||
		profile.SourcePath != ""
}

func mergeSettingsModelOverride(file, settings SubagentProfile) SubagentProfile {
	merged := file
	if settings.ModelSet && settings.Model == nil {
		merged.Model = copyPointer(settings.Model)
		merged.ModelSet = true
		merged.ModelSource = SubagentModelSourceSettings
	} else if settings.Model != nil && IsVirtualModel(settings.Model.ModelID) {
		merged.Model = copyPointer(settings.Model)
		merged.ModelSet = true
		merged.ModelSource = SubagentModelSourceSettings
	}
	if settings.Disabled {
		merged.Disabled = true
	}
	return merged
}

func EnabledSubagentProfiles(profiles []SubagentProfile) []SubagentProfile {
	result := CloneSubagentProfiles(profiles)
	return slices.DeleteFunc(result, func(profile SubagentProfile) bool { return profile.Disabled })
}

// EffectiveSubagentProfiles combines the built-in catalog with saved overrides
// and custom profiles. Omitting a built-in configuration keeps its definition;
// Disabled is the explicit way to make a built-in unavailable.
func EffectiveSubagentProfiles(configured []SubagentProfile) []SubagentProfile {
	profiles := DefaultSubagentProfiles()
	for _, profile := range CloneSubagentProfiles(configured) {
		// A saved file override only applies when the runtime discovers its body.
		if profile.ID == "claude" || IsFileSubagentProfile(profile) {
			continue
		}
		index := slices.IndexFunc(profiles, func(candidate SubagentProfile) bool { return candidate.ID == profile.ID })
		if index < 0 {
			profiles = append(profiles, profile)
		} else {
			profiles[index] = profile
		}
	}
	return profiles
}

func IsBuiltinSubagent(id string) bool {
	return slices.ContainsFunc(DefaultSubagentProfiles(), func(profile SubagentProfile) bool { return profile.ID == id })
}

func IsReadOnlySubagent(id string) bool { return id == "Explore" || id == "Plan" }

func DefaultSubagentProfiles() []SubagentProfile {
	return []SubagentProfile{
		{
			ID: "general-purpose", Name: "General purpose",
			Description: "Implement, investigate or verify an independent coding task.",
			Prompt:      "Complete the assigned task using the available tools. Read the relevant files, preserve unrelated changes, verify your work and return a concise report with evidence.",
		},
		{
			ID: "Explore", Name: "Explore",
			Description:             "Read-only codebase investigation, file search and evidence collection.",
			Prompt:                  "Investigate the assigned question without changing project files. Return the findings, relevant paths and any limits of the evidence.",
			SkipProjectInstructions: true,
		},
		{
			ID: "Plan", Name: "Plan",
			Description:             "Investigate requirements and design an implementation plan without modifying files.",
			Prompt:                  "Inspect the relevant code and project instructions. Explain an actionable implementation plan, important files, dependencies and checks. This is a read-only planning task; do not execute changes.",
			SkipProjectInstructions: true,
		},
	}
}
