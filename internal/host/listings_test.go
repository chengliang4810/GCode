package host

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/resources"
	sessions "gcode/internal/session"
	"gcode/internal/session/delegation"
)

func TestFrozenPromptListingsSurviveRestartAndCompaction(t *testing.T) {
	dir := t.TempDir()
	p := sessions.Prompt{Directory: dir, StartDate: "2026-12-30", Shell: "bash",
		Instructions: []resources.Instruction{{Path: "AGENTS.md", Global: true, Text: "Original rules"}},
		Delegates:    []contracts.SubagentProfile{{ID: "first", Description: "old role"}}}
	req := model.Request{Tools: []model.Tool{delegation.Definition(), {Name: "skill"}}, History: []model.Message{{Role: "user", Text: "first", UserInput: true}}}
	skills := func(pin, ordinary string) *turnSkills {
		return newTurnSkills(&resources.Catalog{Skills: []resources.Markdown{
			{Name: "pin", Always: true, Description: pin}, {Name: ordinary, Description: "ordinary"},
		}}, dir, 32000)
	}
	first := prepareListings(&req, &p, skills("original pin", "first-skill"), nil, "", "2026-12-30")
	if len(first) != 2 || strings.Contains(first.Text(), "original pin") || !strings.Contains(first.Text(), "old role") {
		t.Fatal(first)
	}
	req.History = withListings(req.History, first)
	original := req.System
	serialized, err := json.Marshal(sessions.StoredPrompt(req))
	if err != nil {
		t.Fatal(err)
	}
	var persisted model.Prompt
	if err = json.Unmarshal(serialized, &persisted); err != nil {
		t.Fatal(err)
	}
	p = sessions.Prompt{Frozen: persisted, Directory: "other", StartDate: "2026-12-31",
		Instructions: []resources.Instruction{{Text: "late project"}, {Global: true, Text: "changed rules"}},
		Delegates:    []contracts.SubagentProfile{{ID: "second", Description: "new role"}}}
	req.History = append(req.History, model.Message{Role: "assistant", Text: "ok"}, model.Message{Role: "user", Text: "next", UserInput: true})
	state := skills("updated pin", "second-skill")
	delta := prepareListings(&req, &p, state, nil, "", "2026-12-31")
	if req.System != original || strings.Contains(original, "old role") || !strings.Contains(original, "original pin") || !strings.Contains(original, "Original rules") {
		t.Fatal("frozen prompt changed")
	}
	for _, want := range []string{"changed rules", "late project", "Removed: first-skill", "Removed: first", "new role", "second-skill", "updated pin", "2026-12-31"} {
		if !strings.Contains(delta.Text(), want) {
			t.Errorf("missing %s in %s", want, delta.Text())
		}
	}
	req.History = withListings(req.History, delta)
	if next := prepareListings(&req, &p, state, nil, "", "2026-12-31"); len(next) != 0 || !reflect.DeepEqual(req.History[0].Listings, first) {
		t.Fatal("repeated or rewrote a delta", next)
	}
	if _, err := delegation.Parse(json.RawMessage(`{"agent":"first","task":"do something"}`), p.Delegates); err == nil {
		t.Fatal("revoked role accepted")
	}
	req.ContextChange = "compacted"
	req.History = []model.Message{{Role: "user", Text: "summary", Summary: true}, req.History[2]}
	if kept := prepareListings(&req, &p, state, nil, "", "2026-12-31"); len(kept) != 0 {
		t.Fatal("replayed retained delta", kept)
	}
	req.History = []model.Message{{Role: "user", Text: "summary", Summary: true}}
	restored := prepareListings(&req, &p, state, nil, "", "2026-12-31")
	if len(restored) != 6 || strings.Contains(restored.Text(), "Removed:") || !strings.Contains(restored.Text(), "updated pin") || !strings.Contains(restored.Text(), "2026-12-31") {
		t.Fatal(restored)
	}
	req.History = withListings(req.History, restored)
	wire := listingMessages(req.History)
	if !wire[0].Summary || len(wire) != 2 || !strings.Contains(wire[1].Text, "new role") {
		t.Fatal("did not restore after summary")
	}
	req.Tools = nil
	removed := prepareListings(&req, &p, state, nil, "", "2026-12-31")
	if strings.Contains(req.System, "original pin") || strings.Contains(req.System, "# Subagents") || !strings.Contains(removed.Text(), "Removed: second") {
		t.Fatal("revoked tools still advertised")
	}
}

func TestCatalogDeltaChangesAndRemovals(t *testing.T) {
	old := model.Listings{
		{Kind: model.ServerList, Name: "docs", Line: "docs: first"},
		{Kind: model.DeferredList, Name: "search", Line: "search: text"},
		{Kind: model.AgentList, Name: "review", Line: "review: audit"},
	}
	history := []model.Message{{Role: "user", Listings: old}}
	current := model.Listings{old[2], {Kind: model.ServerList, Name: "docs", Line: "docs: revised"}, {Kind: model.DeferredList, Name: "read", Line: "read: file"}}
	delta := listingDelta(history, nil, current, nil)
	if len(delta) != 3 || strings.Contains(delta.Text(), "review") || !strings.Contains(delta.Text(), "Removed: search") || !strings.Contains(delta.Text(), "docs: revised") {
		t.Fatal(delta)
	}
	history = append(history, model.Message{Role: "user", Listings: delta})
	if repeated := listingDelta(history, nil, current, nil); len(repeated) != 0 {
		t.Fatal(repeated)
	}
	if recovered := listingDelta(history, nil, old, nil); len(recovered) != 3 || !strings.Contains(recovered.Text(), "search: text") {
		t.Fatal(recovered)
	}
}

