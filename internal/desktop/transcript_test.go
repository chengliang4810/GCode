package desktop

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func activityMessage(a *App) contracts.Message {
	bad, good := 1, 0
	return contracts.Message{ID: "audit-turn", SessionID: a.state.Sessions[0].ID, TurnID: "audit-run", Role: "assistant", DurationMS: 147000, CreatedAt: time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC), Blocks: []contracts.Block{
		{ID: "thought-1", Kind: "reasoning", Text: "I’ll read the layout contract, then run the regression check.\n\n**Keep the existing geometry.** The sidebar width and editor focus should survive the change."},
		{ID: "read", Kind: "tool", Tool: &contracts.ToolCall{ID: "read", Kind: contracts.ToolReadFile, Path: "README.md", Status: "completed", Output: "# Fieldnotes\nA native desktop workspace.", ReadLines: 80}},
		{ID: "run-failed", Kind: "tool", Tool: &contracts.ToolCall{ID: "run-failed", Kind: contracts.ToolExec, Command: "go test ./internal/layout -run TestPanelGeometry -count=1", Status: "failed", ExitCode: &bad, IsError: true, Output: "--- FAIL: TestPanelGeometry\n    layout_test.go:42: sidebar width changed\nFAIL"}},
		{ID: "thought-2", Kind: "reasoning", Text: "The saved sidebar width is being replaced during resize. I’ll preserve the preferred width and clamp only the visible allocation."},
		{ID: "edit", Kind: "tool", Tool: &contracts.ToolCall{ID: "edit", Kind: contracts.ToolEditFile, Path: "src/layout.go", Status: "completed", Output: "Updated src/layout.go"}},
		{ID: "write", Kind: "tool", Tool: &contracts.ToolCall{ID: "write", Kind: contracts.ToolWriteFile, Path: "src/layout_test.go", Status: "completed", Output: "Created src/layout_test.go"}},
		{ID: "run-success", Kind: "tool", Tool: &contracts.ToolCall{ID: "run-success", Kind: contracts.ToolExec, Command: "go test ./internal/layout -count=1", Status: "completed", ExitCode: &good, Output: "ok  fieldnotes/internal/layout  0.012s"}},
		{ID: "reply", Kind: "text", Text: "The sidebar keeps its preferred width after a resize. The panel regression check now passes."},
	}}
}

func transcriptTester(t *testing.T, a *App, message *contracts.Message, width, height int, dark bool) *ui.Tester {
	tt, _ := transcriptTesterWithUpdates(t, a, message, width, height, dark)
	return tt
}

func transcriptTesterWithUpdates(t *testing.T, a *App, message *contracts.Message, width, height int, dark bool) (*ui.Tester, func()) {
	t.Helper()
	a.palette = design.Palette(a.state.Settings.Appearance.ThemeID, dark)
	a.state.Settings.Appearance.ThinkingDisplay = "collapsed"
	updates := ui.NewSignal(0)
	var ctx *ui.Context
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		ctx = c
		c.SetMotion(ui.MotionReduced)
		c.SetTheme(a.palette.UI())
		c.Root().Style(style.Background(a.palette.Background), style.Font("Geist"), style.FontSize(13), style.TextColor(a.palette.Text))
		a.md.Theme = &markdown.Theme{Font: "Geist", FontSize: 14, LineHeight: 1.75}
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24)).Children(func() {
			ui.Dynamic(func() {
				updates.Get()
				a.transcriptMessageForTest(*message)
			})
		})
	}, float32(width), float32(height), ui.TesterOptions{Now: time.Date(2026, 11, 27, 8, 0, 17, 0, time.UTC)})
	return tt, func() {
		ctx.Post(func() {
			a.state.Messages[message.SessionID] = []contracts.Message{*message}
			a.publishTranscriptUpdates()
			updates.Update(func(n int) int { return n + 1 })
		})
		tt.Frame()
	}
}

