package engine

import (
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/resources"
	"os"
	"path/filepath"
)

func TestFileAgentSettingsEntryRequiresTheMarkdownProfile(t *testing.T) {
	configRoot, runtimeRoot, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	profile := contracts.SubagentProfile{ID: "reviewer", Name: "Reviewer", Description: "Settings override",
		Source: contracts.SubagentProfileSourceProject, ModelSource: contracts.SubagentModelSourceSettings,
		ModelSet: true, Model: &contracts.ModelSelection{ModelID: "fixture/mini"}}
	resources, err := buildRuntimeResources(configRoot, runtimeRoot, cwd, "missing", []contracts.SubagentProfile{profile})
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(resources.profiles, func(candidate contracts.SubagentProfile) bool { return candidate.ID == profile.ID }) {
		t.Fatal("a saved model override registered as an agent without a Markdown profile")
	}
	writeAgentFile(t, cwd, ".gcode/agents/reviewer.md", "---\nname: reviewer\ndescription: File reviewer\n---\nFILE REVIEW PROMPT")
	resources, err = buildRuntimeResources(configRoot, runtimeRoot, cwd, "restored", []contracts.SubagentProfile{profile})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(resources.profiles, func(candidate contracts.SubagentProfile) bool {
		return candidate.ID == profile.ID && candidate.Prompt == "FILE REVIEW PROMPT" && candidate.Model != nil && *candidate.Model == *profile.Model
	}) {
		t.Fatal("restoring the Markdown profile did not restore its saved model override")
	}
}

func writeAgentFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func readMarkdownAgent(t *testing.T, header string) resources.Markdown {
	t.Helper()
	dir := t.TempDir()
	writeAgentFile(t, dir, "reviewer.md", "---\nname: reviewer\ndescription: Review code\n"+header+"---\nBODY")
	files, warnings := resources.MarkdownDir(dir, false)
	if len(files) != 1 || len(warnings) > 0 {
		t.Fatalf("files %v warnings %v", files, warnings)
	}
	return files[0]
}

func TestFileAgentModelDeclarationAndSettingsOverlayKeepFileBody(t *testing.T) {
	configRoot, runtimeRoot, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	writeAgentFile(t, cwd, ".gcode/agents/reviewer.md", "---\nname: reviewer\ndescription: File reviewer\nmodel: fixture/mini\neffort: high\ntools: [Read]\n---\nFILE REVIEW PROMPT")
	resources, err := buildRuntimeResources(configRoot, runtimeRoot, cwd, "merge", []contracts.SubagentProfile{{
		ID: "reviewer", Name: "Reviewer", Description: "Settings overlay",
		Model: &contracts.ModelSelection{ModelID: "fixture/fast", Reasoning: "max"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var profile contracts.SubagentProfile
	for _, candidate := range resources.profiles {
		if candidate.ID == "reviewer" {
			profile = candidate
			break
		}
	}
	if profile.Prompt != "FILE REVIEW PROMPT" || len(profile.Tools) != 1 || profile.Tools[0] != "Read" {
		t.Fatalf("settings overlay erased file body: %+v", profile)
	}
	if profile.Model == nil || profile.Model.ModelID != "fixture/fast" || profile.Model.Reasoning != "max" ||
		profile.ModelSource != contracts.SubagentModelSourceSettings || profile.Source != contracts.SubagentProfileSourceProject {
		t.Fatalf("settings overlay did not preserve source-aware selection: %+v", profile)
	}
}

func TestFileAgentDirectProviderModelSettingsOverrideFileDeclaration(t *testing.T) {
	configRoot, runtimeRoot, cwd := t.TempDir(), t.TempDir(), t.TempDir()
	writeAgentFile(t, cwd, ".gcode/agents/reviewer.md", "---\nname: reviewer\ndescription: File reviewer\nmodel: fixture/daily\neffort: high\n---\nFILE REVIEW PROMPT")
	resources, err := buildRuntimeResources(configRoot, runtimeRoot, cwd, "direct-model", []contracts.SubagentProfile{{
		ID: "reviewer", Name: "Reviewer", Description: "Settings overlay",
		Model: &contracts.ModelSelection{ModelID: "provider/model", Reasoning: "max"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range resources.profiles {
		if profile.ID == "reviewer" {
			if profile.Model == nil || profile.Model.ModelID != "provider/model" || profile.Model.Reasoning != "max" || profile.ModelSource != contracts.SubagentModelSourceSettings {
				t.Fatalf("direct provider/model override was not applied: %+v", profile)
			}
			return
		}
	}
	t.Fatal("file profile missing")
}

func TestFileAgentModelDeclarationReportsIndependentFieldErrors(t *testing.T) {
	component := readMarkdownAgent(t, "model: unqualified-model\neffort: unsupported\n")
	profile := markdownAgentProfile(component, contracts.SubagentProfileSourceProject)
	if profile.ModelError == "" || profile.Model != nil {
		t.Fatalf("invalid declarations were not projected precisely: %+v", profile)
	}
	component = readMarkdownAgent(t, "model: fixture/mini\neffort: unsupported\n")
	profile = markdownAgentProfile(component, contracts.SubagentProfileSourceProject)
	if profile.ModelError == "" || profile.Model == nil || profile.Model.ModelID != "fixture/mini" || profile.Model.Reasoning != "" {
		t.Fatalf("valid model was lost with invalid effort: %+v", profile)
	}
	component = readMarkdownAgent(t, "effort: high\n")
	profile = markdownAgentProfile(component, contracts.SubagentProfileSourceProject)
	if profile.Model == nil || profile.Model.ModelID != "" || profile.Model.Reasoning != "high" || profile.ModelSet {
		t.Fatalf("effort-only file declaration was not projected as a file-owned overlay: %+v", profile)
	}
	if err := contracts.ValidateSubagentProfiles([]contracts.SubagentProfile{profile}); err != nil {
		t.Fatalf("effort-only file declaration failed validation: %v", err)
	}
	component = readMarkdownAgent(t, "model: 12\neffort: false\n")
	profile = markdownAgentProfile(component, contracts.SubagentProfileSourceProject)
	if profile.Model != nil || profile.ModelError != "model: model declaration must be text; effort: effort declaration must be text" {
		t.Fatalf("non-text declarations were not reported independently: %+v", profile)
	}
}
