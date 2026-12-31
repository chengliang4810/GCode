package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/model"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestContextCapacityReferenceLayout(t *testing.T) {
	usage := contracts.ContextUsage{Tokens: footerNumber(329000), Window: footerNumber(1000000)}
	if got := footerContextSummary(usage, "zh-CN"); got != "33% · 32.9万 / 100万" {
		t.Fatal(got)
	}
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		a.state.Settings.General.Language = "zh-CN"
		tt := ui.NewTester(func() {
			c := ui.Current()
			a.palette = design.Palette("gcode", dark)
			c.SetTheme(a.palette.UI())
			c.Root().Style(s.Font("Geist"), s.FontSize(13), s.Background(a.palette.Background))
			ui.Column().Style(s.Width(360)).Children(func() {
				a.contextPanel(contracts.Session{}, func() contracts.ContextUsage { return usage }, ui.NewSignal(true))
			})
		}, 360, 100)
		tt.SetLocale("zh-CN")
		tt.Advance(time.Second)
		bar, ok := tt.Find("context-capacity-progress")
		if !ok || bar.W != 342 || bar.H != 6 {
			t.Fatalf("progress geometry: %+v", bar)
		}
		if dir := os.Getenv("GCODE_CONTEXT_EVIDENCE"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			name := "light.png"
			if dark {
				name = "dark.png"
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, tt.Image())
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestContextPanelRequestsAndSources(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := testApp(t)
		id := a.state.Sessions[0].ID
		a.selectSession(id)
		a.state.Settings.General.Language = "zh-CN"
		a.state.Settings.Appearance.Mode = "light"
		if dark {
			a.state.Settings.Appearance.Mode = "dark"
		}
		a.workspace.Update(a.state)
		a.state.ContextUsage[id] = contracts.ContextUsage{Tokens: footerNumber(18000), Window: footerNumber(1000000), Threshold: 983616, Model: "deepseek-v4.1-flash"}
		a.state.Runs = []contracts.Run{{ID: "run", SessionID: id, StartedAt: time.Now()}}
		total := contracts.ModelRequestTotals{Requests: 1, Input: 18000, Output: 28, CacheKnown: true, Cached: 720, Cost: model.Cost{Amount: .08}}
		row := contracts.RequestReading{Provider: "DeepSeek", HTTPStatus: 200, HistoryCount: 8, Stop: model.StopComplete, Model: "deepseek-v4.1-flash", TurnID: "run", Totals: total, InputKnown: true, OutputKnown: true, At: time.Date(2026, 12, 30, 12, 30, 30, 0, time.Local), Duration: 3456 * time.Millisecond}
		first := row
		first.Totals.Input = 16000
		first.TurnID = "earlier"
		first.Duration = time.Millisecond
		sum := total
		sum.Input += 16000
		sum.Output += 28
		sum.Requests++
		sum.Cost.Amount += .08
		sum.Cached += 720
		a.state.Metrics = map[string]contracts.ConversationMetrics{id: {Summary: contracts.ExecutionMetrics{Totals: sum}, Turns: map[string]contracts.ExecutionMetrics{"run": {Totals: total}}, Requests: []contracts.RequestReading{first, row}, Sources: []model.ContextSource{
			{Kind: "messages", Name: "user", Tokens: 7000}, {Kind: "messages", Name: "assistant", Tokens: 1400}, {Kind: "project", Name: "AGENTS.md", Tokens: 900}, {Kind: "tools", Name: "shell", Tokens: 800}, {Kind: "mcp", Name: "docs", Tokens: 700}, {Kind: "system", Name: "base.md", Tokens: 4000}, {Kind: "skills", Name: "listing", Tokens: 1000},
		}}}
		tt := ui.NewTester(func() {
			c := ui.Current()
			a.palette = design.Palette("gcode", dark)
			c.SetTheme(a.palette.UI())
			c.Root().Style(s.Font("Geist"), s.FontSize(13), s.Background(a.palette.Background), s.TextColor(a.palette.Text))
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16), s.Justify(s.End), s.Align(s.End)).Children(func() { a.composerUsage(a.currentSession(), &a.footerUsage, false) })
		}, 370, 690)
		tt.SetLocale("zh-CN")
		tt.Advance(time.Second)
		click := func(label string) {
			t.Helper()
			if err := tt.Click(label); err != nil {
				t.Fatalf("%s %v %v", label, err, tt.Texts())
			}
			tt.Advance(time.Second)
		}
		capture := func(name string) {
			dir := os.Getenv("GCODE_CONTEXT_EVIDENCE")
			if dir == "" {
				return
			}
			if dark {
				name += "-dark"
			}
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
		tt.Key(0, ui.KeyTab)
		tt.Key(0, ui.KeyEnter)
		tt.Advance(time.Second)
		capture("overview")
		for _, label := range []string{"本会话", "本轮任务", "上次请求", "缓存命中 4%", "2% · 1.8万 / 100万"} {
			if !tt.HasText(label) {
				t.Fatalf("%s missing %v", label, tt.Texts())
			}
		}
		click("详情")
		click("项目指令")
		if !tt.HasText("AGENTS.md") {
			t.Fatal(tt.Texts())
		}
		capture("sources")
		click("收起")

		tt.Resize(285, 416)
		tt.Advance(time.Second)
		capture("narrow")
		if !tt.HasText("本轮任务") {
			t.Fatal(tt.Texts())
		}
		tt.Resize(370, 690)
		tt.Advance(time.Second)
		click("每次请求")
		if a.footerUsage.contextVisible.Peek() || a.workspace.ActiveKind() != "requests" || !a.right {
			t.Fatal("request action did not switch to a separate workspace tab")
		}
		count := a.workspace.TabCount()
		a.workspace.OpenRequests(id)
		if a.workspace.TabCount() != count {
			t.Fatal("duplicate request tab")
		}
		tt = ui.NewTester(func() {
			c := ui.Current()
			c.SetTheme(a.palette.UI())
			c.Root().Style(s.Font("Geist"), s.FontSize(13), s.Background(a.palette.Background), s.TextColor(a.palette.Text))
			a.workspace.View()
		}, 420, 620)
		tt.SetLocale("zh-CN")
		tt.Advance(time.Second)
		click("#2 12:30:26")
		if !tt.HasText("+2000") {
			t.Fatal(tt.Texts())
		}
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		tt.Advance(time.Second)
		capture("requests")
		click("第 1 轮")
		if !tt.HasText("#1 12:30:29") {
			t.Fatal(tt.Texts())
		}
		tt.Resize(320, 500)
		tt.Advance(time.Second)
		capture("requests-narrow")
		tt = ui.NewTester(func() {
			c := ui.Current()
			theme := a.palette.UI()
			theme.FontSize = 16
			c.SetTheme(theme)
			c.Root().Style(s.Font("Geist"), s.FontSize(16), s.Background(a.palette.Background), s.TextColor(a.palette.Text))
			a.workspace.View()
		}, 320, 620)
		tt.SetLocale("zh-CN")
		tt.Advance(time.Second)
		click("#2 12:30:26")
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		tt.Advance(time.Second)
		capture("requests-large")
		if !tt.HasText("缓存读取") || !tt.HasText("+2000") {
			t.Fatal("large text lost request details")
		}
		a.workspace.SwitchSession("another")
		tt.Advance(time.Second)
		if a.workspace.ActiveKind() == "requests" || tt.HasText("+2000") {
			t.Fatal("another workspace retained requests")
		}
		a.workspace.SwitchSession(id)
		tt.Advance(time.Second)
		if a.workspace.ActiveKind() != "requests" {
			t.Fatal("workspace lost its requests tab")
		}
	}
}

func TestContextPanelCacheCoverageAndChange(t *testing.T) {
	a := testApp(t)
	total := contracts.ModelRequestTotals{Requests: 2, Input: 1000, Cached: 800, CacheKnown: true}
	if got := a.requestValues(total).hit; got != "80%" {
		t.Fatal(got)
	}
	total.CacheIncomplete = true
	if got := a.requestValues(total).hit; got != "—" {
		t.Fatal(got)
	}
	rows := []contracts.RequestReading{
		{InputKnown: true, TurnID: "a", Totals: total},
		{InputKnown: true, TurnID: "a", Summary: true},
		{InputKnown: true, TurnID: "a", Handoff: true},
		{InputKnown: true},
		{TurnID: "b", Failed: true},
		{InputKnown: true, TurnID: "b", Totals: contracts.ModelRequestTotals{Input: 100}},
	}
	if d, ok := requestChange(rows, 5); !ok || d != -900 {
		t.Fatal(d, ok)
	}
	for i := range 5 {
		if _, ok := requestChange(rows, i); ok {
			t.Fatalf("unexpected delta for %d", i)
		}
	}
}
