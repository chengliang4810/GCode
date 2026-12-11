package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/transcript"
)

func TestActivityConnectorsJoinExpandedStepsInBothThemes(t *testing.T) {
	for _, appearance := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		t.Run(appearance.name, func(t *testing.T) {
			a := newApp()
			a.language, a.screen, a.openSession = i18n.English, screenTranscript, "s1"
			blocks := []contracts.Block{
				{ID: "first", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "run", Kind: contracts.ToolExec, Command: "go test ./...", Output: "first output", Status: "completed",
				}},
				{ID: "last", Kind: "tool", Tool: &contracts.ToolCall{
					ID: "read", Kind: contracts.ToolReadFile, Path: "main.go", Output: "package main", Status: "completed",
				}},
			}
			a.link.mirror.state = contracts.Snapshot{
				Sessions: []contracts.Session{{ID: "s1", Title: "Build"}},
				Messages: map[string][]contracts.Message{"s1": {{
					ID: "reply", SessionID: "s1", Role: "assistant", Blocks: append(blocks, textBlock("body", "Result.")),
				}}},
			}

			const width = 320
			tt := ui.NewTester(a.view, width, 800)
			tt.SetScale(4)
			tt.SetDark(appearance.dark)
			// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			k := phoneTokens()
			if appearance.dark {
				// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
				k = phoneTokens()
			}
			ink := k.ConversationPage.Mix(k.Text, 0.12)
			expect := func(x, y float32, connected bool) {
				t.Helper()
				got := sampler(tt, width)(x, y)
				want := k.ConversationPage
				if connected {
					want = ink
				}
				if !nearColor(want, 3)(got) {
					t.Fatalf("connector at (%g, %g) = %v, want %v", x, y, got, want)
				}
			}
			disclosure := func(name string) ui.AccessInfo {
				t.Helper()
				node, found := tt.AccessByRole(ui.RoleDisclosure, name)
				if !found {
					t.Fatalf("missing %q: %v", name, tt.Texts())
				}
				return node
			}
			groupLabel := a.t("Activity: ") + transcript.SummaryLabel(a.language, contracts.SummarizeActivity(blocks))
			openActivity(t, tt, a, blocks)
			firstLabel, lastLabel := a.t("Run")+": go test ./...", a.t("Read")+": main.go"
			group, first, last := disclosure(groupLabel), disclosure(firstLabel), disclosure(lastLabel)
			if group.Bounds.H != k.TapTarget || first.Bounds.H != k.ActivityRowHeight || last.Bounds.H != k.ActivityRowHeight {
				t.Fatalf("group header=%g, inner steps=%g/%g, want %g/%g", group.Bounds.H, first.Bounds.H, last.Bounds.H, k.TapTarget, k.ActivityRowHeight)
			}
			x := first.Bounds.X + k.ActivityTrunk
			expect(x, first.Bounds.Y+first.Bounds.H-3, true)
			expect(x, last.Bounds.Y+3, true)
			expect(x, last.Bounds.Y+last.Bounds.H-3, false)
			for _, step := range []ui.AccessInfo{first, last} {
				expect(x+k.ActivityBend+2, step.Bounds.Y+step.Bounds.H/2, true)
			}

			clickTranscriptDisclosure(t, tt, firstLabel)
			last = disclosure(lastLabel)
			outputTop := first.Bounds.Y + first.Bounds.H
			if !tt.HasText("first output") || last.Bounds.Y <= outputTop {
				t.Fatalf("expanded step did not move the following connector: %v", tt.Texts())
			}
			expect(x, (outputTop+last.Bounds.Y)/2, true)

			clickTranscriptDisclosure(t, tt, groupLabel)
			if node := disclosure(groupLabel); node.Expanded || tt.HasText("first output") {
				t.Fatalf("closed group still exposes an expanded step: %v", tt.Texts())
			}
			expect(x, group.Bounds.Y+group.Bounds.H+3, false)
		})
	}
}