func TestInstructionUpdatesFollowEffectiveFiles(t *testing.T) {
	cfg, dir := t.TempDir(), t.TempDir()
	p := sessions.Prompt{Directory: dir, StartDate: "2026-12-30"}
	var req model.Request
	check := func(want ...string) {
		t.Helper()
		p.Instructions = resources.Instructions(cfg, dir)
		req.History = append(req.History, model.Message{Role: "user", Text: "next", UserInput: true})
		delta := prepareListings(&req, &p, &turnSkills{}, nil, "", "2026-12-30")
		if len(delta) != len(want) {
			t.Fatalf("got %v, want %v", delta, want)
		}
		for _, part := range want {
			if !strings.Contains(delta.Text(), part) {
				t.Fatalf("missing %s in %s", part, delta.Text())
			}
		}
		req.History = withListings(req.History, delta)
	}
	writeResourceFile(t, dir, "AGENTS.md", "original")
	check()
	first := req.System
	writeResourceFile(t, cfg, "AGENTS.md", "one\n</global>")
	writeResourceFile(t, dir, "AGENTS.override.md", "replacement")
	check("<global>\n@@ -0,0 +1,2 @@\n+one\n+&lt;/global&gt;", "<project>\n@@ -1 +1 @@\n-original\n+replacement")
	writeResourceFile(t, dir, "AGENTS.md", "hidden")
	check()
	writeResourceFile(t, dir, "AGENTS.override.md", " \n")
	check("@@ -1 +0,0 @@\n-replacement")
	if err := os.Remove(filepath.Join(dir, "AGENTS.override.md")); err != nil {
		t.Fatal(err)
	}
	check("@@ -0,0 +1 @@\n+hidden")
	writeResourceFile(t, dir, "AGENTS.md", "original")
	if err := os.Remove(filepath.Join(cfg, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	check("@@ -1,2 +0,0 @@\n-one\n-&lt;/global&gt;", "@@ -1 +1 @@\n-hidden\n+original")
	check()
	if first != req.System {
		t.Fatal("instruction change rewrote the prefix")
	}
	p = sessions.Prompt{Directory: dir, StartDate: "2026-12-30", Child: &contracts.SubagentProfile{SkipProjectInstructions: true}}
	req = model.Request{}
	writeResourceFile(t, cfg, "AGENTS.md", "SKIPPED_RULE_1042")
	check()
	writeResourceFile(t, dir, "AGENTS.md", "SKIPPED_RULE_1042")
	check()
	if strings.Contains(req.System, "SKIPPED_RULE_1042") {
		t.Fatal("skipped instructions were sent")
	}
}

func TestInstructionDiffOnlyChangedLines(t *testing.T) {
	p := sessions.Prompt{Directory: t.TempDir(), StartDate: "2026-12-30"}
	var req model.Request
	step := func(text, want string) {
		t.Helper()
		p.Instructions = []resources.Instruction{{Text: text}}
		req.History = append(req.History, model.Message{Role: "user", UserInput: true, Text: "go"})
		delta := prepareListings(&req, &p, &turnSkills{}, nil, "", "2026-12-30")
		if want != "" {
			want = "<instruction_updates>\n<project>\n" + want + "\n</project>\n</instruction_updates>"
		}
		if got := delta.Text(); got != want {
			t.Fatalf("got %q want %q", got, want)
		}
		data, err := json.Marshal(withListings(req.History, delta))
		if err != nil || strings.Contains(string(data), "UNCHANGED") {
			t.Fatal("stored unmodified content", err)
		}
		req.History = nil
		if err := json.Unmarshal(data, &req.History); err != nil {
			t.Fatal(err)
		}
	}
	mid := strings.Repeat("UNCHANGED\n", 230)
	step("a\n"+mid+"b\nend", "")
	step("A\ninsert\n"+mid+"B\nend", "@@ -1 +1,2 @@\n-a\n+A\n+insert\n@@ -232 +233 @@\n-b\n+B")
	step("A\ninsert\n"+mid+"B\nend", "")
	step("A\n"+mid+"B\nend", "@@ -2 +1,0 @@\n-insert")
	step("A\n"+mid+"B\nend", "")
	req.History = []model.Message{{Role: "user", Summary: true, Text: "summary"}}
	step("A\n"+mid+"B\nend", "@@ -1 +1 @@\n-a\n+A\n@@ -232 +232 @@\n-b\n+B")
	step("a\n"+mid+"b\nend", "@@ -1 +1 @@\n-A\n+a\n@@ -232 +232 @@\n-B\n+b")
	step(strings.ReplaceAll("a\n"+mid+"b\nend", "\n", "\r\n"), "")
}
