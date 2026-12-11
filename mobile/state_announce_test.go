package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
)

// Change blindness: a run that starts and then finishes must change what the
// interface says, not only what it paints. The spoken header moves from the
// live "Activity status: …" line with a Stop action to the finished summary,
// so a reader who was looking elsewhere can tell what changed.
func TestRunStateChangeRewritesTheSpokenHeader(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	tool := &contracts.ToolCall{ID: "call", Kind: contracts.ToolExec, Command: "go test ./...", Status: "running"}
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Runs:     []contracts.Run{{ID: "turn", SessionID: "s1", Status: contracts.RunStatusRunning, StartedAt: time.Unix(100, 0)}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "reply", TurnID: "turn", Role: "assistant", Streaming: true, DurationMS: 3200,
			Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: tool}},
		}}},
	}
	tt := build(t, a)
	live := spokenHeader(tt)
	if !strings.HasPrefix(live, a.t("Activity status")+":") {
		t.Fatalf("a running step is not announced as a status: %q in %v", live, names(tt))
	}
	if !hasAction(tt, a.t("Stop")) {
		t.Fatal("a running step offers no Stop action")
	}
	tool.Status = "completed"
	exit := 0
	tool.ExitCode = &exit
	a.link.mirror.state.Runs[0].Status = contracts.RunStatusCompleted
	a.link.mirror.state.Messages["s1"][0].Streaming = false
	a.hostProjectionChanged()
	tt.Frame()
	if after := spokenHeader(tt); strings.HasPrefix(after, a.t("Activity status")+":") || after == "" {
		t.Fatalf("the finished step still reads as live: %q in %v", after, names(tt))
	}
	if hasAction(tt, a.t("Stop")) {
		t.Fatal("a finished step still offers Stop")
	}
}

func spokenHeader(tt *ui.Tester) string {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleDisclosure && (strings.HasPrefix(info.Name, "Activity:") || strings.HasPrefix(info.Name, "Activity status:") || strings.HasPrefix(info.Name, "Worked for")) {
			return info.Name
		}
	}
	return ""
}

func hasAction(tt *ui.Tester, label string) bool {
	for _, info := range tt.AccessAll() {
		if info.Role == ui.RoleButton && info.Name == label {
			return true
		}
	}
	return false
}

func names(tt *ui.Tester) []string {
	var out []string
	for _, info := range tt.AccessAll() {
		if info.Name != "" {
			out = append(out, info.Name)
		}
	}
	return out
}

// Inattentional blindness: a failure is not carried by color alone. The row
// says it failed in words, names what failed, and draws a result glyph beside
// the status so the signal survives a reader who missed the red.
func TestFailureCarriesWordsAndNotOnlyColor(t *testing.T) {
	a := newApp()
	a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
	a.link.phase = phaseLive
	exit := 2
	tool := &contracts.ToolCall{ID: "call", Kind: contracts.ToolExec, Command: "go test ./...", Status: "completed", ExitCode: &exit}
	a.link.mirror.state = contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
		Messages: map[string][]contracts.Message{"s1": {{
			ID: "reply", TurnID: "turn", Role: "assistant",
			Blocks: []contracts.Block{{ID: "tool", Kind: "tool", Tool: tool}},
		}}},
	}
	tt := build(t, a)
	header := spokenHeader(tt)
	if !strings.Contains(header, "1 failed") {
		t.Fatalf("the collapsed activity does not say a command failed: %q", header)
	}
	if err := tt.Click(header); err != nil {
		t.Fatalf("open the activity: %v", err)
	}
	tt.Frame()
	var row string
	for _, info := range tt.AccessAll() {
		if strings.Contains(info.Name, "go test") {
			row = info.Name
			break
		}
	}
	if row == "" {
		t.Fatalf("the failed command is not in the accessible tree: %v", names(tt))
	}
	if !strings.Contains(row, a.t("Failed")) {
		t.Fatalf("the row does not say it failed, only paints it: %q", row)
	}
	if !strings.Contains(row, "Exit code: 2") {
		t.Fatalf("the row does not say why: %q", row)
	}
}
