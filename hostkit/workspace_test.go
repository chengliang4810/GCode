package hostkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/session"
	"gcode/internal/storage"
)

func TestNativeWorkspace(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 25*time.Second)
	defer stop()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(err)
	core, err := host.Open(host.Options{Storage: store})
	must(err)
	defer core.Close()
	dir := t.TempDir()
	must(os.Mkdir(filepath.Join(dir, "src"), 0700))
	must(os.WriteFile(filepath.Join(dir, "src", "hello.txt"), []byte("你好 GCode"), 0600))
	must(core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Name: "project", Path: dir}}))
	s, err := core.Snapshot(ctx)
	must(err)
	project := s.Projects[0].ID
	must(core.CreateSession(ctx, contracts.CreateSession{ProjectID: project}))
	s, err = core.Snapshot(ctx)
	must(err)
	session := s.Sessions[0].ID
	devices, err := remote.OpenDevices(t.TempDir())
	must(err)
	code, _, err := devices.BootstrapCode()
	must(err)
	approved, token, err := devices.Pair(code, "test")
	must(err)
	devices.SetTerminalDevices(map[string]bool{approved.ID: true})
	handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
	must(err)
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	pin := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	address := server.URL + "#sha256=" + hex.EncodeToString(pin[:])
	saved, err := json.Marshal(credential{Address: address, Token: token})
	must(err)
	c, err := Connect("", "", "", "test", string(saved))
	must(err)
	defer c.Close()
	if c.DeviceID() != approved.ID {
		t.Fatal("the original device ID must also be available from a saved credential")
	}
	if _, err := c.OpenScreen(); err == nil || err.Error() != "这台电脑暂不支持远程桌面。" {
		t.Fatalf("unexpected mobile message for a headless host: %v", err)
	}
	listing, err := c.Files(project, "src")
	must(err)
	var result contracts.ProjectFilesResult
	must(json.Unmarshal(listing, &result))
	if len(result.Files) != 1 || result.Files[0].Path != "src/hello.txt" {
		t.Fatal(string(listing))
	}
	data, err := c.Preview(project, result.Files[0].Path)
	must(err)
	downloaded, err := c.Download(project, result.Files[0].Path)
	must(err)
	if string(downloaded) != string(data) {
		t.Fatal("download mismatch")
	}
	if _, err = c.Download(project, "../hello.txt"); err == nil {
		t.Fatal("download escaped root")
	}
	if string(data) != "你好 GCode" {
		t.Fatal(string(data))
	}
	if _, err = c.Preview(project, "../hello.txt"); err == nil {
		t.Fatal("path escape accepted")
	}
	must(c.Rename(session, "phone"))
	must(c.Pin(session, true))
	s, err = core.Snapshot(ctx)
	must(err)
	if !s.Sessions[0].Pinned || s.Sessions[0].Title != "phone" {
		t.Fatal("lost metadata")
	}
	_, err = c.History(session, "")
	must(err)
	must(c.CreateTerminal(project, session))
	s, err = c.client.Snapshot(ctx, session)
	must(err)
	if len(s.Terminals) != 1 {
		t.Fatal("missing terminal")
	}
	id := s.Terminals[0].ID
	term, err := c.Attach(id)
	must(err)
	defer term.Detach()
	must(term.Fit(95, 29))
	must(term.SendBytes([]byte("echo GCODE_MOBILE_ACTIVE\r")))
	received := make(chan error, 1)
	go func() {
		var output strings.Builder
		for !strings.Contains(output.String(), "GCODE_MOBILE_ACTIVE") {
			b, e := term.Receive()
			if e != nil {
				received <- e
				return
			}
			output.Write(b)
		}
		received <- nil
	}()
	select {
	case e := <-received:
		must(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	term.Detach()
	must(c.EndTerminal(id))
	must(c.CreateTerminal(project, ""))
	version := c.Watch("")
	ch := make(chan string, 1)
	go func() { ch <- c.Next(version) }()
	select {
	case raw := <-ch:
		var home view
		must(json.Unmarshal([]byte(raw), &home))
		if len(home.Terminals) != 1 {
			t.Fatalf("missing project terminal: %s", home.Error)
		}
		must(c.EndTerminal(home.Terminals[0].ID))
		listing, err = c.Files(project, "src")
		must(err)
		must(json.Unmarshal(listing, &result))
		fileID := result.Files[0].ID
		if fileID == "" {
			t.Fatal("project file not indexed")
		}
		document, err := c.OpenEditor(fileID, string(data))
		must(err)
		if document == "" || c.SaveFile(fileID, "", string(data), "overwrite") == nil {
			t.Fatal("editor without document identity")
		}
		must(c.SaveFile(fileID, document, string(data), "updated"))
		if c.SaveFile(fileID, document, string(data), "overwrite") == nil {
			t.Fatal("stale save")
		}
		if _, err := c.OpenEditor(fileID, string(data)); err == nil {
			t.Fatal("accepted stale preview")
		}
		must(c.RenameFile(fileID, "renamed.txt"))
		must(os.WriteFile(filepath.Join(dir, "src", "hello.txt"), []byte("updated"), 0600))
		must(c.CreateFile(project, "src", "child", true))
		if c.CreateFile(project, "src", "../escape", false) == nil {
			t.Fatal("invalid name")
		}
		updated, err := os.ReadFile(filepath.Join(dir, "src", "renamed.txt"))
		must(err)
		if string(updated) != "updated" {
			t.Fatal("wrong file data")
		}
		for {
			s, err := core.Snapshot(ctx)
			must(err)
			if slices.ContainsFunc(s.Files, func(f contracts.File) bool { return f.ID == fileID }) {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			case <-time.After(10 * time.Millisecond):
			}
		}
		must(c.SaveFile(fileID, document, "updated", "after rename"))
		for name, want := range map[string]string{"hello.txt": "updated", "renamed.txt": "after rename"} {
			got, err := os.ReadFile(filepath.Join(dir, "src", name))
			must(err)
			if string(got) != want {
				t.Fatalf("%s: %q, want %q", name, got, want)
			}
		}

	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	must(c.Archive(session, true))
	must(c.Archive(session, false))
	must(c.DeleteSession(session))
	s, err = core.Snapshot(ctx)
	must(err)
	for _, row := range s.Sessions {
		if row.ID == session {
			t.Fatal("session deleted from phone still exists on host")
		}
	}
	must(devices.Revoke(approved.ID))
	if _, err := c.OpenScreen(); err == nil || err.Error() != "配对已失效，请在电脑「远程访问」中重新配对。" {
		t.Fatalf("unexpected mobile message after unpairing: %v", err)
	}
}

func TestMobileTranscriptPreservesOrderAndHidesReasoning(t *testing.T) {
	v := view{}
	v.appendMessages([]contracts.Message{{ID: "m", Role: "assistant", Blocks: []contracts.Block{
		{Kind: "reasoning", Text: "private"},
		{Text: "before"},
		{Tool: &contracts.ToolCall{Name: "shell", Command: "date", Output: "result"}},
		{Text: "after"},
	}}}, false, false)
	b, err := json.Marshal(v)
	if err != nil || strings.Contains(string(b), "private") {
		t.Fatal("reasoning exposed")
	}
	if len(v.Messages) != 4 || v.Messages[0].Role != "activity" || v.Messages[1].Text != "before" || len(v.Messages[2].Activity) != 1 || v.Messages[2].Activity[0].Detail != "$ date\nresult" || v.Messages[3].Text != "after" {
		t.Fatalf("invalid message sequence: %+v", v.Messages)
	}
	ids := map[string]bool{}
	for _, m := range v.Messages {
		if ids[m.ID] {
			t.Fatal("duplicate list key")
		}
		ids[m.ID] = true
	}
}

func TestMobileSubagentCommunication(t *testing.T) {
	v := view{}
	v.appendMessages([]contracts.Message{{ID: "m", Role: "assistant", Blocks: []contracts.Block{
		{ID: "a", Kind: "tool", Tool: session.NewToolCall(model.Call{ID: "a", Name: "send_message", Arguments: `{"to":"child","summary":"询问进展","message":"审查进度如何？"}`}, time.Time{})},
		{ID: "b", Kind: "tool", Tool: session.NewToolCall(model.Call{ID: "b", Name: "send_message", Arguments: `{"summary":"已检查","message":"还在跑测试"}`}, time.Time{})},
		{ID: "c", Kind: "tool", Tool: &contracts.ToolCall{Name: "task_status", Summary: "审查", Status: "completed", TaskActivity: &contracts.TaskActivity{
			Status: "running", CurrentTool: "shell", LastReport: "已检查", ElapsedSeconds: 65,
		}}},
	}}}, false, false)
	if len(v.Messages) != 1 || len(v.Messages[0].Activity) != 3 {
		t.Fatalf("missing activity group: %+v", v.Messages)
	}
	steps := v.Messages[0].Activity
	if steps[0].Text != "向智能体发消息" || steps[0].Detail != "审查进度如何？" || steps[1].Text != "汇报进度" || steps[1].Detail != "还在跑测试" ||
		steps[2].Text != "查看任务状态" || !strings.Contains(steps[2].Detail, "当前工具：shell") || !strings.Contains(steps[2].Detail, "最近汇报：已检查") {
		t.Fatalf("mobile activity details: %+v", steps)
	}
}

func TestMobileSubagentIsNotNestedInActivityGroup(t *testing.T) {
	var v view
	message := contracts.Message{ID: "m", Role: "assistant", Blocks: []contracts.Block{
		{ID: "read", Tool: &contracts.ToolCall{Name: "read", Path: "a.go", Status: "completed"}},
		{ID: "agent", Subagent: &contracts.Subagent{Name: "Explore", Task: "检查代码", Status: "running"}},
		{ID: "shell", Tool: &contracts.ToolCall{Name: "shell", Summary: "运行测试", Status: "running"}},
	}}
	for _, compact := range []bool{false, true} {
		v = view{}
		v.appendMessages([]contracts.Message{message}, compact, false)
		if len(v.Messages) != 3 || v.Messages[0].Role != "activity" || v.Messages[1].Role != "agent" || v.Messages[2].Role != "activity" {
			t.Fatalf("compact=%t subagent was nested in mobile activity group: %+v", compact, v.Messages)
		}
	}
}

func TestMobileGroupResolvesToolUpdates(t *testing.T) {
	messages := []contracts.Message{{ID: "m", Role: "assistant", Streaming: true, Blocks: []contracts.Block{
		{ID: "a", Tool: &contracts.ToolCall{ID: "call", Name: "shell", Command: "date"}},
		{ID: "b", Tool: &contracts.ToolCall{ID: "call", Name: "shell", Command: "date", Output: "today"}},
		{ID: "c", Tool: &contracts.ToolCall{ID: "read", Name: "read", Path: "README.md"}},
	}}}
	var v view
	v.appendMessages(messages, false, true)
	if len(v.Messages) != 1 || len(v.Messages[0].Activity) != 2 || !v.Messages[0].Expanded || v.Messages[0].Text == "" || !strings.Contains(v.Messages[0].Activity[0].Detail, "today") {
		t.Fatalf("%+v", v.Messages)
	}
}

func TestMobileBrowserActions(t *testing.T) {
	for _, tc := range []struct {
		name, args, label, caption string
		openable                   bool
	}{
		{"browser_navigate", `{"action":"open","url":"https://example.test/private"}`, "打开网页", "example.test", true},
		{"browser_navigate", `{"action":"close"}`, "关闭标签页", "", false},
		{"browser_read", `{"mode":"dom"}`, "查看网页元素", "", true},
		{"browser_read", `{"mode":"console"}`, "读取浏览器控制台", "", true},
		{"browser_interact", `{"action":"type","selector":"#private","text":"private"}`, "填写网页字段", "", true},
	} {
		tool := session.NewToolCall(model.Call{ID: "call", Name: tc.name, Arguments: tc.args}, time.Time{})
		var v view
		v.appendMessages([]contracts.Message{{ID: "m", Role: "assistant", Blocks: []contracts.Block{{ID: "call", Kind: "tool", Tool: tool}}}}, false, false)
		if len(v.Messages) != 1 || len(v.Messages[0].Activity) != 1 {
			t.Fatalf("missing browser action for %s", tc.args)
		}
		step := v.Messages[0].Activity[0]
		if step.Text != tc.label || step.Caption != tc.caption || step.Glyph != "global" || step.Browser != tc.openable || v.Messages[0].Browser != tc.openable {
			t.Errorf("unexpected browser row for %s: %+v", tc.args, step)
		}
	}
}
