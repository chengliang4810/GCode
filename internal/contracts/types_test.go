package contracts

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGeneralSettingsDropsRemovedPromptLanguage(t *testing.T) {
	var settings GeneralSettings
	if err := json.Unmarshal([]byte(`{"language":"zh-CN","promptLanguage":"日本語"}`), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.Language != "zh-CN" {
		t.Fatalf("language = %q", settings.Language)
	}
	encoded, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "promptLanguage") {
		t.Fatalf("removed setting was written again: %s", encoded)
	}
}

func TestInitialTitleStopsAtRuneBoundary(t *testing.T) {
	s := Session{TitlePlaceholder: true}
	if s.SetInitialTitle(" \n\t") || !s.TitlePlaceholder {
		t.Fatal("whitespace consumed the title placeholder")
	}
	want := strings.Repeat("界", 47) + "𠀀"
	if !s.SetInitialTitle("  "+want+"尾") || s.Title != want || s.SetInitialTitle("replacement") {
		t.Fatalf("wrong initial title: %q", s.Title)
	}
}

func TestSnapshotCloneSeparatesNestedFileChanges(t *testing.T) {
	change := Change{Hunks: []DiffHunk{{Lines: []DiffLine{{Text: "original"}}}}}
	code := 2
	source := Snapshot{
		Changes: []Change{change},
		Messages: map[string][]Message{"s": {{Blocks: []Block{
			{Kind: "tool", Tool: &ToolCall{Diff: &change, ExitCode: &code}},
		}}}},
	}
	cloned := CloneSnapshot(source)
	cloned.Changes[0].Hunks[0].Lines[0].Text = "workspace"
	tool := cloned.Messages["s"][0].Blocks[0].Tool
	tool.Diff.Hunks[0].Lines[0].Text = "tool"
	*tool.ExitCode = 0
	if code != 2 || change.Hunks[0].Lines[0].Text != "original" || cloned.Changes[0].Hunks[0].Lines[0].Text != "workspace" {
		t.Fatal("cloned changes or exit code share mutable data")
	}
}
