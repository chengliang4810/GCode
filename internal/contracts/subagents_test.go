package contracts

import (
	"reflect"
	"slices"
	"testing"

	"gcode/internal/model"
)

func TestEffectiveSubagentsIncludeBuiltinsAndOwnedOverrides(t *testing.T) {
	for _, test := range []struct {
		name       string
		configured []SubagentProfile
	}{
		{name: "no saved profiles"},
		{name: "custom only", configured: []SubagentProfile{{ID: "review", Name: "Review", Description: "Review changes"}}},
		{name: "disabled builtin", configured: []SubagentProfile{{ID: "Explore", Name: "Research", Description: "Read files", Disabled: true,
			Model: &ModelSelection{ModelID: "p/m", Reasoning: "Max"}, Tools: []string{"Read"}}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			before := CloneSubagentProfiles(test.configured)
			profiles := EffectiveSubagentProfiles(test.configured)
			if len(profiles) < 3 || profiles[0].ID != "general-purpose" || profiles[1].ID != "Explore" || profiles[2].ID != "Plan" {
				t.Fatal("built-in catalog disappeared")
			}
			if !IsBuiltinSubagent(profiles[0].ID) || IsBuiltinSubagent("review") {
				t.Fatal("built-in identity depends on saved configuration")
			}
			for _, configured := range test.configured {
				found := false
				for _, actual := range profiles {
					if actual.ID == configured.ID {
						found = true
						if !reflect.DeepEqual(actual, configured) {
							t.Fatal("saved override or custom profile was replaced")
						}
					}
				}
				if !found {
					t.Fatal("saved profile was omitted")
				}
				if configured.Disabled {
					for _, enabled := range EnabledSubagentProfiles(profiles) {
						if enabled.ID == configured.ID {
							t.Fatal("built-in catalog re-enabled an explicitly disabled profile")
						}
					}
				}
			}
			for i := range profiles {
				if profiles[i].Model != nil {
					profiles[i].Model.ModelID = "changed"
					profiles[i].Tools[0] = "ls"
				}
			}
			if !reflect.DeepEqual(test.configured, before) || DefaultSubagentProfiles()[1].Disabled {
				t.Fatal("effective profiles share mutable configuration or built-in catalog")
			}
		})
	}
}

func TestCustomSubagentUsesItsOwnName(t *testing.T) {
	configured := []SubagentProfile{{ID: "claude", Name: "Custom", Description: "User profile"}}
	profiles := EffectiveSubagentProfiles(configured)
	if len(profiles) != len(DefaultSubagentProfiles())+1 || IsBuiltinSubagent("claude") {
		t.Fatalf("custom ID should not be reserved: %+v", profiles)
	}
}

func TestSubagentSettingsAndModelLevelsAreOwnedSnapshots(t *testing.T) {
	settings := DefaultSettings()
	settings.Subagents[0].Model = &ModelSelection{ModelID: "p/m", Reasoning: "Max"}
	source := Snapshot{
		Settings: settings,
		CustomProviders: []ProviderConfiguration{{Provider: model.Provider{
			ID: "p", Models: []model.Model{{ID: "m", ReasoningLevels: []string{"low", "max"}}},
		}}},
	}
	cloned := CloneSnapshot(source)
	cloned.Settings.Subagents[0].Model.Reasoning = "Low"
	cloned.CustomProviders[0].Provider.Models[0].ReasoningLevels[0] = "none"
	if source.Settings.Subagents[0].Model.Reasoning != "Max" ||
		source.CustomProviders[0].Provider.Models[0].ReasoningLevels[0] != "low" {
		t.Fatal("snapshot shares mutable subagent or model configuration")
	}
	command := UpdateSettings{Settings: &settings}
	frozen := command.Clone()
	frozen.Settings.Subagents[0].Model.ModelID = "other/model"
	if settings.Subagents[0].Model.ModelID != "p/m" {
		t.Fatal("queued settings command shares its profile selection")
	}
}

