package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestSemanticToolsRenderReadableActivity(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, language := range []string{"en", "zh-CN"} {
			for _, width := range []int{420, 900} {
				name := fmt.Sprintf("%s-dark-%t-%d", language, dark, width)
				t.Run(name, func(t *testing.T) {
					a := testApp(t, "default")
					a.palette = design.Palette("gcode", dark)
					a.state.Settings.General.Language = language
					cases := []struct {
						label, chinese, want string
						tool                 contracts.ToolCall
					}{
						{"Stop task", "停止任务", "go test ./...", contracts.ToolCall{
							Kind: contracts.ToolTaskStop, Name: "TaskStop", Summary: "后台校验",
							TaskID: "task-check", TaskStatus: "killed", Command: "go test ./...", Args: `{"task_id":"task-check"}`,
						}},
						{"Stop task", "停止任务", "", contracts.ToolCall{
							Kind: contracts.ToolTaskStop, Name: "TaskStop", Summary: "子任务",
							TaskID: "child-check", TaskStatus: "stopping", Args: `{"task_id":"child-check"}`,
						}},
						{"Use skill", "使用技能", "Review src", contracts.ToolCall{
							Kind: contracts.ToolSkill, Name: "Skill", Summary: "review-code", Command: "Review src",
							Args: `{"skill":"review-code","args":"Review src"}`, Output: "Skill instructions",
						}},
						{"Read goal", "读取目标", "核对工具展示", contracts.ToolCall{
							Kind: contracts.ToolGoalRead, Name: "goal_read", Summary: "核对工具展示", Args: `{}`,
							GoalSnapshot: &contracts.SessionGoal{
								Objective: "核对工具展示", Status: contracts.GoalActive, TokensUsed: 25,
								NextAction: "核对窄窗",
							},
						}},
						{"Create goal", "创建目标", "验证登录修复", contracts.ToolCall{
							Kind: contracts.ToolGoalCreate, Name: "goal_create", Summary: "验证登录修复",
							Args: `{"objective":"验证登录修复"}`,
						}},
						{"List directory", "列出目录", "README.md", contracts.ToolCall{
							Kind: contracts.ToolDirectory, Name: "ListDirectory", Summary: "src", Path: "/workspace/src",
							Args: `{"path":"src"}`, Output: "README.md\nmain.go",
						}},
						{"Read web page", "读取网页", "Documentation contents", contracts.ToolCall{
							Kind: contracts.ToolWebFetch, Name: "WebFetch", Summary: "https://example.test/docs",
							Args: `{"url":"https://example.test/docs"}`, Output: "Documentation contents",
						}},
						{"Search web", "搜索网页", "Documentation result", contracts.ToolCall{
							Kind: contracts.ToolWebSearch, Name: "WebSearch", Summary: "Go documentation",
							Args: `{"query":"Go documentation"}`, Output: "Documentation result",
						}},
						{"Call tool", "调用工具", "File contents", contracts.ToolCall{
							Kind: contracts.ToolMCP, Name: "mcp__files__read_text", Summary: "文件服务: 读取文本",
							Args: `{"path":"README.md"}`, Output: "File contents",
						}},
						{"Start agent", "启动智能体", "provider is unavailable", contracts.ToolCall{
							Kind: contracts.ToolAgent, Name: "Agent", Summary: "调查界面",
							Args:    `{"description":"调查界面","prompt":"Inspect controls"}`,
							IsError: true, Output: "provider is unavailable",
						}},
					}
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						c.DisableAnimations()
						// TODO(mygo 1.0): .Background(a.palette.Background) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
						c.Root().Style(s.Background(a.palette.Background))
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24)).Children(func() {
							for i, test := range cases {
								tool := test.tool
								tool.Status = "completed"
								id := fmt.Sprintf("semantic-%d", i)
								a.activityItem(id, contracts.Block{ID: id, Kind: "tool", Tool: &tool}, true, false, func() activityRowMotion { return activityRowMotion{settled: true} })
							}
						})
					}, float32(width), 1400)
					tt.SetLocale(language)
					for _, test := range cases {
						label := test.label
						if language == "zh-CN" {
							label = test.chinese
						}
						if err := tt.Click(label + ": " + test.tool.Summary); err != nil {
							t.Fatal(err)
						}
						if test.want != "" && !tt.HasText(test.want) {
							t.Fatalf("lost readable detail %q: %v", test.want, tt.Texts())
						}
					}
					stopped, requested := "Task status: Stopped", "Task status: Stop requested"
					if language == "zh-CN" {
						stopped, requested = "任务状态：已停止", "任务状态：已请求停止"
					}
					if !tt.HasText(stopped) || !tt.HasText(requested) {
						t.Fatal("stop request was confused with completed termination")
					}
					for _, text := range tt.Texts() {
						if strings.Contains(text, "mcp__") || strings.Contains(text, `"task_id"`) || strings.Contains(text, `"query"`) {
							t.Fatalf("raw tool identity or known parameters leaked: %q", text)
						}
					}
					if directory := os.Getenv("GCODE_TOOL_LABEL_EVIDENCE"); directory != "" {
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

func TestContextToolsRenderReadableActivity(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, language := range []string{"en", "zh-CN"} {
			for _, width := range []int{300, 900} {
				t.Run(fmt.Sprintf("%s-dark-%t-%d", language, dark, width), func(t *testing.T) {
					a := testApp(t, "default")
					a.palette = design.Palette("gcode", dark)
					cases := []struct{ name, english, chinese string }{
						{"ContextStatus", "View context status", "查看上下文状态"},
						{"CompressContext", "Compress context", "压缩上下文"},
						{"SearchContext", "Search context history", "搜索历史上下文"},
						{"DecompressContext", "Read archived context", "读取归档上下文"},
					}
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(a.palette.UI())
						c.DisableAnimations()
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							for _, test := range cases {
								tool := contracts.ToolCall{
									Kind: contracts.ToolUnknown, Name: test.name, Summary: test.name,
									Status: "completed", Args: `{}`, Output: "context result",
								}
								a.activityItem(test.name, contracts.Block{ID: test.name, Kind: "tool", Tool: &tool},
									false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
							}
						})
					}, float32(width), 600)
					tt.SetLocale(language)
					for _, test := range cases {
						label := test.english
						if language == "zh-CN" {
							label = test.chinese
						}
						if !tt.HasText(label) {
							t.Fatalf("incorrect context tool title %q: %v", label, tt.Texts())
						}
						_, detail, _ := activityTitle(contracts.Block{Kind: "tool", Tool: &contracts.ToolCall{
							Kind: contracts.ToolUnknown, Name: test.name, Summary: test.name,
						}})
						if detail != "" {
							t.Fatalf("raw tool name leaked into visible detail: %q", detail)
						}
						if err := tt.Click(label); err != nil {
							t.Fatal(err)
						}
					}
					tt.Advance(time.Second)
					if !tt.HasText("context result") {
						t.Fatal("context tool output is missing from expanded details")
					}
				})
			}
		}
	}
}

