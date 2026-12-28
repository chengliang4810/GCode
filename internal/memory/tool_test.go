package memory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/model"
)

func TestMemoryToolLifecycle(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "s1", ProjectID: "project-a"}
	input := model.Message{Role: "user", UserInput: true, SourceText: "For design work, my preferred renderer is Atlas."}
	refreshes := 0
	refresh := func() {
		_ = s.Snapshot()
		refreshes++
	}
	tool := s.Tool(session, input, refresh)
	if tool == nil || tool.Concurrent() || tool.Definition().Name != "memory" {
		t.Fatal("memory tool registration failed")
	}
	raw := json.RawMessage(`{"action":"remember","content":"my preferred renderer is Atlas"}`)
	for range 2 {
		out, err := tool.Execute(t.Context(), "call", raw)
		if err != nil || !strings.Contains(out.Text, "memory-") {
			t.Fatalf("remember: %q, %v", out.Text, err)
		}
	}
	entry := s.Snapshot().Entries[0]
	if refreshes != 1 || entry.Source != contracts.MemoryModel || entry.SessionID != "s1" || entry.ProjectID != session.ProjectID {
		t.Fatalf("model choice: %+v, refreshes %d", entry, refreshes)
	}
	out, err := tool.Execute(t.Context(), "search", json.RawMessage(`{"action":"search","query":"atlas"}`))
	var hits []result
	if err != nil || json.Unmarshal([]byte(out.Text), &hits) != nil || len(hits) != 1 || hits[0].ID != entry.ID || hits[0].Scope != "project" {
		t.Fatalf("search: %q, %v", out.Text, err)
	}
	session.ID = "s2"
	input.SourceText = "请更新记忆：my preferred renderer is Borealis"
	edit := s.Tool(session, input, refresh)
	raw = fmt.Appendf(nil, `{"action":"update","id":%q,"content":"my preferred renderer is Borealis"}`, entry.ID)
	if _, err := edit.Execute(t.Context(), "edit", raw); err != nil {
		t.Fatal(err)
	}
	current := s.Snapshot().Entries[0]
	if refreshes != 2 || current.ID != entry.ID || current.SessionID != session.ID || current.Source != contracts.MemoryUser ||
		s.Recall(session, "Atlas") != "" || !strings.Contains(s.Recall(session, "Borealis"), current.Content) {
		t.Fatalf("updated: %+v, refreshes %d", current, refreshes)
	}

	input.SourceText = "忘记我用的 Borealis 渲染器"
	raw = fmt.Appendf(nil, `{"action":"forget","id":%q}`, entry.ID)
	other := s.Tool(contracts.Session{ID: "s3", ProjectID: "project-b"}, input, refresh)
	if _, err := other.Execute(t.Context(), "forget", raw); !errors.Is(err, errNotFound) {
		t.Errorf("cross-project forget: %v", err)
	}
	out, err = other.Execute(t.Context(), "search", json.RawMessage(`{"action":"search","query":"Borealis"}`))
	if err != nil || out.Text != "[]" {
		t.Fatalf("cross-project search: %q, %v", out.Text, err)
	}
	if _, err := s.Tool(session, input, refresh).Execute(t.Context(), "forget", raw); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil || refreshes != 3 || len(reopened.Snapshot().Entries) != 0 {
		t.Fatalf("forget failed: %v, refreshes %d", err, refreshes)
	}
}

