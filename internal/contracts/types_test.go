package contracts

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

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

func TestModelOptionChoiceLabelsAreOptionalMetadata(t *testing.T) {
	for _, tc := range []struct {
		name, payload string
		labels        bool
	}{
		{"legacy ids", `{"id":"contextWindow","label":"Context window","choices":["standard","1m"],"defaultChoice":"standard"}`, false},
		{"separate labels", `{"id":"contextWindow","label":"Context window","choices":["standard","1m"],"choiceLabels":{"standard":"Standard","1m":"1M tokens"},"defaultChoice":"standard"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var option ModelOption
			if err := json.Unmarshal([]byte(tc.payload), &option); err != nil {
				t.Fatal(err)
			}
			if option.DefaultChoice != "standard" || len(option.Choices) != 2 || option.Choices[1] != "1m" {
				t.Fatal("display metadata replaced the option ids")
			}
			if tc.labels && option.ChoiceLabels["1m"] != "1M tokens" || !tc.labels && option.ChoiceLabels != nil {
				t.Fatal("optional choice labels did not decode")
			}
			encoded, err := json.Marshal(option)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(encoded, []byte(`"choiceLabels"`)) != tc.labels {
				t.Fatalf("optional labels were not preserved or omitted: %s", encoded)
			}
		})
	}
}