func TestGoalDetailShowsEmptyStateAndPreservesReadErrors(t *testing.T) {
	tool := contracts.ToolCall{Kind: contracts.ToolGoalRead, Name: "goal_read", Status: "completed", Args: `{}`}
	var source activityDetailSource
	ui.NewTester(func() {
		source = readableDetailSource(contracts.Block{Tool: &tool}, false)
	}, 1, 1)
	if source.command != "No active goal" || source.args != "" {
		t.Fatal("no-goal result still looks like protocol data")
	}
	tool.IsError, tool.Output = true, "cannot read goal"
	ui.NewTester(func() {
		source = readableDetailSource(contracts.Block{Tool: &tool}, false)
	}, 1, 1)
	if source.output != "cannot read goal" || source.args != "{}" {
		t.Fatal("failed read concealed its error or original parameters")
	}
}

// A cancelled tool call finished nothing, so its row says so without turning
// the whole row into a failure colour.
func TestInterruptedToolRowLabelsItsState(t *testing.T) {
	for _, language := range []string{"en", "zh-CN"} {
		for _, status := range []string{"interrupted", "completed"} {
			t.Run(language+"/"+status, func(t *testing.T) {
				a := testApp(t, "default")
				a.state.Settings.General.Language = language
				a.palette = design.Palette("gcode", true)
				tool := contracts.ToolCall{Kind: contracts.ToolEditFile, Status: status, Path: "/workspace/file.go"}
				block := contracts.Block{ID: "interrupted-row", Kind: "tool", Tool: &tool}
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					c.DisableAnimations()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						a.activityItem("interrupted-row", block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
					})
				}, 600, 200)
				tt.SetLocale(language)
				want := "Interrupted"
				if language == "zh-CN" {
					want = "已中断"
				}
				_, labelled := tt.Find(want)
				hasLabel := tt.HasText(want)
				if status == "interrupted" {
					if !labelled || !hasLabel {
						t.Fatalf("interrupted tool row missing its state label: %v", tt.Texts())
					}
					return
				}
				if labelled || hasLabel {
					t.Fatal("a completed tool row claimed to be interrupted")
				}
			})
		}
	}
	for _, dark := range []bool{false, true} {
		for _, width := range []int{360, 900} {
			t.Run(fmt.Sprintf("dark-%t-%d", dark, width), func(t *testing.T) {
				a := testApp(t, "default")
				a.palette = design.Palette("gcode", dark)
				tool := contracts.ToolCall{Kind: contracts.ToolEditFile, Status: "interrupted", Path: "/workspace/internal/a_very_long_file_name.go"}
				block := contracts.Block{ID: "interrupted-narrow", Kind: "tool", Tool: &tool}
				tt := ui.NewTester(func() {
					c := ui.Current()
					c.SetTheme(a.palette.UI())
					c.DisableAnimations()
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
						a.activityItem("interrupted-narrow", block, false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
					})
				}, float32(width), 120)
				label, ok := tt.Find("Interrupted")
				if !ok || label.X+label.W > float32(width) || label.H > activityRowHeight+1 {
					t.Fatalf("interrupted label left the row: %+v width=%d", label, width)
				}
			})
		}
	}
}

