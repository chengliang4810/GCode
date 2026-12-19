package plan

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func TestPlanParserKeepsReplyAndOnlyAcceptsCompleteMarkdown(t *testing.T) {
	const block = "<proposed_plan>\r\n# 方案\r\n\r\n1. 编译\r\n</proposed_plan>\r\n"
	reply := "开头\n" + block + "结尾"
	parsed, err := parse(reply)
	plan, visible := parsed.markdown, parsed.visible(reply, 0)
	if err != nil || plan != "# 方案\r\n\r\n1. 编译\n" || visible != "开头\n# 方案\r\n\r\n1. 编译\r\n结尾" {
		t.Fatalf("plan=%q display=%q err=%v", plan, visible, err)
	}
	for _, reply := range []string{"普通探索", " 使用 <proposed_plan> 展示", "~~~md\n" + block + "~~~\n", "\x60\x60\x60\n" + block + "\x60\x60\x60"} {
		parsed, err := parse(reply)
		plan, visible := parsed.markdown, parsed.visible(reply, 0)
		if err != nil || plan != "" || visible != reply {
			t.Fatalf("unexpected proposal in %q", reply)
		}
	}
	for _, bad := range []string{block + block, "<proposed_plan>\n\n</proposed_plan>", "<proposed_plan>\n# missing end", "</proposed_plan>", "<proposed_plan>\n" + strings.Repeat("x", contracts.MaxPlanBytes) + "\n</proposed_plan>"} {
		if _, err := parse(bad); err == nil {
			t.Fatal("accepted an incomplete or oversized plan")
		}
	}
}

func TestPlanStorageAndProjectExport(t *testing.T) {
	private, project := t.TempDir(), t.TempDir()
	root, err := os.OpenRoot(private)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	session := contracts.Session{ID: "session-1", ProjectID: "project-1"}
	first, err := Save(root, session, "# 方案\n- 核对\n")
	if err != nil {
		t.Fatal(err)
	}
	second, err := Save(root, session, "# 方案\n- 核对\n- 执行测试\n")
	if err != nil || second.Path == first.Path {
		t.Fatalf("second version %q: %v", second.Path, err)
	}
	for _, doc := range []contracts.PlanDocument{first, second} {
		session.PlanID = doc.ID
		result, err := Read(root, session)
		if err != nil || result != doc || filepath.Dir(result.Path) != private {
			t.Fatalf("read=%+v err=%v", result, err)
		}
	}
	if err = os.Mkdir(filepath.Join(project, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	target, err := Export(project, "docs/plan.md", second.Markdown)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != second.Markdown {
		t.Fatalf("export=%q err=%v", data, err)
	}
	for _, name := range []string{"docs/plan.md", "../outside.md", "plan.go", ".md", filepath.Join(private, "outside.md"), "bad:stream.md"} {
		if _, err := Export(project, name, "write"); err == nil {
			t.Fatalf("unsafe export %q", name)
		}
	}
	data, err = os.ReadFile(target)
	if err != nil || string(data) != second.Markdown {
		t.Fatal("overwrote an existing plan")
	}
	if err = os.WriteFile(second.Path, []byte("changed outside the app"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(root, session); !errors.Is(err, contracts.ErrPlanChanged) {
		t.Fatalf("modified plan accepted: %v", err)
	}
	if err := RemoveSaved(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first.Path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("saved proposal left behind: %v", err)
	}
	if data, err := os.ReadFile(second.Path); err != nil || string(data) != "changed outside the app" {
		t.Fatal("removed a file modified outside the app")
	}
	for _, invalid := range []string{"", "  ", "\x00", "\xff", strings.Repeat("x", contracts.MaxPlanBytes+1)} {
		if _, err := Save(root, session, invalid); err == nil {
			t.Fatal("accepted an invalid edit")
		}
	}
	session.ProjectID = "../unowned"
	if _, err := Save(root, session, "# unsafe"); err == nil {
		t.Fatal("project escaped plan storage")
	}
}

func TestPlanExportConfinesParentLinks(t *testing.T) {
	project, external := t.TempDir(), t.TempDir()
	if err := os.Symlink(external, filepath.Join(project, "linked")); err != nil {
		t.Skip(err)
	}
	if _, err := Export(project, "linked/plan.md", "# user approved"); err == nil {
		t.Fatal("wrote outside project")
	}
	if _, err := os.Stat(filepath.Join(external, "plan.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("external file: %v", err)
	}
}

func TestPlanSpanningTextBlocksPreservesToolOrder(t *testing.T) {
	messages := []contracts.Message{{TurnID: "revision", Role: "assistant", Blocks: []contracts.Block{
		{Kind: "text", Text: "before\n"},
		{Kind: "tool", ID: "read"},
		{Kind: "text", Text: "<propos"},
		{Kind: "text", Text: "ed_plan>\n# Steps\n</proposed_"},
		{Kind: "text", Text: "plan>\n"},
		{Kind: "text", Text: "after"},
	}}}
	proposal, err := FromTurn(messages, "revision")
	if err != nil || proposal.Markdown != "# Steps\n" {
		t.Fatal(proposal.Markdown, err)
	}
	if messages[0].Blocks[2].Text != "<propos" {
		t.Fatal("prematurely updated the reply")
	}
	proposal.Present()
	b := messages[0].Blocks
	if b[0].Text != "before\n" || b[1].ID != "read" || b[2].Text != "" || b[3].Text != "# Steps\n" || b[4].Text != "" || b[5].Text != "after" {
		t.Fatal(b)
	}
}