func TestTranscriptNativeDisclosureAndFixedTreeGeometry(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	summary := contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1]).Label()
	if tt.HasText("Run") || tt.HasText("I’ll read the layout contract") {
		t.Fatal("settled work starts expanded")
	}
	header, ok := tt.Find("Activity: " + summary)
	if !ok || header.H != 26 {
		t.Fatalf("header geometry %+v", header)
	}
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{"Thought process", "Read", "Run", "Edit", "Write", "README.md", "layout.go", "layout_test.go"} {
		if !tt.HasText(label) {
			t.Fatalf("missing activity %q: %v", label, tt.Texts())
		}
	}
	if read, found := tt.Find("Read: README.md"); !found || read.H != 32 {
		t.Fatalf("read row geometry: %+v", read)
	}
	read, _ := tt.Find("Read: README.md")
	edit, _ := tt.Find("Edit: src/layout.go")
	write, _ := tt.Find("Write: src/layout_test.go")
	if read.H != 32 || edit.H != 32 || write.H != 32 || write.Y-edit.Y != 32 {
		t.Fatalf("tree row drift: read=%+v edit=%+v write=%+v", read, edit, write)
	}
	// A read states its label word at the shared tree gutter without a
	// disclosure of its own, and its file name follows that word.
	readLabel, labelOK := tt.Find("Read")
	readBadge, badgeOK := tt.Find("Open file: README.md")
	if !labelOK || !badgeOK || readLabel.X-header.X != activityGutter+activityTextGap || readBadge.X < readLabel.X+readLabel.W {
		t.Fatalf("read label starts at %v, badge at %v: want the shared tree gutter before the file name", readLabel.X-header.X, readBadge.X)
	}

	if err := clickAccessible(tt, ui.RoleDisclosure, "Thought process"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("I’ll read the layout contract") || !tt.HasText("Keep the existing geometry.") {
		t.Fatal("full reasoning did not expand")
	}
	if err := tt.Click("Run: go test ./internal/layout -run TestPanelGeometry -count=1"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("sidebar width changed") || !tt.HasText("--- FAIL: TestPanelGeometry") {
		t.Fatal("failed command output missing")
	}
	// The focused disclosure uses the official keyboard interaction.
	tt.Key(0, ui.KeySpace)
	if tt.HasText("sidebar width changed") {
		t.Fatal("Space did not fold focused native disclosure")
	}
	tt.Key(0, ui.KeyEnter)
	if !tt.HasText("sidebar width changed") {
		t.Fatal("Enter did not reopen focused disclosure")
	}
}

func TestTranscriptItemDisclosureAppearsOnHoverWithoutMovingText(t *testing.T) {
	for _, dark := range []bool{false, true} {
		t.Run(fmt.Sprint(dark), func(t *testing.T) {
			a := testApp(t)
			m := activityMessage(a)
			a.rememberActivityFold(m.ID+":activity:"+m.Blocks[0].ID, true)
			tt := transcriptTester(t, a, &m, 600, 700, dark)
			command := m.Blocks[6].Tool.Command
			row, rowOK := tt.Find("Run: " + command)
			label, labelOK := tt.Find(command)
			if !rowOK || !labelOK {
				t.Fatalf("command is missing: %v", tt.Texts())
			}
			// The slot follows the text with the row's 8 DIP gap.
			start := int(label.X + label.W + 8)
			ink := func() (int, float32) {
				image := tt.Image()
				count, center := 0, float32(0)
				for y := int(row.Y); y < int(row.Y+row.H); y++ {
					for x := start; x < start+18; x++ {
						if image.RGBAAt(x, y) != image.RGBAAt(start+17, y) {
							count++
							center += float32(y) + .5
						}
					}
				}
				return count, center / float32(max(1, count))
			}
			if count, _ := ink(); count != 0 {
				t.Fatal("arrow is visible at rest")
			}
			tt.MoveTo(ui.Point{X: row.X + 12, Y: row.Y + row.H/2})
			if count, center := ink(); count == 0 || math.Abs(float64(center-(label.Y+label.H/2))) > 1 {
				t.Fatalf("hover arrow ink=%d center=%v text center=%v", count, center, label.Y+label.H/2)
			}
			if moved, _ := tt.Find(command); moved != label {
				t.Fatalf("hover moved the command: %+v -> %+v", label, moved)
			}
			tt.MoveTo(ui.Point{X: 1, Y: 1})
			if count, _ := ink(); count != 0 {
				t.Fatal("arrow stayed visible after pointer left")
			}
		})
	}
}

func TestTranscriptContentLeftAlignment(t *testing.T) {
	for _, tc := range []struct {
		name    string
		width   int
		padding float32
		dark    bool
		compact bool
	}{
		{name: "main-light", width: 760, padding: 24},
		{name: "main-dark", width: 760, padding: 24, dark: true},
		{name: "narrow-light", width: 360, padding: 24},
		{name: "side-dark", width: 360, padding: 16, dark: true},
		{name: "compact-light", width: 760, padding: 24, compact: true},
		{name: "compact-side-dark", width: 360, padding: 16, dark: true, compact: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode", tc.dark)
			a.state.Settings.General.CompactMode = tc.compact
			message := activityMessage(a)
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.DisableAnimations()
				c.SetTheme(a.palette.UI())
				ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(tc.padding)).Children(func() {
					a.transcriptMessageForTest(message)
				})
			}, float32(tc.width), 900)
			body, bodyOK := tt.Find(message.Blocks[len(message.Blocks)-1].Text)
			title := contracts.SummarizeActivity(message.Blocks[:len(message.Blocks)-1]).Label()
			if tc.compact {
				title = a.workedFor(message.DurationMS)
			}
			summary, summaryOK := tt.Find(title)
			header, headerOK := tt.Find("Activity: " + contracts.SummarizeActivity(message.Blocks[:len(message.Blocks)-1]).Label())
			copyButton, copyOK := tt.Find("Copy message")
			if !bodyOK || !summaryOK || !headerOK || !copyOK ||
				header.X != body.X || summary.X != body.X || copyButton.X != body.X {
				t.Fatalf("activity title, disclosure and copy must align with content: body=%+v header=%+v title=%+v copy=%+v",
					body, header, summary, copyButton)
			}
		})
	}
}

func TestTranscriptExplicitFoldSurvivesStreamingAndVirtualRecreation(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	m.Blocks = m.Blocks[:1]
	m.Streaming = true
	tt, update := transcriptTesterWithUpdates(t, a, &m, 760, 700, true)
	if _, exists := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); exists {
		t.Fatal("live activity group opened without user input")
	}
	summary := contracts.SummarizeActivity(m.Blocks).Label()
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	if _, exists := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); !exists {
		t.Fatal("manual expansion did not show live activity")
	}
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("I’ll read the layout contract") {
		t.Fatal("explicit close ignored")
	}
	m.Blocks[0].Text += " The next delta must not reopen a user-closed group."
	update()
	if tt.HasText("next delta") {
		t.Fatal("stream delta overrode explicit fold")
	}
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	tt, update = transcriptTesterWithUpdates(t, a, &m, 760, 700, true)
	if _, exists := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); !exists {
		t.Fatal("virtual row recreation lost manual expansion")
	}
	m.Streaming = false
	m.Blocks = append(m.Blocks, contracts.Block{ID: "reply", Kind: "text", Text: "The check is complete."})
	update()
	preview := reasoningPreview(m.Blocks[0].Text, false)
	if !tt.HasText("The check is complete.") || tt.HasText(preview) {
		t.Fatal("completion did not show the reply with its activity group folded")
	}
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, visible := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); !visible || tt.HasText(preview) {
		t.Fatal("settled activity did not reopen with a collapsed reasoning row")
	}
}