func TestEditActivityShowsPerCallLineCountsBesidePath(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{300, 900} {
			for _, kind := range []contracts.ToolKind{contracts.ToolEditFile, contracts.ToolWriteFile, contracts.ToolApplyPatch} {
				t.Run(fmt.Sprintf("%s-dark-%t-%d", kind, dark, width), func(t *testing.T) {
					a := testApp(t, "default")
					a.palette = design.Palette("gcode", dark)
					path := "/workspace/internal/a_very_long_conversation_metrics_filename.go"
					tool := contracts.ToolCall{Kind: kind, Status: "completed", Path: path,
						Args: `{"old_string":"raw edit parameters"}`, Output: "Edited /workspace/file.go",
						Diff: &contracts.Change{Additions: 12, Deletions: 1, OldContent: "before\n", NewContent: "after\n"}}
					block := contracts.Block{ID: "edit-count", Kind: "tool", Tool: &tool}
					snapshot := ui.NewSignal(&block)
					var ctx *ui.Context
					tt := ui.NewTester(func() {
						c := ui.Current()
						ctx = c
						c.SetTheme(a.palette.UI())
						c.SetMotion(ui.MotionReduced)
						ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
							ui.Dynamic(func() {
								a.activityItem("edit-row", *snapshot.Get(), false, false, func() activityRowMotion { return activityRowMotion{settled: true} })
							})
						})
					}, float32(width), 300)
					tt.SetLocale("zh-CN")
					added, addedOK := tt.Find("+12")
					deleted, deletedOK := tt.Find("-1")
					badge, badgeOK := tt.Find("打开文件：" + path)
					if !addedOK || !deletedOK || !badgeOK {
						t.Fatalf("missing line counts or path: %v", tt.Texts())
					}
					if added.X < badge.X+badge.W || deleted.X < added.X+added.W || deleted.X+deleted.W > float32(width) ||
						added.Y != deleted.Y || added.Y < badge.Y || added.Y+added.H > badge.Y+badge.H {
						t.Fatalf("counts overlap or leave the row: path=%+v added=%+v deleted=%+v", badge, added, deleted)
					}
					label, _, _ := activityTitle(block)
					label = map[string]string{"Edit": "编辑", "Write": "写入", "Patch": "补丁"}[label]
					if err := tt.Click(label); err != nil {
						t.Fatal(err)
					}
					tt.Advance(time.Second)
					if _, ok := tt.Find("更改详情"); !ok || !tt.HasText("+12") || !tt.HasText("-1") {
						t.Fatal("expanding diff lost the change or header counts")
					}
					if tt.HasText("raw edit parameters") || tt.HasText("Edited /workspace/file.go") {
						t.Fatal("diff exposed raw tool parameters or output")
					}
					for _, state := range []struct {
						name, status string
						failed, diff bool
					}{
						{"running", "running", false, true},
						{"failed", "completed", true, true},
						{"missing diff", "completed", false, false},
					} {
						next := tool
						next.Status, next.IsError = state.status, state.failed
						if !state.diff {
							next.Diff = nil
						}
						updated := block
						updated.Tool = &next
						ctx.Post(func() { snapshot.Set(&updated) })
						tt.Frame()
						if tt.HasText("+12") || tt.HasText("-1") {
							t.Fatalf("%s exposed completed change counts", state.name)
						}
					}
				})
			}
		}
	}
}

func TestEditActivityFileBadgeStillOpensEditorWithoutExpandingDiff(t *testing.T) {
	a := testApp(t, "default")
	m := contracts.Message{ID: "edit-message", Role: "assistant", Blocks: []contracts.Block{
		{ID: "edit", Kind: "tool", Tool: &contracts.ToolCall{Kind: contracts.ToolEditFile, Path: "internal/layout.go", Status: "completed",
			Diff: &contracts.Change{Additions: 12, Deletions: 1, OldContent: "before\n", NewContent: "after\n"}}},
	}}
	a.rememberActivityFold(m.ID+":activity:edit", true)
	tt := transcriptTester(t, a, &m, 420, 400, false)
	if err := tt.Click("Open file: internal/layout.go"); err != nil {
		t.Fatal(err)
	}
	if a.workspace.ActiveKind() != "file" || a.workspace.TabCount() != 1 || tt.HasText("Activity diff") {
		t.Fatal("edit file badge did not open the file independently of its diff disclosure")
	}
}
