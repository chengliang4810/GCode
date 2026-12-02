package desktop

import (
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestWorkflowArtifactPaneRendersMarkdown(t *testing.T) {
	a := workflowCardApp(t)
	run := &a.state.WorkflowRuns[0]
	run.Artifacts = []contracts.WorkflowArtifact{{
		ID: "report", Name: "Report",
		Kind: contracts.WorkflowArtifactText, ContentType: workflow.ContentTypeMarkdown,
		Content: "# Overview\n\n| Topic | Status |\n| --- | --- |\n| Review | Ready |",
	}}
	key := run.ID + "/" + run.Artifacts[0].Name
	tt := ui.NewTester(func(c *ui.Context) { a.workflowArtifactView(c, key) }, 640, 480)
	tt.Frame()
	for _, label := range []string{"Report", "Overview", "Topic", "Ready"} {
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing rendered %q: %v", label, tt.Texts())
		}
	}
	if tt.HasText("# Overview") {
		t.Fatal("Markdown was shown as source")
	}
}

// 类型是记录上的事实：纯文本按等宽读，没有类型的记录给文件卡，不猜成
// Markdown。
func TestWorkflowArtifactPaneFollowsTheRecordedType(t *testing.T) {
	a := workflowCardApp(t)
	run := &a.state.WorkflowRuns[0]
	run.Artifacts = []contracts.WorkflowArtifact{
		{
			ID: "log", Name: "build log",
			Kind: contracts.WorkflowArtifactText, ContentType: "text/plain",
			Content: "step 1\nstep 2",
		},
		{
			ID: "file", Name: "chart.png",
			Kind: contracts.WorkflowArtifactFile, ContentType: "image/png",
			Path: "out/chart.png",
		},
		{
			ID: "untyped", Name: "main-sync-2026-11-30",
			Kind:    contracts.WorkflowArtifactText,
			Content: "# 这是一份没有类型的旧记录",
		},
	}
	for _, artifact := range run.Artifacts {
		key := run.ID + "/" + artifact.Name
		tt := ui.NewTester(func(c *ui.Context) { a.workflowArtifactView(c, key) }, 640, 480)
		tt.Frame()
		switch artifact.ID {
		case "log":
			if !tt.HasText("step 1") || !tt.HasText("step 2") {
				t.Fatalf("plain text artifact lost its body: %v", tt.Texts())
			}
		case "file":
			if !tt.HasText("image/png") || !tt.HasText("out/chart.png") {
				t.Fatalf("a binary artifact needs its metadata card: %v", tt.Texts())
			}
		case "untyped":
			// 没有类型的记录不猜成 Markdown：标记原样留下，正文仍然可读。
			if !tt.HasText("# 这是一份没有类型的旧记录") {
				t.Fatalf("an untyped record keeps its text readable: %v", tt.Texts())
			}
		}
	}
}
