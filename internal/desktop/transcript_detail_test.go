package desktop

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestTaskOutputDetailShowsTaskAndOutputInsteadOfJSON(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, language := range []string{"en", "zh-CN"} {
			for _, width := range []int{420, 900} {
				name := fmt.Sprintf("%s-dark-%t-%d", language, dark, width)
				t.Run(name, func(t *testing.T) {
					a := testApp(t)
					a.palette = design.Palette("gcode", dark)
					zero := 0
					block := contracts.Block{ID: "task-output", Kind: "tool", Tool: &contracts.ToolCall{
						ID: "task-output", Kind: contracts.ToolTaskOutput, Name: "TaskOutput",
						Summary: "Verify desktop controls", TaskID: "task-check", TaskStatus: "completed",
						Command: "go test ./internal/desktop", Status: "completed", ExitCode: &zero,
						Args:   `{"task_id":"task-check","block":true,"timeout":1000}`,
						Output: "ok  gcode/internal/desktop  16.803s\n",
					}}
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						c.DisableAnimations()
						c.Root().Style(s.Background(a.palette.Background))
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() {
							a.activityItem("task-row", block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
						})
					}, float32(width), 400)
					tt.SetLocale(language)
					label, status, exit := "Read task output", "Task status: Completed", "Exit code: 0"
					if language == "zh-CN" {
						label, status, exit = "读取任务输出", "任务状态：已完成", "退出码：0"
					}
					if err := tt.Click(label + ": Verify desktop controls"); err != nil {
						t.Fatal(err)
					}
					for _, text := range []string{label, status, exit, block.Tool.Command, strings.TrimSpace(block.Tool.Output)} {
						if !tt.HasText(text) {
							t.Fatalf("missing readable task content %q: %v", text, tt.Texts())
						}
					}
					for _, text := range tt.Texts() {
						if strings.Contains(text, `"task_id"`) || text == "TaskOutput" {
							t.Fatalf("internal protocol leaked into task detail: %q", text)
						}
					}
					if directory := os.Getenv("GCODE_TASK_OUTPUT_EVIDENCE"); directory != "" {
						if err := os.MkdirAll(directory, 0755); err != nil {
							t.Fatal(err)
						}
						file, err := os.Create(filepath.Join(directory, name+".png"))
						if err != nil {
							t.Fatal(err)
						}
						if err := png.Encode(file, tt.Image()); err != nil {
							file.Close()
							t.Fatal(err)
						}
						if err := file.Close(); err != nil {
							t.Fatal(err)
						}
					}
				})
			}
		}
	}
}

func TestMemoryActivityDetailHidesArgumentsAndResults(t *testing.T) {
	for _, tc := range []struct {
		locale, label, status string
		dark                  bool
		width                 float32
	}{
		{"en", "Search memories", "Completed", false, 900},
		{"zh-CN", "搜索记忆", "已完成", true, 360},
	} {
		t.Run(tc.locale, func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode", tc.dark)
			block := contracts.Block{ID: "lookup", Kind: "tool", Tool: &contracts.ToolCall{
				Kind: contracts.ToolMemory, Name: "memory", Status: "completed", Summary: "search",
				Args: `{"query":"private-query"}`, Output: `[{"id":"private-id","content":"private-content"}]`,
			}}
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				c.DisableAnimations()
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					a.activityItem(block.ID, block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
				})
			}, tc.width, 190)
			tt.SetLocale(tc.locale)
			if err := tt.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			if !tt.HasText(tc.status) || strings.Contains(strings.Join(tt.Texts(), " "), "private-") {
				t.Fatalf("memory detail must show only status: %v", tt.Texts())
			}
		})
	}
}

func TestTranscriptErrorPreservesOriginalProviderText(t *testing.T) {
	body := "Run failed: model request failed (HTTP 503)\n" +
		`{"message":"**upstream_error** <not markup> [request](req-42)","code":50301}` +
		"\n  # provider diagnostics  \n"
	lines := detailLines(activityDetailSource{kind: "error", text: body})
	var plain []string
	for _, line := range lines {
		var text strings.Builder
		for _, run := range line {
			if run.style != (thoughtStyle{}) {
				t.Fatal("provider error interpreted as markup")
			}
			text.WriteString(run.text)
		}
		plain = append(plain, text.String())
	}
	if strings.Join(plain, "\n") != body {
		t.Fatal("provider error text was rewritten")
	}
}