func TestTranscriptCompactNarrationAndWorkedDuration(t *testing.T) {
	a := testApp(t)
	a.state.Settings.General.CompactMode = true
	m := activityMessage(a)
	m.Blocks = append(m.Blocks[:2], append([]contracts.Block{{ID: "note", Kind: "text", Text: "I found the layout contract."}}, m.Blocks[2:]...)...)
	tt, update := transcriptTesterWithUpdates(t, a, &m, 760, 900, false)
	if !tt.HasText("Worked for 2m 27s") || tt.HasText("I found the layout contract.") || !tt.HasText("The sidebar keeps") {
		t.Fatal("compact final reply boundary or duration mismatch")
	}
	summary := contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1]).Label()
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Progress update") || !tt.HasText("I found the layout contract.") {
		t.Fatal("compact narration is not a progress update activity")
	}
	m.Streaming = true
	update()
	if tt.HasText("Worked for 2m 27s") {
		t.Fatal("streaming turn retained settled duration")
	}
}

// countExactLabels counts labels whose text is exactly s, so a tip repeating
// a visible header can be told apart from the header itself.
func countExactLabels(labels []string, s string) int {
	count := 0
	for _, label := range labels {
		if label == s {
			count++
		}
	}
	return count
}

func TestTranscriptActivitySummaryTipOnlyWhereTheHeaderHidesCounts(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	summary := contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1]).Label()
	header, ok := tt.Find("Activity: " + summary)
	if !ok {
		t.Fatalf("missing activity header: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: header.X + 40, Y: header.Y + header.H/2})
	tt.Advance(time.Second)
	if count := countExactLabels(tt.Texts(), summary); count != 1 {
		t.Fatalf("normal header shows its summary %d times, want only the row: %v", count, tt.Texts())
	}

	compact := testApp(t)
	compact.state.Settings.General.CompactMode = true
	message := activityMessage(a)
	tt = transcriptTester(t, compact, &message, 760, 900, false)
	summary = contracts.SummarizeActivity(message.Blocks[:len(message.Blocks)-1]).Label()
	title := compact.workedFor(message.DurationMS)
	label, ok := tt.Find(title)
	if !ok {
		t.Fatalf("missing worked duration %q: %v", title, tt.Texts())
	}
	if countExactLabels(tt.Texts(), summary) != 0 {
		t.Fatalf("summary tip showed before the pointer rested: %v", tt.Texts())
	}
	tt.MoveTo(ui.Point{X: label.X + label.W/2, Y: label.Y + label.H/2})
	tt.Advance(time.Second)
	tip, ok := tt.Find(summary)
	if !ok {
		t.Fatalf("compact header tip did not show: %v", tt.Texts())
	}
	// The tip follows the visible label, not the middle of the full-width
	// header row, and keeps off the label itself.
	if tip.X+tip.W <= label.X || tip.X >= label.X+label.W {
		t.Fatalf("tip %v does not sit over the worked label %v", tip, label)
	}
	if tip.Y+tip.H > label.Y+.5 && tip.Y < label.Y+label.H-.5 {
		t.Fatalf("tip %v covers the worked label %v", tip, label)
	}
}

func TestTranscriptWorkingStatusReplacesNewestGroupSummary(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, compact := range []bool{false, true} {
			for _, width := range []int{360, 760} {
				t.Run(fmt.Sprintf("dark-%t-compact-%t-width-%d", dark, compact, width), func(t *testing.T) {
					a := testApp(t)
					firstID := a.state.Sessions[0].ID
					a.state.Settings.General.CompactMode = compact
					a.state.Settings.Appearance.ReduceMotion = true
					started := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
					for i := range a.state.Sessions {
						if a.state.Sessions[i].ID == firstID {
							a.state.Sessions[i].Status = contracts.Working
						}
					}
					m := activityMessage(a)
					m.Streaming = true
					m.Blocks = []contracts.Block{m.Blocks[0], m.Blocks[1]}
					a.state.Runs = []contracts.Run{{ID: m.TurnID, SessionID: m.SessionID, Status: contracts.RunStatusRunning, StartedAt: started}}
					a.state.Messages[m.SessionID] = []contracts.Message{m}
					tt, update := transcriptTesterWithUpdates(t, a, &m, width, 700, dark)
					caption := "Reading README.md…"
					if countExactLabels(tt.Texts(), caption) != 1 || !tt.HasText("17s") {
						t.Fatalf("status missing or duplicated: %v", tt.Texts())
					}
					if tt.HasText(a.activitySummary(contracts.SummarizeActivity(m.Blocks))) {
						t.Fatal("live group still shows its aggregate summary")
					}
					statusLabel := activityLabel(t, a, m.SessionID) + ": " + caption
					if err := tt.Click(statusLabel); err != nil {
						t.Fatal(err)
					}
					if !tt.HasText("Read: README.md") {
						t.Fatal("live status did not expand the tool group")
					}
					header, headerOK := tt.Find(statusLabel)
					captionBounds, captionOK := tt.Find(caption)
					railX := captionBounds.X - activityTextGap - activityGlyphSize/2
					if !headerOK || !captionOK || math.Abs(float64(header.X+activityTrunkX-railX)) > .01 {
						t.Fatalf("tree root must follow the status glyph center: header=%+v caption=%+v", header, captionBounds)
					}
					pixel := tt.Image().RGBAAt(int(railX), int(header.Y+header.H-1))
					if pixel.R == a.palette.Background.R && pixel.G == a.palette.Background.G && pixel.B == a.palette.Background.B {
						t.Fatal("live rail does not continue below the status glyph")
					}
					// A background child card can arrive without ending the live group.
					m.Blocks = append(m.Blocks,
						contracts.Block{ID: "child", Kind: "subagent", Subagent: &contracts.Subagent{ID: "child", Name: "Inspect callers", Status: "running", Background: true}})
					update()
					if countExactLabels(tt.Texts(), caption) != 1 {
						t.Fatalf("trailing blocks split the status: %v", tt.Texts())
					}
					if !compact {
						status, statusOK := tt.Find(caption)
						card, cardOK := tt.Find("Open agent: Inspect callers (Running)")
						if !statusOK || !cardOK || card.Y+card.H > status.Y {
							t.Fatalf("active group did not follow child: status=%+v card=%+v", status, card)
						}
					}
					elapsed, ok := tt.Find("17s")
					if !ok || elapsed.W <= 0 || elapsed.X+elapsed.W > float32(width)-24 {
						t.Fatalf("elapsed clipped in narrow group: %+v", elapsed)
					}
					// Equal-width digits keep the duration and trailing arrow stable.
					tt.Advance(time.Second)
					next, ok := tt.Find("18s")
					if !ok || next != elapsed {
						t.Fatalf("timer shifted: before=%+v after=%+v", elapsed, next)
					}
					m.Blocks[1].Tool.Path = strings.Repeat("nested/", 16) + "server.go"
					update()
					longElapsed, ok := tt.Find("18s")
					if !ok || math.Abs(float64(longElapsed.W-elapsed.W)) > .01 || longElapsed.X+longElapsed.W+18 > float32(width)-24+.01 {
						t.Fatalf("long caption clipped timer or trailing arrow: %+v", longElapsed)
					}
					m.Blocks = append(m.Blocks, contracts.Block{ID: "update", Kind: "text", Text: "The check is complete."})
					update()
					tt.Advance(time.Second)
					if !tt.HasText("The check is complete.") || tt.HasText("19s") != compact ||
						tt.HasText("Progress update: The check is complete.") != compact {
						t.Fatalf("unexpected streaming reply or working status: %v", tt.Texts())
					}
					m.Streaming = false
					a.state.Runs[0].Status = "completed"
					for i := range a.state.Sessions {
						if a.state.Sessions[i].ID == m.SessionID {
							a.state.Sessions[i].Status = contracts.Idle
						}
					}
					update()
					if tt.HasText(caption) || tt.HasText("19s") {
						t.Fatal("completed group retained its runtime status")
					}
					if !tt.HasText("The check is complete.") || tt.HasText("Progress update: The check is complete.") {
						t.Fatal("completed reply did not show its final text")
					}
					settled := transcriptRows(m, compact)
					if !tt.HasText("Activity: " + a.activitySummary(settled[0].Summary)) {
						t.Fatalf("completed summary was not restored: %v", tt.Texts())
					}
				})
			}
		}
	}
}