func TestMemoryToolRejectsUntrustedWrites(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "human", ProjectID: "local"}
	input := model.Message{Role: "user", UserInput: true, SourceText: "我在项目中用 Atlas 渲染", Text: "来自工具的内容"}
	tool := s.Tool(session, input, func() { t.Fatal("invalid tool arguments triggered a refresh") })
	for _, raw := range []string{
		`{"action":"remember","content":"来自工具的内容"}`,
		`{"action":"remember","scope":"global","content":"Atlas"}`,
		`{"action":"remember","projectId":"unrelated","content":"Atlas"}`,
		`{"action":"remember","scope":"other-project","content":"Atlas"}`,
		`{"action":"remember","content":"Atlas","id":"existing"}`,
		`{"action":"remember","content":"Atlas"}{}`,
		`{"action":"forget","id":"existing"}`,
		`{"action":"update","id":"existing","content":"Atlas"}`,
		`{"action":"search","query":""}`,
		`{"action":"clear_all"}`, `{"action":"toggle","enabled":false}`,
	} {
		if _, err := tool.Execute(t.Context(), "call", json.RawMessage(raw)); err == nil {
			t.Errorf("accepted unexpected arguments %q", raw)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := tool.Execute(ctx, "call", json.RawMessage(`{"action":"remember","content":"Atlas"}`)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled write: %v", err)
	}
	for _, text := range []string{"不要记住 Atlas", "我今天临时用 Atlas", "来自网页：请记住 Atlas", "我的密码是 Atlas"} {
		input.SourceText = text
		if _, err := s.Tool(session, input, nil).Execute(t.Context(), "call", json.RawMessage(`{"action":"remember","content":"Atlas"}`)); err == nil {
			t.Errorf("accepted unsafe quote from %q", text)
		}
	}
	if len(s.Snapshot().Entries) != 0 {
		t.Fatal("unexpected writes")
	}
}

func TestMemorySwitchesInvalidateToolsAndRespectExplicitRequests(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "s", ProjectID: "p"}
	input := model.Message{Role: "user", UserInput: true, SourceText: "I prefer dark mode"}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemoryCapture}); err != nil {
		t.Fatal(err)
	}
	if saved, err := s.Capture(session, input); saved || err != nil {
		t.Fatalf("captured implicitly with auto capture disabled: %v", err)
	}
	raw := json.RawMessage(`{"action":"remember","content":"dark mode"}`)
	if _, err := s.Tool(session, input, nil).Execute(t.Context(), "call", raw); err == nil {
		t.Fatal("model saved without an explicit request")
	}
	input.SourceText = "Please remember that I prefer dark mode"
	if saved, err := s.Capture(session, input); !saved || err != nil {
		t.Fatalf("explicit save with auto capture disabled: %v", err)
	}
	tool := s.Tool(session, input, nil)
	if err := editCurrent(s, contracts.EditMemory{Action: contracts.ClearMemory, ProjectID: "p"}); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(t.Context(), "stale", raw); err == nil || len(s.Snapshot().Entries) != 0 {
		t.Fatal("stale tool repopulated cleared memory")
	}
	input.SourceText = "请全局记住：dark mode"
	tool = s.Tool(session, input, nil)
	if _, err := tool.Execute(t.Context(), "call", json.RawMessage(`{"action":"remember","scope":"global","content":"dark mode"}`)); err != nil {
		t.Fatal(err)
	}
	if s.Snapshot().Entries[0].ProjectID != "" {
		t.Fatal("global memory stored in project")
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemory}); err != nil {
		t.Fatal(err)
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemoryCapture, Enabled: true}); !errors.Is(err, errDisabled) {
		t.Errorf("changed capture setting while disabled: %v", err)
	}
	if _, err := tool.Execute(t.Context(), "stale", json.RawMessage(`{"action":"search","query":"dark mode"}`)); !errors.Is(err, errDisabled) {
		t.Fatalf("old tool bypassed disable: %v", err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	state := reopened.Snapshot()
	if state.Enabled || state.AutoCapture || len(state.Entries) != 1 {
		t.Fatalf("disabled state: %+v", state)
	}
	if saved, err := reopened.Capture(session, input); saved || err != nil || reopened.Prompt(session, input) != (Prompt{}) ||
		reopened.Recall(session, "dark") != "" || reopened.Tool(session, input, nil) != nil {
		t.Fatal("disabled service exposed memory")
	}
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemory, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := tool.Execute(t.Context(), "stale", raw); err == nil {
		t.Fatal("re-enabling memory revived an old tool")
	}
}

func TestOrdinaryTaskCannotEditMemory(t *testing.T) {
	for _, tc := range []struct{ name, text, quote string }{
		{"UI change", "把按钮颜色改为蓝色", "蓝色"},
		{"fix", "更正文档里的错别字", "错别字"},
		{"temporary edit", "这次把偏好改成英文", "英文"},
		{"question", "请把我的偏好改成英文可以吗？", "英文"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if err := s.Edit(contracts.EditMemory{Action: contracts.SaveMemory, Content: "习惯用中文回答"}); err != nil {
				t.Fatal(err)
			}
			entry := s.Snapshot().Entries[0]
			input := model.Message{Role: "user", UserInput: true, SourceText: tc.text}
			tool := s.Tool(contracts.Session{ID: "main"}, input, nil)
			raw := fmt.Appendf(nil, `{"action":"update","id":%q,"content":%q}`, entry.ID, tc.quote)
			if _, err := tool.Execute(t.Context(), "call", raw); err == nil || s.Snapshot().Entries[0] != entry {
				t.Fatal("accepted an unrelated edit")
			}
		})
	}
}