func TestSubagentProfilesRejectAmbiguousConfiguration(t *testing.T) {
	for _, profiles := range [][]SubagentProfile{
		{{ID: "", Name: "A", Description: "Task"}},
		{{ID: "a/b", Name: "A", Description: "Task"}},
		{{ID: "a", Name: "", Description: "Task"}},
		{{ID: "a", Name: "A"}},
		{{ID: "a", Name: "A", Description: "Task", Model: &ModelSelection{}}},
		{{ID: "a", Name: "A", Description: "Task"}, {ID: "a", Name: "B", Description: "Task"}},
	} {
		settings := Settings{Subagents: profiles}
		if err := (UpdateSettings{Settings: &settings}).Validate(); err == nil {
			t.Fatalf("invalid subagent profiles accepted: %+v", profiles)
		}
	}
}

func TestFileSubagentOverrideScopeAndUniqueness(t *testing.T) {
	global := SubagentProfile{ID: "reviewer", Name: "Reviewer", Description: "Review", Source: SubagentProfileSourceGlobal}
	project := global
	project.Source = SubagentProfileSourceProject
	anySource := global
	anySource.Source = ""
	both := []SubagentProfile{global, project}
	if err := ValidateSubagentProfiles(both); err != nil {
		t.Fatal(err)
	}
	if FileSubagentOverrideIndex(both, project) != 1 || FileSubagentOverrideIndex(both, global) != 0 ||
		FileSubagentOverrideIndex(both[:1], project) != -1 || FileSubagentOverrideIndex([]SubagentProfile{anySource}, project) != 0 {
		t.Fatal("settings selected an override from the wrong scope")
	}
	for _, pair := range [][]SubagentProfile{{global, global}, {project, project}, {anySource, global}, {project, anySource}, {global, project, global}} {
		if err := ValidateSubagentProfiles(pair); err == nil {
			t.Fatalf("ambiguous settings accepted: %+v", pair)
		}
	}
}

func TestSubagentModelDeclarationAndSourceAwareMerge(t *testing.T) {
	selection, err := SubagentModelDeclaration("provider/deep-review", "Extra high")
	if err != nil || selection == nil || selection.ModelID != "provider/deep-review" || selection.Reasoning != "xhigh" {
		t.Fatalf("declaration = %+v, %v", selection, err)
	}
	if _, err := SubagentModelDeclaration("unqualified-model", "high"); err == nil {
		t.Fatal("accepted a model without a provider ID")
	}
	file := SubagentProfile{
		ID: "review", Name: "Review", Description: "Review changes", Prompt: "FILE PROMPT",
		Tools: []string{"Read"}, Source: SubagentProfileSourceProject, SourcePath: ".agents/agents/review.md",
		Model: selection, ModelSource: SubagentModelSourceFile,
	}
	settings := SubagentProfile{
		ID: "review", ModelSet: true,
		Source: SubagentProfileSourceSettings, ModelSource: SubagentModelSourceSettings,
	}
	merged := MergeSubagentProfiles(nil, []SubagentProfile{file, settings})
	if len(merged) != 1 || merged[0].Prompt != file.Prompt || !slices.Equal(merged[0].Tools, file.Tools) {
		t.Fatalf("settings overlay erased file-owned fields: %+v", merged)
	}
	if merged[0].Model != nil || !merged[0].ModelSet || merged[0].ModelSource != SubagentModelSourceSettings {
		t.Fatalf("settings model overlay was not applied: %+v", merged[0])
	}
	omitted := MergeSubagentProfiles([]SubagentProfile{file}, []SubagentProfile{{
		ID: "review", Source: SubagentProfileSourceSettings,
	}})
	if omitted[0].Model == nil || omitted[0].Model.ModelID != "provider/deep-review" || omitted[0].ModelSource != SubagentModelSourceFile {
		t.Fatalf("an omitted Settings model replaced the file declaration: %+v", omitted[0])
	}
}

func TestSubagentExplicitSettingsInheritIsValid(t *testing.T) {
	profiles := []SubagentProfile{{
		ID: "review", Name: "Review", Description: "Review changes", ModelSet: true,
		ModelSource: SubagentModelSourceSettings,
	}}
	if err := ValidateSubagentProfiles(profiles); err != nil {
		t.Fatalf("explicit inherit was rejected: %v", err)
	}
}