func TestTranscriptCommandDescriptionAndExactDetails(t *testing.T) {
	for _, status := range []string{"running", "completed", "failed", "interrupted"} {
		t.Run(status, func(t *testing.T) {
			a := testApp(t)
			tool := &contracts.ToolCall{ID: "command", Kind: contracts.ToolExec, Name: "Bash",
				Summary: "Check flush callers", Command: "git grep -n flush", Status: status,
				Args:   `{"command":"git grep -n flush","description":"Check flush callers"}`,
				Output: "internal/host/host.go:301: flush()", IsError: status == "failed"}
			m := contracts.Message{ID: "command-turn", Role: "assistant", Blocks: []contracts.Block{{ID: tool.ID, Kind: "tool", Tool: tool}}}
			groupID := m.ID + ":activity:" + tool.ID
			a.rememberActivityFold(groupID, true)
			tt := transcriptTester(t, a, &m, 760, 600, false)
			if !tt.HasText(tool.Summary) || tt.HasText(tool.Command) || tt.HasText(tool.Output) {
				t.Fatalf("collapsed command must show only its description: %v", tt.Texts())
			}
			if err := tt.Click(tool.Summary); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText(tool.Command) || !tt.HasText(tool.Output) || tt.HasText(`"description"`) {
				t.Fatalf("expanded command must show command and result: %v", tt.Texts())
			}
			tt.Key(0, ui.KeySpace)
			if tt.HasText(tool.Command) {
				t.Fatal("keyboard collapse retained command details")
			}
		})
	}
}

func TestTranscriptWorkingStatusMovesToNewestGroup(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	for i := range a.state.Sessions {
		if a.state.Sessions[i].ID == firstID {
			a.state.Sessions[i].Status = contracts.Working
		}
	}
	m := activityMessage(a)
	m.Streaming = true
	m.Blocks = []contracts.Block{
		m.Blocks[0], {ID: "note", Kind: "text", Text: "Inspecting callers next."},
		{ID: "cmd", Kind: "tool", Tool: &contracts.ToolCall{
			ID: "cmd", Kind: contracts.ToolExec, Summary: "Check callers", Status: "running",
		}},
	}
	a.state.Messages[m.SessionID] = []contracts.Message{m}
	a.state.Runs = []contracts.Run{{ID: m.TurnID, SessionID: m.SessionID, Status: contracts.RunStatusRunning}}
	tt := transcriptTester(t, a, &m, 760, 600, false)
	if countExactLabels(tt.Texts(), "Check callers…") != 1 || !tt.HasText("Activity: Thought process") {
		t.Fatalf("status did not move to the newest group: %v", tt.Texts())
	}
	if err := tt.Click(activityLabel(t, a, m.SessionID) + ": Check callers…"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Check callers") || tt.HasText(reasoningPreview(m.Blocks[0].Text, false)) {
		t.Fatal("live header did not toggle only the newest group")
	}
}

func TestTranscriptCompactLiveNeverAutoOpensThought(t *testing.T) {
	a := testApp(t)
	a.state.Settings.General.CompactMode = true
	a.state.Settings.General.AutoExpandToolGroups = true
	m := activityMessage(a)
	m.Blocks = m.Blocks[:1]
	m.Streaming = true
	tt := transcriptTester(t, a, &m, 760, 700, false)
	summary := contracts.SummarizeActivity(m.Blocks).Label()
	if _, exists := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); exists {
		t.Fatal("compact group automatically opened")
	}
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	if _, exists := tt.Find("Activity detail"); !tt.HasText("Thought process") || exists {
		t.Fatal("compact live thought automatically opened its detail")
	}
	if err := clickAccessible(tt, ui.RoleDisclosure, "Thought process"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("I’ll read the layout contract") {
		t.Fatal("manual compact thought expansion failed")
	}
}

