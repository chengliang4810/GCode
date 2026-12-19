package engine

import (
	"errors"
	"gcode/internal/workspace"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestProjectCredentialsStayPrivateAcrossWorkspaceViews(t *testing.T) {
	core, folder, s := linkedFileTestCore(t)
	dir := filepath.Join(folder, ".gcode")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const text = "reserved credential token"
	for _, name := range []string{"credentials.json", "mcp-credentials.json"} {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		alias := "link-" + name
		if err := os.Link(file, filepath.Join(folder, alias)); err != nil {
			t.Fatal(err)
		}
		for _, relative := range []string{".gcode/" + name, alias} {
			req := contracts.ProjectPathRequest{ProjectID: s.ProjectID, Path: relative}
			if got, err := core.PreviewProjectFile(t.Context(), req); err == nil || got.Content != "" {
				t.Fatalf("preview of %s returned protected content", relative)
			}
			if got, err := core.ReadProjectFileDownload(t.Context(), req); err == nil || len(got) > 0 {
				t.Fatalf("download of %s returned protected content", relative)
			}
			if got, err := core.ReadWorkspaceLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: s.ID, Path: relative}); err == nil || got.File.Content != "" {
				t.Fatalf("workspace link: %s", relative)
			}
			if got, err := core.ReadLinkedFile(t.Context(), contracts.LinkedFileRequest{SessionID: s.ID, Path: relative}); err == nil || got.File.Content != "" {
				t.Fatalf("local link: %s", relative)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(folder, "ordinary.txt"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	refreshProjectFilesForTest(t, core)
	got, err := core.SearchWorkspace(t.Context(), contracts.WorkspaceSearchRequest{ProjectID: s.ProjectID, Query: text, IncludeHidden: true})
	if err != nil || len(got.Content) != 1 || got.Content[0].Path != "ordinary.txt" {
		t.Fatalf("search returned %d files, want only ordinary.txt: %v", len(got.Content), err)
	}
	for _, p := range []string{".gcode", ".gcode/credentials.json", ".gcode/mcp-credentials.json", "link-credentials.json", "link-mcp-credentials.json"} {
		cmd := contracts.ChangeFile{Action: contracts.FileRename, ID: s.ProjectID + ":" + p, ProjectID: s.ProjectID, Name: "renamed"}
		if err := core.ChangeFile(t.Context(), cmd); !errors.Is(err, workspace.ErrCredentialMutation) {
			t.Fatalf("rename %s: %v", p, err)
		}
		if _, err := os.Stat(filepath.Join(folder, p)); err != nil {
			t.Fatal(err)
		}
	}
}
