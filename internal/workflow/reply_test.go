package workflow

import (
	"testing"

	"gcode/internal/contracts"
)

func TestParseActorReplyRequiresArtifactContent(t *testing.T) {
	reply := ParseActorReply(ArtifactMarker + "Title only" + ArtifactMarker + "\n" +
		ArtifactMarker + "Report.md\n# Overview\n| A | B |" + ArtifactMarker + "\n" +
		ArtifactMarker + "Summary|One line" + ArtifactMarker)
	if len(reply.Artifacts) != 2 ||
		reply.Artifacts[0] != (ArtifactDraft{Kind: contracts.WorkflowArtifactText, Name: "Report.md", Content: "# Overview\n| A | B |"}) ||
		reply.Artifacts[1] != (ArtifactDraft{Kind: contracts.WorkflowArtifactText, Name: "Summary", Content: "One line"}) {
		t.Fatalf("unexpected artifacts: %#v", reply.Artifacts)
	}
}

// 文件产物只带路径：字节由宿主在发布时读取，名字缺省用文件名。
func TestParseActorReplyReadsFileArtifacts(t *testing.T) {
	reply := ParseActorReply(ArtifactFileMarker + "out/book.pdf|The book" + ArtifactFileMarker + "\n" +
		ArtifactFileMarker + "reports/summary.md" + ArtifactFileMarker)
	if len(reply.Artifacts) != 2 {
		t.Fatalf("expected two file artifacts, got %#v", reply.Artifacts)
	}
	if reply.Artifacts[0] != (ArtifactDraft{Kind: contracts.WorkflowArtifactFile, Name: "The book", Path: "out/book.pdf"}) {
		t.Fatalf("named file artifact: %#v", reply.Artifacts[0])
	}
	if reply.Artifacts[1] != (ArtifactDraft{Kind: contracts.WorkflowArtifactFile, Name: "summary.md", Path: "reports/summary.md"}) {
		t.Fatalf("a file artifact without a name uses the file name: %#v", reply.Artifacts[1])
	}
}

// 两种标记可以在同一条回复里并存，各自只认自己的那一段。
func TestParseActorReplyKeepsBothArtifactKinds(t *testing.T) {
	reply := ParseActorReply(ArtifactMarker + "Notes|# Hi" + ArtifactMarker + "\n" +
		ArtifactFileMarker + "out/chart.png" + ArtifactFileMarker)
	if len(reply.Artifacts) != 2 ||
		reply.Artifacts[0] != (ArtifactDraft{Kind: contracts.WorkflowArtifactFile, Name: "chart.png", Path: "out/chart.png"}) ||
		reply.Artifacts[1] != (ArtifactDraft{Kind: contracts.WorkflowArtifactText, Name: "Notes", Content: "# Hi"}) {
		t.Fatalf("unexpected artifacts: %#v", reply.Artifacts)
	}
}