func TestTodoToolDetailRefreshesWhenMountedCallCompletes(t *testing.T) {
	a := testApp(t)
	a.selectSession(a.state.Sessions[0].ID)
	a.state.Settings.General.CompactMode = false
	a.state.Settings.Appearance.ReduceMotion = true
	message := func(status, itemStatus string) contracts.Message {
		block := contracts.Block{ID: "write", Kind: "tool", Tool: &contracts.ToolCall{
			ID: "write", Kind: contracts.ToolTodo, Name: "update_plan", Status: status, Summary: "Build",
			Args:     `{"plan":[{"step":"Build","status":"pending"}]}`,
			Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{{Text: "Build", Status: itemStatus}}}}}
		return contracts.Message{ID: "reply", SessionID: a.sessionID, Role: "assistant", Streaming: true, Blocks: []contracts.Block{block}}
	}
	initial := message("running", "pending")
	group := transcriptRows(initial, false)[0].ID
	a.rememberActivityFold(group, true)
	a.rememberActivityFold(group+":write", true)
	a.state.Messages[a.sessionID] = []contracts.Message{initial}
	tt := ui.NewTester(a.View, 1220, 780)
	if !strings.Contains(strings.Join(tt.Texts(), " "), `"plan"`) {
		t.Fatalf("running call did not show arguments: %v", tt.Texts())
	}
	for _, test := range []struct{ status, label string }{{"in_progress", "[~] Build"}, {"completed", "[x] Build"}} {
		a.state.Messages[a.sessionID] = []contracts.Message{message("completed", test.status)}
		a.state.Revision++
		a.publishTranscriptUpdates()
		tt.Frame()
		if !tt.HasText(test.label) || strings.Contains(strings.Join(tt.Texts(), " "), `"plan"`) {
			t.Fatalf("same-key activity did not refresh to %q: %v", test.label, tt.Texts())
		}
	}
}

func TestTodoToolDetailShowsCurrentStatusInsteadOfJSON(t *testing.T) {
	block := contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{
		Kind: contracts.ToolTodo, Status: "completed", Args: `{"plan":[]}`, Output: "Updated task list",
		Progress: &contracts.PlanProgress{Plan: []contracts.PlanStep{
			{Text: "Build", Status: "completed"}, {Text: "Verify", Status: "in_progress"}, {Text: "Deliver", Status: "pending"},
		}}}}
	var lines []string
	for _, line := range detailLines(detailSource(block, false)) {
		var text strings.Builder
		for _, run := range line {
			text.WriteString(run.text)
		}
		lines = append(lines, text.String())
	}
	if got := strings.Join(lines, "\n"); got != "[x] Build\n[~] Verify\n[ ] Deliver\n\nUpdated task list" {
		t.Fatalf("todo tool detail lost status or output: %q", got)
	}
	block.Tool.Output = "[x] Build\n[~] Verify\n[ ] Deliver\n\n1 completed, 1 in progress, 1 pending"
	lines = nil
	for _, line := range detailLines(detailSource(block, false)) {
		var text strings.Builder
		for _, run := range line {
			text.WriteString(run.text)
		}
		lines = append(lines, text.String())
	}
	if got := strings.Join(lines, "\n"); strings.Count(got, "[~] Verify") != 1 || !strings.Contains(got, "1 completed") {
		t.Fatal("todo detail duplicated the checklist or dropped its result:", got)
	}
	block.Tool.IsError = true
	if source := detailSource(block, false); source.todo || source.args != block.Tool.Args {
		t.Fatal("failed todo write concealed its original parameters")
	}
}