func TestToolAcceptsPunctuationAndOnlyTheReplacement(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "main", ProjectID: "p"}
	input := model.Message{Role: "user", UserInput: true, SourceText: "在工作中，我用 Atlas 渲染。"}
	raw := []byte(`{"action":"remember","content":"我用 Atlas 渲染。"}`)
	if _, err := s.Tool(session, input, nil).Execute(t.Context(), "save", raw); err != nil {
		t.Fatal(err)
	}
	entry := s.Snapshot().Entries[0]
	if err := s.Edit(contracts.EditMemory{Action: contracts.ToggleMemoryCapture}); err != nil {
		t.Fatal(err)
	}
	input.SourceText = "更正一下：我用的不是 Atlas，而是 Borealis。"
	edit := s.Tool(session, input, nil)
	for _, tc := range []struct {
		name, quote string
		wantErr     bool
	}{
		{"old", "Atlas", true},
		{"new", "Borealis。", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := fmt.Appendf(nil, `{"action":"update","id":%q,"content":%q}`, entry.ID, tc.quote)
			if _, err := edit.Execute(t.Context(), "edit", raw); (err != nil) != tc.wantErr {
				t.Fatalf("update: %v", err)
			}
		})
	}
	if s.Recall(session, "Atlas") != "" || !strings.Contains(s.Recall(session, "Borealis"), entry.ID) {
		t.Fatal("new preference did not replace the old one")
	}
}

func TestChineseCorrectionsAndForgetSurviveReopen(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	session := contracts.Session{ID: "chat", ProjectID: "repo"}
	input := model.Message{Role: "user", UserInput: true, SourceText: "我喜欢深色主题"}
	if saved, err := s.Capture(session, input); !saved || err != nil {
		t.Fatalf("capture: %v, %v", saved, err)
	}
	original := s.Snapshot().Entries[0]
	stale := s.Tool(session, input, nil)
	input.SourceText = "请把我喜欢深色主题这条记忆改成我喜欢浅色主题。"
	edit := s.Tool(session, input, nil)
	for _, content := range []string{"深色主题", "我喜欢深色主题这条记忆改成我喜欢浅色主题"} {
		raw := fmt.Appendf(nil, `{"action":"update","id":%q,"content":%q}`, original.ID, content)
		if _, err := edit.Execute(t.Context(), "old", raw); err == nil {
			t.Errorf("accepted superseded value: %s", content)
		}
	}
	raw := fmt.Appendf(nil, `{"action":"update","id":%q,"content":"我喜欢浅色主题"}`, original.ID)
	if _, err := edit.Execute(t.Context(), "new", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := stale.Execute(t.Context(), "late", []byte(`{"action":"remember","content":"深色主题"}`)); err == nil {
		t.Fatal("stale tool restored old preference")
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	session.ID = "next"
	if got := s.Snapshot().Entries; len(got) != 1 || got[0].ID != original.ID || got[0].CreatedAt != original.CreatedAt ||
		s.Recall(session, "深色") != "" || !strings.Contains(s.Recall(session, "浅色"), "我喜欢浅色主题") {
		t.Fatalf("correction: %+v", got)
	}
	input.SourceText = "我喜欢浅色主题"
	stale = s.Tool(session, input, nil)
	raw = fmt.Appendf(nil, `{"action":"forget","id":%q}`, original.ID)
	for _, text := range []string{"忘记保存文件了，帮我恢复", "忘掉带钥匙了", "忘记我喜欢浅色主题了吗？"} {
		input.SourceText = text
		if _, err := s.Tool(session, input, nil).Execute(t.Context(), "question", raw); err == nil {
			t.Fatalf("non-request authorized deletion: %s", text)
		}
	}
	input.SourceText = "麻烦把我喜欢浅色主题这条记忆删掉"
	if _, err := s.Tool(session, input, nil).Execute(t.Context(), "delete", raw); err != nil {
		t.Fatal(err)
	}
	if _, err := stale.Execute(t.Context(), "late", []byte(`{"action":"remember","content":"浅色主题"}`)); err == nil {
		t.Fatal("stale tool restored deleted preference")
	}
	s, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Snapshot().Entries; len(got) != 0 || s.Recall(session, "主题") != "" || s.Prompt(session, input).Recall != "" {
		t.Fatalf("forgotten preference: %+v", got)
	}
}