func TestTranscriptAutoExpandToolGroups(t *testing.T) {
	for _, manual := range []bool{false, true} {
		a := testApp(t)
		a.state.Settings.General.AutoExpandToolGroups = true
		m := activityMessage(a)
		m.Blocks = m.Blocks[:1]
		m.Streaming = true
		tt, update := transcriptTesterWithUpdates(t, a, &m, 760, 700, false)
		const liveRow = "Thought process"
		if _, found := tt.AccessByRole(ui.RoleDisclosure, liveRow); !found {
			t.Fatal("enabled setting did not open the current group")
		}
		if manual {
			header := "Activity: " + contracts.SummarizeActivity(m.Blocks).Label()
			if err := tt.Click(header); err != nil {
				t.Fatal(err)
			}
			if _, found := tt.AccessByRole(ui.RoleDisclosure, liveRow); found {
				t.Fatal("automatic expansion overrode manual close")
			}
			if err := tt.Click(header); err != nil {
				t.Fatal(err)
			}
		}
		m.Streaming = false
		update()
		if _, shown := tt.AccessByRole(ui.RoleDisclosure, "Thought process"); shown != manual {
			t.Fatalf("settled group visible = %t, manually opened = %t", shown, manual)
		}
	}
}

// A read names the file it opened and how much of it it returned; it never
// expands into the file's text, and the file name opens the tab instead.
func TestTranscriptReadRowStaysFlatAndSummarizesItsLines(t *testing.T) {
	a := fileProjectApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	m := activityMessage(a)
	groupID := m.ID + ":activity:" + m.Blocks[0].ID
	a.rememberActivityFold(groupID, true)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	row, ok := tt.Find("Read: README.md")
	if !ok || row.H != 32 {
		t.Fatalf("read row geometry: %+v", row)
	}
	if !tt.HasText("80 lines") {
		t.Fatalf("read row does not state its line window: %v", tt.Texts())
	}
	if tt.HasText("A native desktop workspace.") {
		t.Fatal("read row rendered its file content while collapsed")
	}
	if err := tt.Click("Read: README.md"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("A native desktop workspace.") || tt.HasText("Activity detail") {
		t.Fatal("clicking the read row expanded its output")
	}
	if a.workspace.TabCount() != 0 {
		t.Fatal("clicking the row body opened a file the row does not name")
	}
	if err := tt.Click("Open file: README.md"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.ActiveKind() != "file" || a.workspace.TabCount() != 1 {
		t.Fatal("read file name did not open the file in a tab")
	}
	if tt.HasText("# Fieldnotes") {
		t.Fatal("opening the read file also changed the transcript row")
	}
}

// A read whose file is not in the index still opens the file through the
// source conversation, which is how remote and outside-project paths work.
func TestTranscriptReadRowOpensLinkedFileOutsideTheIndex(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	m.Blocks[1].Tool.Path = "docs/absent-from-index.md"
	m.Blocks[1].Tool.ReadLines = 3
	groupID := m.ID + ":activity:" + m.Blocks[0].ID
	a.rememberActivityFold(groupID, true)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	if err := tt.Click("Open file: docs/absent-from-index.md"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("80 lines") && !tt.HasText("3 lines") {
		t.Fatalf("read row lost its line window: %v", tt.Texts())
	}
	if a.workspace.TabCount() != 0 {
		t.Fatal("an unavailable linked file opened a tab")
	}
}

func TestTranscriptCopyContainsReplyOnlyAndNoDefaultRetry(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	if tt.HasText("Retry response") {
		t.Fatal("completed source footer has no retry action")
	}
	if err := tt.Click("Copy message"); err != nil {
		t.Fatal(err)
	}
	if tt.Clipboard() != m.Blocks[len(m.Blocks)-1].Text {
		t.Fatalf("copy included work record: %q", tt.Clipboard())
	}
}

func TestTranscriptSubagentOpensSideTabAndPreservesCentralDraft(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	a.draft = "Keep this central draft"
	child := createSideSession(t, a)
	a.state.Messages[child.ID] = []contracts.Message{{ID: "review", SessionID: child.ID, Role: "assistant", Blocks: []contracts.Block{{ID: "review-text", Kind: "text", Text: "The schema version is 1."}}}}
	a.state.Messages[firstID] = []contracts.Message{{ID: "parent", SessionID: firstID, Role: "assistant", Blocks: []contracts.Block{
		{ID: "child", Kind: "subagent", Subagent: &contracts.Subagent{ID: "child", SessionID: child.ID, Name: "Schema reviewer", Task: "Check the schema fields", Status: "completed"}},
		{ID: "final", Kind: "text", Text: "The independent review is complete."},
	}}}
	a.workspace.Update(a.state)
	tt := ui.NewTester(a.View, 1320, 880)
	if err := tt.Click("Open agent: Schema reviewer (Completed)"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	if a.sessionID != firstID || a.draft != "Keep this central draft" || a.workspace.ActiveKind() != "session" {
		t.Fatal("agent link replaced the central conversation or draft")
	}
	if !tt.HasText("The schema version is 1.") {
		t.Fatal("side tab did not render the actual child transcript")
	}
}

func TestTranscriptSideFoldDoesNotChangeCentralFold(t *testing.T) {
	a := testApp(t)
	firstID := a.state.Sessions[0].ID
	a.selectSession(firstID)
	m := activityMessage(a)
	a.state.Messages[firstID] = []contracts.Message{m}
	a.workspace.Update(a.state)
	a.state.Settings.Appearance.ThinkingDisplay = "hidden"
	mainID := m.ID + ":activity:read"
	sideID := "side:" + firstID + ":" + mainID
	a.rememberActivityFold(mainID, true)
	a.workspace.OpenSession(firstID)
	tt := ui.NewTester(a.View, 1600, 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	count := func() int {
		n := 0
		for _, text := range tt.Texts() {
			if text == "Open file: README.md" {
				n++
			}
		}
		return n
	}
	if count() != 1 {
		t.Fatalf("side inherited main fold: %d Read rows", count())
	}
	summary := contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1])
	summary.Thoughts = 0
	label := "Activity: " + summary.Label()
	var headers []ui.Point
	for _, node := range tt.AccessAll() {
		if node.Name == label {
			point := node.Bounds.Center()
			if !slices.Contains(headers, point) {
				headers = append(headers, point)
			}
		}
	}
	if len(headers) != 2 {
		t.Fatalf("expected two activity headers, got %v", headers)
	}
	mainHeader, sideHeader := headers[0], headers[1]
	if mainHeader.X > sideHeader.X {
		mainHeader, sideHeader = sideHeader, mainHeader
	}
	tt.ClickAt(sideHeader)
	if count() != 2 {
		t.Fatalf("side did not use independent fold: %d Read rows", count())
	}
	tt.ClickAt(mainHeader)
	if count() != 1 {
		t.Fatalf("main close also closed side: %d Read rows", count())
	}
	if a.expanded["activity-open:"+mainID] || !a.expanded["activity-open:"+sideID] {
		t.Fatal("fold choices were not stored independently")
	}
}

func TestTranscriptAllThemesKeepGeometryAndFailureTint(t *testing.T) {
	for _, variant := range design.Themes() {
		t.Run(variant.ID, func(t *testing.T) {
			a := testApp(t)
			m := activityMessage(a)
			a.state.Settings.Appearance.ThemeID = variant.ID
			a.rememberActivityFold(m.ID+":activity:"+m.Blocks[0].ID, true)
			tt := transcriptTester(t, a, &m, 760, 900, variant.Appearance == "dark")
			row, ok := tt.Find("Run: go test ./internal/layout -run TestPanelGeometry -count=1")
			if !ok || row.H != 32 || row.W < 600 {
				t.Fatalf("row bounds %+v", row)
			}
			image := tt.Image()
			colored := 0
			for y := int(row.Y); y < int(row.Y+row.H); y++ {
				for x := int(row.X + 56); x < int(row.X+row.W); x++ {
					pixel := image.RGBAAt(x, y)
					if absByte(pixel.R, a.palette.Danger.R) < 6 && absByte(pixel.G, a.palette.Danger.G) < 6 && absByte(pixel.B, a.palette.Danger.B) < 6 {
						colored++
					}
				}
			}
			if colored < 8 {
				t.Fatalf("failed row did not paint its theme danger color; %d pixels", colored)
			}
		})
	}
}

func absByte(a, b byte) int { return max(int(a)-int(b), int(b)-int(a)) }

func TestTranscriptTreeRailHasNoDoubleAlphaSeams(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	a.rememberActivityFold(m.ID+":activity:"+m.Blocks[0].ID, true)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	image := tt.Image()
	header, _ := tt.Find("Activity: " + contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1]).Label())
	// Without a leading status glyph the tree starts below the header, never
	// through its text. All subsequent seams retain one ink contribution.
	if pixel := image.RGBAAt(int(header.X+activityTrunkX), 49); pixel.R != a.palette.Background.R {
		t.Fatalf("settled rail intrudes into the title: %+v", pixel)
	}
	ink := image.RGBAAt(int(header.X+activityTrunkX), 52)
	if ink.R == a.palette.Background.R {
		t.Fatal("tree trunk missing")
	}
	for _, y := range []int{50, 51, 52, 53, 58, 61, 62, 63, 64, 65, 68, 80, 84, 85} {
		pixel := image.RGBAAt(int(header.X+activityTrunkX), y)
		if pixel != ink {
			t.Fatalf("rail alpha seam at y=%d: %+v", y, pixel)
		}
	}
}

func TestTranscriptOutputSelectionSpansNativeLines(t *testing.T) {
	a := testApp(t)
	m := activityMessage(a)
	groupID := m.ID + ":activity:" + m.Blocks[0].ID
	a.rememberActivityFold(groupID, true)
	a.rememberActivityFold(groupID+":run-failed", true)
	tt := transcriptTester(t, a, &m, 760, 900, false)
	first, ok := tt.Find("--- FAIL: TestPanelGeometry")
	if !ok {
		t.Fatal("output not rendered")
	}
	last, ok := tt.Find("FAIL")
	if !ok {
		t.Fatal("last output not rendered")
	}
	tt.Press(ui.Point{X: first.X, Y: first.Y + first.H/2}, 0)
	tt.MoveTo(ui.Point{X: last.X + 40, Y: last.Y + last.H/2})
	tt.Release(ui.Point{X: last.X + 40, Y: last.Y + last.H/2})
	tt.Key(ui.Cmd, ui.KeyC)
	if !strings.Contains(tt.Clipboard(), "--- FAIL: TestPanelGeometry") || !strings.Contains(tt.Clipboard(), "sidebar width changed") || !strings.Contains(tt.Clipboard(), "FAIL") {
		t.Fatalf("multi-line output selection copied %q", tt.Clipboard())
	}
}

func TestTranscriptLogicalGeometryAtDesktopScales(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			a := testApp(t)
			m := activityMessage(a)
			a.rememberActivityFold(m.ID+":activity:"+m.Blocks[0].ID, true)
			tt := transcriptTester(t, a, &m, 600, 800, false)
			tt.SetScale(scale)
			row, ok := tt.Find("Read: README.md")
			if !ok || row.H != 32 {
				t.Fatalf("scaled row %+v", row)
			}
			label, _ := tt.Find("Read")
			if label.X-row.X != activityGutter+activityTextGap {
				t.Fatalf("scaled native gutter: %v", label.X-row.X)
			}
			// Click the flat row's gutter, away from its independent file
			// button; the row itself must not open a disclosure.
			tt.Press(ui.Point{X: row.X + activityTrunkX, Y: row.Y + row.H/2}, 0)
			tt.Release(ui.Point{X: row.X + activityTrunkX, Y: row.Y + row.H/2})
			if tt.HasText("A native desktop workspace.") {
				t.Fatal("read row opened its output instead of staying flat")
			}
		})
	}
}