func TestTranscriptReasoningCollapsedUntilManualExpansion(t *testing.T) {
	a := testApp(t)
	m := contracts.Message{ID: "preview", Role: "assistant", Streaming: true, Blocks: []contracts.Block{
		{ID: "thought", Kind: "reasoning", Text: "First line\n\nLatest"},
	}}
	tt, update := transcriptTesterWithUpdates(t, a, &m, 760, 700, false)
	if err := tt.Click("Activity: " + contracts.SummarizeActivity(m.Blocks).Label()); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Latest") || tt.HasText("First line") {
		t.Fatal("collapsed reasoning exposed its text")
	}
	if err := clickAccessible(tt, ui.RoleDisclosure, "Thought process"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Activity detail"); !ok || !tt.HasText("First line") || !tt.HasText("Latest") {
		t.Fatal("manual expansion did not expose complete text")
	}
	m.Blocks[0].Text += " update"
	update()
	if !tt.HasText("Latest update") {
		t.Fatal("expanded reasoning did not receive the latest text")
	}
	m.Streaming = false
	update()
	if _, ok := tt.Find("Activity detail"); ok {
		t.Fatal("completion left the activity group open")
	}
	if err := tt.Click("Activity: " + contracts.SummarizeActivity(m.Blocks).Label()); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("Activity detail"); !ok {
		t.Fatal("reopening discarded the nested detail expansion")
	}

	if err := clickAccessible(tt, ui.RoleDisclosure, "Thought process"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("First line") || tt.HasText("Latest update") {
		t.Fatal("settled collapsed reasoning exposed content")
	}
}

func TestTranscriptDetailsScrollCompleteContentWithinTwentyFourLines(t *testing.T) {
	for _, kind := range []string{"reasoning", "text", "invocation", "output"} {
		t.Run(kind, func(t *testing.T) {
			a := testApp(t)
			a.palette = design.Palette("gcode", false)
			var content strings.Builder
			for i := 0; i < 100; i++ {
				fmt.Fprintf(&content, "record %03d  \n", i)
			}
			block := contracts.Block{Kind: kind, Text: content.String()}
			switch kind {
			case "invocation":
				block.Tool = &contracts.ToolCall{Command: content.String()}
			case "output":
				block.Tool = &contracts.ToolCall{Output: content.String()}
			}
			outer := ui.NewScrollState()
			var size float32
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(a.palette.UI())
				c.DisableAnimations()
				size = design.TextSize(design.TextBase)
				if block.Tool != nil {
					size = float32(a.state.Settings.Appearance.CodeFontSize)
				}
				ui.ScrollView().Key("outer").TrackScroll(outer).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
					a.activityDetail(block, false)
					ui.Text("After the detail")
					ui.Box().Style(s.Height(1200))
				})
			}, 420, 650)
			viewport, ok := tt.Find("Activity detail")
			if !ok || viewport.H != float32(activityDetailLines)*size*1.5 {
				t.Fatalf("unbounded detail: %+v", viewport)
			}
			below, _ := tt.Find("After the detail")
			if !tt.HasText("record 000") || tt.HasText("record 099") {
				t.Fatal("initial viewport is not virtualized from the start")
			}
			// Target the selectable row inside the list. Its container's
			// center may hit a child with its own text-selection handler.
			var firstRow string
			for _, text := range tt.Texts() {
				if strings.Contains(text, "record 000") {
					firstRow = text
					break
				}
			}
			if err := tt.Click(firstRow); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyEnd)
			if !tt.HasText("record 099") {
				t.Fatal("focused detail cannot reach its end with the keyboard")
			}
			tt.Key(0, ui.KeyHome)
			tt.Scroll(ui.Point{X: viewport.X + 20, Y: viewport.Y + 20}, 0, 10000)
			if !tt.HasText("record 099") {
				t.Fatalf("end of detail is inaccessible: %v", tt.Texts())
			}
			after, _ := tt.Find("After the detail")
			if outer.Y() != 0 || after.Y != below.Y {
				t.Fatal("scrolling detail moved the surrounding conversation")
			}
			tt.Frame()
			if !tt.HasText("record 099") {
				t.Fatal("detail scroll position was lost on render")
			}
		})
	}
}

