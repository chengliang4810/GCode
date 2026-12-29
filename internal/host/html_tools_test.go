package host

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session"
	"gcode/internal/transcript"
)

func TestHTMLRenderPublication(t *testing.T) {
	core, _, owner := linkedFileTestCore(t)
	turn := turn{live: sessionModel{core: core}, session: owner}
	t.Setenv("GCODE_CHROME", filepath.Join(t.TempDir(), "unavailable"))
	tools := turn.htmlTools(false)
	if len(tools) != 1 || tools[0].Definition().Name != "html_render" {
		t.Fatal("publishing must not require Chrome")
	}
	render := tools[0]
	req := model.Request{Tools: []model.Tool{render.Definition()}}
	session.Prompt{}.Apply(&req, "")
	if !strings.Contains(req.System, "html_render") || strings.Contains(req.System, "html_preview") {
		t.Fatal("instructions include unavailable tool")
	}
	for _, invalid := range []string{`{}`, `{"title":"A","html":"<b>ok</b>","path":"a.html"}`, `{"title":"A","preview_id":"other"}`, `{"title":"A","path":"../outside.html"}`, `{"title":"A","html":"<a>","height":-5}`, `{"title":"A","html":"<a>","url":"http://localhost"}`} {
		raw, err := agent.PrepareToolArguments(render.Definition(), []byte(invalid))
		if err == nil {
			_, err = render.Execute(t.Context(), owner.CWD, raw)
		}
		if err == nil {
			t.Fatalf("invalid input accepted: %s", invalid)
		}
	}
	target := model.Call{Name: "html_render", ID: "report", Arguments: `{"title":"销售    详情","html":"<article>数据</article>","height":235}`}
	raw, err := agent.PrepareToolArguments(render.Definition(), []byte(target.Arguments))
	if err != nil {
		t.Fatal(err)
	}
	output, err := render.Execute(t.Context(), owner.CWD, raw)
	if err != nil {
		t.Fatal(err)
	}
	msg := contracts.Message{ID: "msg", Role: "assistant"}
	session.ShowTool(&msg, session.NewToolCall(target, time.Now()), false)
	if msg.Blocks[0].Tool.Args != "" || msg.Blocks[0].Tool.Summary != "销售 详情" {
		t.Fatal("raw page entered tool details")
	}
	if !session.FinishTool(&msg, agent.ToolEnded{Call: target, Output: output.Text, Data: output.Data}, time.Now(), nil) {
		t.Fatal("tool did not complete")
	}
	for _, compact := range []bool{false, true} {
		rows := transcript.LayoutRows(msg, compact)
		if len(rows) != 1 || rows[0].Block == nil || rows[0].Block.Kind != "html-render" || rows[0].Block.Text != "销售 详情" {
			t.Fatalf("compact=%v: %+v", compact, rows)
		}
		file := rows[0].Block.Attachment
		if file == nil || file.Height != 235 {
			t.Fatal(file)
		}
		source, err := core.ReadResource(t.Context(), file.AssetRef)
		if err != nil || string(source) != "<article>数据</article>" {
			t.Fatal("read published HTML", err)
		}
	}
	msg.Blocks[0].Tool.IsError = true
	if rows := transcript.LayoutRows(msg, false); len(rows) != 1 || len(rows[0].Activity) != 1 {
		t.Fatal("failed tool created an executable page")
	}
}

func TestHTMLInterruptedPublicationReleasesUpload(t *testing.T) {
	core, _, owner := linkedFileTestCore(t)
	turn := turn{live: sessionModel{core: core}, session: owner}
	t.Setenv("GCODE_CHROME", filepath.Join(t.TempDir(), "unavailable"))
	render := turn.htmlTools(false)[0]
	result, err := render.Execute(t.Context(), owner.CWD, json.RawMessage(`{"title":"图表","html":"<div>42</div>"}`))
	if err != nil {
		t.Fatal(err)
	}
	file := result.Data.(contracts.Attachment)
	if err := turn.finishHTML(agent.ToolEnded{Err: context.Canceled}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := core.ReadResource(t.Context(), file.AssetRef); err == nil || turn.pendingHTML != "" {
		t.Fatal("an unpublished page retained its managed upload")
	}
}

func TestHTMLPreviewPublishesCheckedBytes(t *testing.T) {
	chrome := os.Getenv("GCODE_TEST_CFT")
	if chrome == "" {
		t.Skip("set GCODE_TEST_CFT for browser integration")
	}
	t.Setenv("GCODE_CHROME", chrome)
	core, dir, owner := linkedFileTestCore(t)
	owner.CWD = dir
	turn := turn{live: sessionModel{core: core}, session: owner}
	tools := turn.htmlTools(true)
	if len(tools) != 2 {
		t.Fatal("no browser preview")
	}
	const page = `<!doctype html><main style="height:312px">检查后发布</main>`
	path := filepath.Join(dir, "report.html")
	if err := os.WriteFile(path, []byte(page), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := tools[0].Execute(t.Context(), dir, json.RawMessage(`{"path":"report.html","width":375,"dark":true}`))
	if err != nil || !strings.Contains(result.Text, "contentHeight=312") || len(result.Images) != 1 || result.Images[0].Width != 375 || result.Images[0].Height != 312 || result.Data != nil {
		t.Fatalf("%s %v", result.Text, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	id := strings.TrimPrefix(strings.Fields(result.Text)[0], "preview_id=")
	input, _ := json.Marshal(map[string]string{"title": "报表", "preview_id": id})
	saved, err := tools[1].Execute(t.Context(), dir, input)
	if err != nil {
		t.Fatal(err)
	}
	ref := saved.Data.(contracts.Attachment)
	source, err := core.ReadResource(t.Context(), ref.AssetRef)
	if err != nil || string(source) != page || ref.Height != 312 {
		t.Fatal("preview did not match publication", err)
	}
	other := turn.htmlTools(false)
	if _, err := other[1].Execute(t.Context(), dir, input); err == nil {
		t.Fatal("preview leaked into another tool set")
	}
}
