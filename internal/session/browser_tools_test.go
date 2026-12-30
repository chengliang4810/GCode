package session

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/i18n"
	"gcode/internal/model"
	"gcode/internal/transcript"
)

func TestBrowserPromptOnlyWhenAvailable(t *testing.T) {
	var p Prompt
	req := model.Request{}
	p.Apply(&req, "")
	if strings.Contains(req.System, "<browser>") {
		t.Fatal("advertised unavailable tools")
	}
	req.Tools = []model.Tool{{Name: "browser_read"}, {Name: "browser_eval"}}
	p.Apply(&req, "")
	if strings.Count(req.System, "<browser>") != 1 || !strings.Contains(req.System, "isolated temporary tab") || !strings.Contains(req.System, "local development") {
		t.Fatal("browser scope missing")
	}
}

func TestBrowserHistoryOmitsPrivatePayloads(t *testing.T) {
	live := []model.Message{
		{Role: "assistant", Calls: []model.Call{
			{ID: "a", Name: "browser_eval", Arguments: `{"code":"private expression"}`},
			{ID: "b", Name: "browser_screenshot", Arguments: "{}"},
			{ID: "c", Name: "read", Arguments: `{"path":"keep"}`},
		}},
		{Role: "tool", CallID: "a", Text: "private page", IsError: true},
		{Role: "tool", CallID: "b", Images: []model.Image{{Data: "private pixels"}}},
		{Role: "tool", CallID: "c", Text: "keep"},
	}
	var journal Transcript
	for _, m := range live {
		journal.Append(m)
	}
	journal.SetCompactedContext(live)
	for _, messages := range [][]model.Message{journal.History, journal.Context} {
		data, err := json.Marshal(messages)
		if err != nil || strings.Contains(string(data), "private") || !messages[1].IsError || messages[3].Text != "keep" || messages[0].Calls[2] != live[0].Calls[2] {
			t.Fatal("incorrect browser journal projection")
		}
	}
	if !strings.Contains(live[0].Calls[0].Arguments, "private") || len(live[2].Images) != 1 {
		t.Fatal("mutated active model history")
	}
}

func TestBrowserActivitySummaries(t *testing.T) {
	var m contracts.Message
	for _, name := range contracts.BrowserToolNames() {
		call := model.Call{ID: name, Name: name, Arguments: `{"action":"open","mode":"text","url":"https://private@example.test/private?q=private","text":"private","code":"private"}`}
		if name == "browser_interact" {
			call.Arguments = `{"action":"type","selector":"#input","text":"private"}`
		}
		tool := NewToolCall(call, time.Now())
		ShowTool(&m, tool, false)
		ended := agent.ToolEnded{Call: call, Output: "private page output"}
		if name == "browser_screenshot" {
			ended.Data = contracts.Attachment{Name: "screenshot.png", Width: 200}
		} else if name == "browser_interact" {
			ended.Err = errors.New("private input")
		}
		if !FinishTool(&m, ended, time.Now(), nil) {
			t.Fatal(name)
		}
		block := m.Blocks[len(m.Blocks)-1]
		if (block.Attachment != nil) != (name == "browser_screenshot") || tool.Kind != contracts.ToolBrowser || tool.Args != "" || tool.Output != "" {
			t.Fatal(name)
		}
		row, ok := transcript.RowOf(block, false, "zh-CN")
		if !ok || row.Label == "Browser" || i18n.In("zh-CN", row.Label) == row.Label || row.Body == "" {
			t.Fatalf("missing localized browser action for %s", name)
		}
		if name == "browser_navigate" && row.Detail != "example.test" {
			t.Fatal("expected host only")
		}
	}
	data, err := json.Marshal(m)
	if err != nil || strings.Contains(string(data), "private") {
		t.Fatal("private activity payload")
	}
	s := contracts.SummarizeActivity(m.Blocks)
	if s.BrowserActions != len(m.Blocks) || s.Other != 0 || s.Failed != 1 || !strings.Contains(transcript.SummaryLabel("zh-CN", s), "浏览器") || !strings.Contains(s.Label(), "browser actions") {
		t.Fatal(s)
	}
}
