package engine

import (
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workflow"
)

// workflowArtifactTestCore 装配一个带工作目录的运行，让发布只碰临时目录。
func workflowArtifactTestCore(t *testing.T) (*Engine, string) {
	t.Helper()
	core := openStorageTestCore(t, t.TempDir())
	t.Cleanup(func() { _ = core.Close() })
	workspace := t.TempDir()
	core.mu.Lock()
	core.state.Sessions = append(core.state.Sessions, contracts.Session{ID: "session-1", CWD: workspace})
	core.state.WorkflowRuns = []contracts.WorkflowRun{{
		ID: "run-1", SessionID: "session-1", Status: contracts.WorkflowStatusRunning,
		Phases: []contracts.WorkflowPhase{{ID: "phase-1", Status: contracts.WorkflowPhaseRunning}},
	}}
	core.mu.Unlock()
	return core, workspace
}

func publishedWorkflowArtifacts(t *testing.T, core *Engine) []contracts.WorkflowArtifact {
	t.Helper()
	run, ok := core.workflowRunView("run-1")
	if !ok {
		t.Fatal("run disappeared")
	}
	return run.Artifacts
}

// 内容产物的正文就是实例写的 Markdown：类型在发布时定下，不等界面猜后缀。
func TestPublishWorkflowArtifactMarksContentAsMarkdown(t *testing.T) {
	core, _ := workflowArtifactTestCore(t)
	core.publishWorkflowArtifacts("run-1", contracts.WorkflowActor{ID: "actor-1"}, []workflow.ArtifactDraft{{
		Kind: contracts.WorkflowArtifactText, Name: "main-sync", Content: "# 同步\n\n| 项 | 值 |\n| --- | --- |\n| 结果 | 通过 |",
	}})
	artifacts := publishedWorkflowArtifacts(t, core)
	if len(artifacts) != 1 {
		t.Fatalf("expected one artifact, got %#v", artifacts)
	}
	artifact := artifacts[0]
	if artifact.Kind != contracts.WorkflowArtifactText || artifact.ContentType != workflow.ContentTypeMarkdown {
		t.Fatalf("a content artifact is Markdown by definition: %+v", artifact)
	}
	if artifact.Content == "" || artifact.Size == 0 || artifact.Primary {
		t.Fatalf("content artifact lost its body: %+v", artifact)
	}
}

// 文本类文件产物留下解码后的正文；二进制产物把字节复制进数据目录并留引用。
func TestPublishWorkflowArtifactReadsWorkspaceFiles(t *testing.T) {
	core, workspace := workflowArtifactTestCore(t)
	if err := os.MkdirAll(filepath.Join(workspace, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "out", "notes.md"), []byte("# Notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "out", "chart.png"), []byte("not really a png"), 0o644); err != nil {
		t.Fatal(err)
	}
	core.publishWorkflowArtifacts("run-1", contracts.WorkflowActor{ID: "actor-1"}, []workflow.ArtifactDraft{
		{Kind: contracts.WorkflowArtifactFile, Name: "notes", Path: "out/notes.md"},
		{Kind: contracts.WorkflowArtifactFile, Name: "chart", Path: "out/chart.png"},
	})
	artifacts := publishedWorkflowArtifacts(t, core)
	if len(artifacts) != 2 {
		t.Fatalf("expected two file artifacts, got %#v", artifacts)
	}
	if artifacts[0].ContentType != workflow.ContentTypeMarkdown || artifacts[0].Content != "# Notes\n" || artifacts[0].AssetRef != "" {
		t.Fatalf("a Markdown file stays text: %+v", artifacts[0])
	}
	if artifacts[1].ContentType != "image/png" || artifacts[1].Content != "" || artifacts[1].AssetRef == "" {
		t.Fatalf("a binary file keeps its bytes: %+v", artifacts[1])
	}
	if data, err := os.ReadFile(artifacts[1].AssetRef); err != nil || string(data) != "not really a png" {
		t.Fatalf("binary artifact was not copied: %v %q", err, data)
	}
}

// 越界路径一律拒绝：一条软链不能把工作区外的文件变成一张卡片。
func TestPublishWorkflowArtifactRejectsPathsOutsideTheWorkspace(t *testing.T) {
	core, workspace := workflowArtifactTestCore(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("private"), 0o644); err != nil {
		t.Fatal(err)
	}
	core.publishWorkflowArtifacts("run-1", contracts.WorkflowActor{ID: "actor-1"}, []workflow.ArtifactDraft{
		{Kind: contracts.WorkflowArtifactFile, Name: "escape", Path: "../" + filepath.Base(secret)},
	})
	if artifacts := publishedWorkflowArtifacts(t, core); len(artifacts) != 0 {
		t.Fatalf("a path outside the workspace was published: %#v", artifacts)
	}
	if data, err := os.ReadFile(filepath.Join(workspace, "..", filepath.Base(secret))); err == nil && string(data) == "private" {
		t.Fatal("the private file must not be reachable through the run")
	}
}

// 一项被拒绝不拦下同一回复里的其他产物，也不在记录里留下半条。
func TestPublishWorkflowArtifactKeepsTheOtherDrafts(t *testing.T) {
	core, _ := workflowArtifactTestCore(t)
	core.publishWorkflowArtifacts("run-1", contracts.WorkflowActor{ID: "actor-1"}, []workflow.ArtifactDraft{
		{Kind: contracts.WorkflowArtifactFile, Name: "missing", Path: "nowhere.md"},
		{Kind: contracts.WorkflowArtifactText, Name: "report", Content: "# Report"},
	})
	artifacts := publishedWorkflowArtifacts(t, core)
	if len(artifacts) != 1 || artifacts[0].Name != "report" || artifacts[0].Primary {
		t.Fatalf("the readable draft should survive a rejected one: %#v", artifacts)
	}
}

func TestPublishWorkflowArtifactUsesExplicitPrimary(t *testing.T) {
	core, _ := workflowArtifactTestCore(t)
	actor := contracts.WorkflowActor{ID: "actor-1"}
	publish := func(text string) {
		core.publishWorkflowArtifacts("run-1", actor, workflow.ParseActorReply(text).Artifacts)
	}
	publish("<<workflow:artifact>>before|Baseline<<workflow:artifact>>")
	publish("<<workflow:artifact>>notes|Notes<<workflow:artifact>>")
	if _, ok := workflow.PrimaryArtifact(publishedWorkflowArtifacts(t, core)); ok {
		t.Fatal("multiple unmarked artifacts have no preview")
	}
	reply := workflow.ParseActorReply("Checks passed.\n" +
		"<<workflow:artifact>>closeout|Final report<<workflow:artifact>>\n" +
		"<<workflow:artifact:primary>>closeout<<workflow:artifact:primary>>")
	if reply.Text != "Checks passed." {
		t.Fatalf("unexpected reply text %q", reply.Text)
	}
	core.publishWorkflowArtifacts("run-1", actor, reply.Artifacts)
	publish("<<workflow:artifact>>notes|New notes<<workflow:artifact>>" +
		"<<workflow:artifact:primary>>notes<<workflow:artifact:primary>>")
	publish("<<workflow:artifact>>closeout|Updated report<<workflow:artifact>>")
	primary, ok := workflow.PrimaryArtifact(publishedWorkflowArtifacts(t, core))
	if !ok || primary.Name != "closeout" || primary.Content != "Updated report" {
		t.Fatalf("explicit primary should follow its latest publication: %+v", primary)
	}
}