func TestTranscriptQuestionAppearsOnlyAsQuestionCard(t *testing.T) {
	for _, compact := range []bool{false, true} {
		for _, streaming := range []bool{false, true} {
			m := contracts.Message{ID: "question", Role: "assistant", Streaming: streaming, Blocks: []contracts.Block{
				{ID: "ask", Kind: "tool", Tool: &contracts.ToolCall{ID: "ask", Name: "request_user_input"}},
				{ID: "input", Kind: "question", Question: &contracts.Question{ID: "input", Pages: []contracts.QuestionPage{{Question: "Choose", Header: "Choose"}}}},
			}}
			rows := transcriptRows(m, compact)
			if len(rows) != 1 || rows[0].Block.Question == nil {
				t.Fatalf("question is duplicated: compact=%t streaming=%t rows=%+v", compact, streaming, rows)
			}
			if summary := contracts.SummarizeActivity(m.Blocks); summary.ToolCalls != 0 {
				t.Fatalf("question counted as a tool: %+v", summary)
			}
		}
	}
}

func TestTranscriptFailedQuestionWithoutCardKeepsItsError(t *testing.T) {
	for _, test := range []struct{ name, args, output string }{
		{"invalid JSON", `{"title":`, "unexpected EOF"},
		{"empty title", `{"title":"","options":[]}`, "invalid question"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, compact := range []bool{false, true} {
				m := contracts.Message{ID: "failed-question", Role: "assistant", Blocks: []contracts.Block{
					{ID: "failed", Kind: "tool", Tool: &contracts.ToolCall{
						ID: "failed", Name: "request_user_input", Args: test.args, Status: "failed", IsError: true, Output: test.output,
					}},
				}}
				rows := transcriptRows(m, compact)
				if len(rows) != 1 || rows[0].Block.Kind != "error" || rows[0].Block.Text != test.output {
					t.Fatalf("failed question became invisible: %+v", rows)
				}
				if summary := contracts.SummarizeActivity(m.Blocks); summary.ToolCalls != 0 {
					t.Fatalf("question error counted as ordinary work: %+v", summary)
				}
				a := testApp(t)
				a.state.Settings.General.CompactMode = compact
				tt := transcriptTester(t, a, &m, 760, 700, false)
				if !tt.HasText(test.output) {
					t.Fatal("failed question detail did not render")
				}
			}
		})
	}
}

func TestTranscriptDetailViewportAdaptsToThemeWidthAndFont(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{360, 760} {
			for _, size := range []float32{12, 20} {
				t.Run(fmt.Sprintf("dark=%t/width=%d/font=%g", dark, width, size), func(t *testing.T) {
					a := testApp(t)
					a.palette = design.Palette("gcode", dark)
					a.state.Settings.Appearance.CodeFontSize = float64(size)
					for _, count := range []int{1, 25} {
						block := contracts.Block{Tool: &contracts.ToolCall{Output: strings.Repeat("界 long text\n", count)}}
						tt := ui.NewTester(func() {
							c := ui.Current()
							c.SetTheme(a.palette.UI())
							ui.Column().Style(s.Width(s.Fill)).Children(func() { a.activityDetail(block, false) })
						}, float32(width), 900)
						rect, ok := tt.Find("Activity detail")
						if !ok || rect.H != float32(min(count, 24))*size*1.5 {
							t.Fatalf("detail height ignores content/font: %+v", rect)
						}
						if rect.X+rect.W > float32(width)+1 {
							t.Fatalf("detail escaped narrow window: %+v", rect)
						}
					}
				})
			}
		}
	}
}

func TestTranscriptDiffUsesOneBoundedScrollingViewport(t *testing.T) {
	a := testApp(t)
	a.palette = design.Palette("gcode", false)
	var old, current strings.Builder
	for i := range 120 {
		fmt.Fprintf(&old, "old %03d\n", i)
		fmt.Fprintf(&current, "new %03d\n", i)
	}
	block := contracts.Block{Tool: &contracts.ToolCall{
		Command: "apply changes", Diff: &contracts.Change{OldContent: old.String(), NewContent: current.String()},
	}}
	outer := ui.NewScrollState()
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(a.palette.UI())
		ui.ScrollView().TrackScroll(outer).Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			a.activityDetail(block, false)
			ui.Text("Below diff")
			ui.Box().Style(s.Height(1000))
		})
	}, 420, 650)
	viewport, ok := tt.Find("Activity diff")
	maxHeight := float32(activityDetailLines*a.state.Settings.Appearance.CodeFontSize)*1.5 + 12
	if !ok || viewport.H > maxHeight {
		t.Fatalf("diff exceeds 24 lines including invocation: %+v", viewport)
	}
	before, _ := tt.Find("Below diff")
	pixels := append([]byte(nil), tt.Image().Pix...)
	tt.Scroll(ui.Point{X: viewport.X + 20, Y: viewport.Y + viewport.H/2}, 0, 10000)
	after, _ := tt.Find("Below diff")
	if bytes.Equal(pixels, tt.Image().Pix) {
		t.Fatal("diff cannot scroll to hidden content")
	}
	if outer.Y() != 0 || after.Y != before.Y {
		t.Fatal("diff scroll moved surrounding conversation")
	}
}

