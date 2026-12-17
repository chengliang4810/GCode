package engine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/contracts"
)

func TestWorkspaceCommandsProtectCredentialPaths(t *testing.T) {
	t.Parallel()
	core := newWorkspaceFileTestEngine(t)
	project := contracts.Project{ID: "p", Path: core.storage.ConfigDirectory()}
	root, err := os.OpenRoot(project.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	core.credentialPaths = []string{filepath.Join(project.Path, "deployment", "private.txt")}
	if err := root.Mkdir("deployment", 0700); err != nil {
		t.Fatal(err)
	}
	const fixture = "test fixture"
	for _, path := range []string{"connection.json", "notes.txt"} {
		if err := root.WriteFile(path, []byte(fixture), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name, source string
		command      contracts.Command
	}{
		{"save", "connection.json", contracts.Command{Kind: "file.save", Text: "changed", Version: fileVersion([]byte(fixture))}},
		{"rename", "connection.json", contracts.Command{Kind: "file.rename", Name: "renamed.txt"}},
		{"delete", "connection.json", contracts.Command{Kind: "file.delete"}},
		{"reserved destination", "notes.txt", contracts.Command{Kind: "file.rename", Name: "pairing-code"}},
		{"reserved create", "", contracts.Command{Kind: "file.create", Path: "pairing-code"}},
		{"reserved statistics path", "", contracts.Command{Kind: "file.create", Path: statisticsFile}},
		{"protected parent", "deployment", contracts.Command{Kind: "file.rename", Name: "renamed"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := core.executeFileCommand(tc.command, project, contracts.File{Path: tc.source}, tc.source != "")
			if !errors.Is(err, errWorkspaceCredentialMutation) {
				t.Fatalf("workspace mutation = %v, want credential policy rejection", err)
			}
		})
	}
	t.Run("file identity", func(t *testing.T) {
		if err := root.Link("connection.json", "credential-alias.txt"); err != nil {
			t.Skipf("hard links unavailable: %v", err)
		}
		if err := core.checkWorkspaceMutation(root, "credential-alias.txt"); !errors.Is(err, errWorkspaceCredentialMutation) {
			t.Fatalf("credential alias mutation = %v", err)
		}
	})
	if data, err := root.ReadFile("connection.json"); err != nil || string(data) != fixture {
		t.Fatalf("protected file changed: %v", err)
	}
	for _, command := range []contracts.Command{
		{Kind: "file.create", Path: "draft.txt"},
		{Kind: "file.rename", Name: "final.txt"},
		{Kind: "file.delete"},
	} {
		file := contracts.File{Path: "draft.txt"}
		if command.Kind == "file.delete" {
			file.Path = "final.txt"
		}
		if _, err := core.executeFileCommand(command, project, file, command.Kind != "file.create"); err != nil {
			t.Fatalf("ordinary %s: %v", command.Kind, err)
		}
	}
}