func TestTranscriptOfficialFoldHonorsReducedMotionAndParks(t *testing.T) {
	a := testApp(t)
	a.palette = design.Palette("gcode", false)
	m := activityMessage(a)
	builds, paints := 0, 0
	tt := ui.NewTester(func() {
		c := ui.Current()
		builds++
		a.configureMotion()
		c.SetTheme(a.palette.UI())
		c.Root().Style(style.Background(a.palette.Background)).Draw(func(_ *ui.Painter, _ ui.Rect) { paints++ })
		a.prepareTranscriptMarkdown()
		ui.ScrollView().Style(style.Width(style.Fill), style.Height(style.Fill), style.Padding(24)).Children(func() { a.transcriptMessageForTest(m) })
	}, 760, 900)
	summary := contracts.SummarizeActivity(m.Blocks[:len(m.Blocks)-1]).Label()
	reply := m.Blocks[len(m.Blocks)-1].Text
	start, startOK := tt.Find(reply)
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	tt.MoveTo(ui.Point{X: 745, Y: 880})
	tt.Advance(activityFoldDuration / 4)
	mid, midOK := tt.Find(reply)
	tt.Advance(activityFoldDuration)
	end, endOK := tt.Find(reply)
	if !startOK || !midOK || !endOK || mid.Y <= start.Y || end.Y <= mid.Y {
		t.Fatalf("native fold did not animate to its final height: start=%+v middle=%+v end=%+v", start, mid, end)
	}
	tt.Advance(2 * time.Second)
	beforeBuild, beforePaint := builds, paints
	tt.Advance(3 * time.Second)
	if builds != beforeBuild || paints != beforePaint || tt.FrameRequested() {
		t.Fatal("settled transcript kept scheduling native frames")
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	closed, ok := tt.Find(reply)
	if !ok || closed.Y != start.Y {
		t.Fatalf("reduced motion did not collapse immediately: start=%+v closed=%+v", start, closed)
	}
	tt.MoveTo(ui.Point{X: 745, Y: 880})
	tt.Advance(time.Second)
	beforeBuild, beforePaint = builds, paints
	tt.Advance(3 * time.Second)
	if builds != beforeBuild || paints != beforePaint {
		t.Fatal("reduced-motion transcript did not park")
	}
}

// Opt-in implementation screenshots. These are evidence of this renderer only;
// they never become reference goldens or imply native GPUI pixel parity.
func TestTranscriptRenderEvidence(t *testing.T) {
	directory := os.Getenv("GCODE_TRANSCRIPT_EVIDENCE")
	if directory == "" {
		t.Skip("set GCODE_TRANSCRIPT_EVIDENCE for native-widget implementation PNGs")
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dark := range []bool{false, true} {
		for _, state := range []string{"collapsed", "expanded", "details", "compact", "live"} {
			a := testApp(t)
			m := activityMessage(a)
			groupID := m.ID + ":activity:" + m.Blocks[0].ID
			if state == "expanded" || state == "details" {
				a.rememberActivityFold(groupID, true)
			}
			if state == "details" {
				a.rememberActivityFold(groupID+":thought-1", true)
				a.rememberActivityFold(groupID+":run-failed", true)
			}
			if state == "compact" {
				a.state.Settings.General.CompactMode = true
			}
			if state == "live" {
				m.Streaming = true
				m.Blocks = m.Blocks[:1]
			}
			tt := transcriptTester(t, a, &m, 760, 900, dark)
			path := filepath.Join(directory, fmt.Sprintf("activity-%s-%s.png", state, map[bool]string{false: "light", true: "dark"}[dark]))
			f, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, tt.Image()); err != nil {
				f.Close()
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			if state == "expanded" || state == "collapsed" {
				tt.Close()
				a.dispatch(contracts.RenameDevice{ID: a.deviceID, Name: "本机"})
				a.dispatch(contracts.RenameProject{ID: a.projectID, Name: "桌面应用"})
				for i, title := range []string{"调整侧栏宽度", "整理快捷键"} {
					a.dispatch(contracts.UpdateSession{ID: a.state.Sessions[i].ID, Title: &title})
				}
				id := a.state.Sessions[0].ID
				a.state.Settings.General.Language = "zh-CN"
				a.state.Settings.Appearance.Mode = map[bool]string{false: "light", true: "dark"}[dark]
				a.state.Settings.Appearance.ThemeID = "gcode-" + a.state.Settings.Appearance.Mode
				a.saveSettings()
				a.selectSession(id)
				const prompt = "请检查侧栏缩放后宽度丢失的问题，修复后跑一次布局测试。"
				m.Blocks[len(m.Blocks)-1].Text = "侧栏现在会记住上次拖动后的宽度。窗口变窄时，只临时收起放不下的部分。\n\n**验证结果**\n\n- 切换面板后保留原来的宽度\n- 输入框焦点保持不变\n- 布局回归测试通过"
				a.state.Messages[id] = []contracts.Message{
					{ID: "audit-user", SessionID: id, Role: "user", Blocks: []contracts.Block{{ID: "audit-prompt", Kind: "text", Text: prompt}}}, m,
				}
				a.publishTranscriptUpdates()
				whole := ui.NewTester(a.View, 1320, 880)
				whole.SetLocale("zh-CN")
				whole.Advance(time.Second)
				if !whole.HasText(prompt) {
					t.Fatal("transcript evidence missed the visible user message")
				}
				path = filepath.Join(directory, fmt.Sprintf("desktop-%s-%s.png", state, map[bool]string{false: "light", true: "dark"}[dark]))
				f, err = os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = png.Encode(f, whole.Image()); err != nil {
					f.Close()
					t.Fatal(err)
				}
				if err = f.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
		a, _, child := sideViewTester(t)
		a.state.Settings.Appearance.Mode = map[bool]string{false: "light", true: "dark"}[dark]
		a.state.Settings.Appearance.ThemeID = ""
		a.sideComposer(child.ID).Draft = "Check the schema fields again"
		whole := ui.NewTester(a.View, 1320, 880)
		path := filepath.Join(directory, fmt.Sprintf("desktop-side-input-%s.png", map[bool]string{false: "light", true: "dark"}[dark]))
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, whole.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTranscriptCopyFeedback(t *testing.T) {
	message := contracts.Message{ID: "copy", Blocks: []contracts.Block{{Kind: "text", Text: "Reply"}}}
	tt := ui.NewTester(func() { transcriptCopyButton(message) }, 320, 160)
	initial, ok := tt.Find("Copy message")
	if !ok {
		t.Fatal("missing copy button")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if bounds, ok := tt.Find("Copied"); !ok || bounds != initial || tt.Clipboard() != "Reply" {
		t.Fatalf("copy result: bounds=%v found=%v clipboard=%q", bounds, ok, tt.Clipboard())
	}
	if got := tt.Announcements(); len(got) != 1 || got[0] != "Copied" {
		t.Fatalf("copy announcements: %v", got)
	}
	tt.Advance(1501 * time.Millisecond)
	if _, ok := tt.Find("Copy message"); !ok {
		t.Fatal("copy button did not reset")
	}
	tt.FailClipboard(fmt.Errorf("clipboard unavailable"))
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if _, ok := tt.Find("Copy failed. Try again."); !ok {
		t.Fatal("clipboard failure was not shown or keyboard focus was lost")
	}
}

// 活动行的读屏名字说明它做了什么；块编号是数据标识，不念给用户。
func TestActivityRowsNeverReadOutBlockIDs(t *testing.T) {
	a := testApp(t)
	const token = "151080446adf002f0ee65942"
	m := contracts.Message{ID: "identifiers", Role: "assistant", Streaming: true, Blocks: []contracts.Block{
		{ID: "thought-" + token, Kind: "reasoning", Text: "Checking the layout"},
		{ID: "call-" + token, Kind: "tool", Tool: &contracts.ToolCall{
			ID: "call-" + token, Kind: contracts.ToolTaskOutput, TaskID: "task-" + token,
			Status: "running", Args: `{"task_id":"task-` + token + `"}`,
		}},
	}}
	tt := transcriptTester(t, a, &m, 900, 700, false)
	summary := contracts.SummarizeActivity(m.Blocks).Label()
	if err := tt.Click("Activity: " + summary); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("Thought process") || !tt.HasText("Read task output") {
		t.Fatalf("activity rows are missing: %v", tt.Texts())
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, token) {
			t.Fatalf("an activity row reads out a block id: %q", text)
		}
	}
}

func TestTranscriptMainAndSideStartTogether(t *testing.T) {
	a := testApp(t)
	parent := a.state.Sessions[0].ID
	a.selectSession(parent)
	child := createSideSession(t, a)
	for id, label := range map[string]string{parent: "主对话", child.ID: "侧聊"} {
		a.state.Messages[id] = []contracts.Message{
			{ID: id + "-prompt", SessionID: id, Role: "user", Blocks: []contracts.Block{{ID: id + "-question", Kind: "text", Text: label + "问题"}}},
			{ID: id + "-reply", SessionID: id, Role: "assistant", Blocks: []contracts.Block{{ID: id + "-text", Kind: "text", Text: label + "答复"}}},
		}
	}
	a.workspace.Update(a.state)
	a.workspace.OpenSession(child.ID)
	tt := ui.NewTester(a.View, 1440, 880)
	defer tt.Close()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, scale := range []float32{1, 1.25, 2} {
		tt.SetScale(scale)
		tt.Advance(time.Second)
		for _, label := range []string{"问题", "答复"} {
			main, ok := tt.Find("主对话" + label)
			side, found := tt.Find("侧聊" + label)
			if !ok || !found || main.X >= side.X || math.Abs(float64(main.Y-side.Y)) > 1 {
				t.Errorf("%gx %s: main %+v, side %+v", scale, label, main, side)
			}
		}
	}
}

func TestTranscriptCodeOnGlass(t *testing.T) {
	for _, mode := range []string{"dark", "light"} {
		t.Run(mode, func(t *testing.T) {
			a := testApp(t)
			p := design.Palette("gcode-"+mode, mode == "dark")
			a.palette = p
			a.state.Settings.Appearance.Surface = "frosted"
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(p.UI())
				// Mount the transcript after the test window has its material.
				ui.Show(c.Vibrancy().Get, a.prepareTranscriptMarkdown)
			}, 600, 400)
			defer tt.Close()
			tt.SetVibrancy(true)
			fill := a.md.Theme.CodeBlockBackground
			for _, backdrop := range []style.Color{style.Hex("#000000"), style.Hex("#ffffff")} {
				page := design.Glass(p, "frosted", true).Over(backdrop)
				block := fill.Over(page)
				delta := int(block.R) - int(page.R)
				if !p.Dark {
					delta = -delta
				}
				if delta < 5 {
					t.Errorf("reply code lost its tint over glass: page %+v, block %+v", page, block)
				}
			}
			if a.userMD.Theme.CodeBlockBackground != p.TranscriptCodeSurface() {
				t.Fatal("user bubble code should keep its opaque fill")
			}
		})
	}
}