func TestTranscriptDetailPreservesWideOutputWithoutEllipsis(t *testing.T) {
	text := strings.Repeat("界", 9000)
	lines := detailLines(activityDetailSource{output: text})
	var restored strings.Builder
	for _, line := range lines {
		restored.WriteString(thoughtPlain(line))
	}
	if restored.String() != text {
		t.Fatal("long output characters were discarded")
	}
}

func TestTranscriptDetailKeepsAllArgumentsAlongsideReadableCommand(t *testing.T) {
	lines := detailLines(activityDetailSource{
		command: "go test ./...", args: `{"command":"go test ./...","timeout":60}`, output: "finished",
	})
	var text strings.Builder
	for _, line := range lines {
		text.WriteString(thoughtPlain(line))
	}
	for _, want := range []string{`"command": "go test ./..."`, `"timeout": 60`, "finished"} {
		if !strings.Contains(text.String(), want) {
			t.Fatalf("expanded invocation lost %q: %s", want, text.String())
		}
	}
}

func TestActivityDiffFillsViewportWidth(t *testing.T) {
	for _, width := range []int{420, 900, 1600} {
		for _, dark := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d-dark-%t", width, dark), func(t *testing.T) {
				a := testApp(t)
				a.palette = design.Palette("gcode", dark)
				block := contracts.Block{ID: "edit", Tool: &contracts.ToolCall{Kind: contracts.ToolEditFile, Status: "completed", Path: "file.go", Diff: &contracts.Change{OldContent: "old\n", NewContent: "new\n"}}}
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					c.DisableAnimations()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						a.activityItem("edit-row", block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
					})
				}, float32(width), 400)
				if err := tt.Click("Edit"); err != nil {
					t.Fatal(err)
				}
				viewport, ok := tt.Find("Activity diff")
				if !ok {
					t.Fatal("missing diff viewport")
				}
				view, ok := tt.Find("Change details")
				if !ok {
					t.Fatal("missing diff view")
				}
				if viewport.X+viewport.W < float32(width)-1 || view.X+view.W < viewport.X+viewport.W-16 {
					t.Fatalf("diff does not fill available width: viewport=%+v view=%+v width=%d", viewport, view, width)
				}
				block.Tool.Diff.OldContent = "old " + strings.Repeat("wide content ", 200) + "\n"
				block.Tool.Diff.NewContent = "new " + strings.Repeat("wide content ", 200) + "\n"
				tt.Frame()
				pixels := append([]byte(nil), tt.Image().Pix...)
				tt.Scroll(ui.Point{X: viewport.X + viewport.W/2, Y: viewport.Y + viewport.H/2}, 500, 0)
				if bytes.Equal(pixels, tt.Image().Pix) {
					t.Fatal("long diff lines cannot scroll horizontally")
				}

			})
		}
	}
}

func TestActivityDiffCollapsesDistantContext(t *testing.T) {
	a := testApp(t)
	var short float32
	for _, n := range []int{3, 100} {
		prefix := strings.Repeat("same before\n", n)
		suffix := strings.Repeat("same after\n", n)
		tt := ui.NewTester(func() {
			a.activityDiff(contracts.ToolCall{ID: "edit", Diff: &contracts.Change{
				OldContent: prefix + "old\n" + suffix,
				NewContent: prefix + "new\n" + suffix,
			}})
		}, 600, 500)
		tt.Frame()
		view, ok := tt.Find("Change details")
		if !ok || view.H <= 0 {
			t.Fatal("missing activity diff")
		}
		if n == 3 {
			short = view.H
		} else if view.H != short {
			t.Fatalf("distant unchanged lines or separators took space: %v vs %v", view.H, short)
		}
	}
}
