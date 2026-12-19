package engine

import (
	"errors"
	sessionstore "gcode/internal/session/store"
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
		command      contracts.ChangeFile
	}{
		{"save", "connection.json", contracts.ChangeFile{Action: contracts.FileSave, Text: "changed", Version: fileVersion([]byte(fixture))}},
		{"rename", "connection.json", contracts.ChangeFile{Action: contracts.FileRename, Name: "renamed.txt"}},
		{"delete", "connection.json", contracts.ChangeFile{Action: contracts.FileDelete}},
		{"reserved destination", "notes.txt", contracts.ChangeFile{Action: contracts.FileRename, Name: "pairing-code"}},
		{"reserved create", "", contracts.ChangeFile{Action: contracts.FileCreate, Path: "pairing-code"}},
		{"reserved statistics path", "", contracts.ChangeFile{Action: contracts.FileCreate, Path: sessionstore.StatisticsFile}},
		{"protected parent", "deployment", contracts.ChangeFile{Action: contracts.FileRename, Name: "renamed"}},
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
	for _, command := range []contracts.ChangeFile{
		contracts.ChangeFile{Action: contracts.FileCreate, Path: "draft.txt"},
		contracts.ChangeFile{Action: contracts.FileRename, Name: "final.txt"},
		contracts.ChangeFile{Action: contracts.FileDelete},
	} {
		file := contracts.File{Path: "draft.txt"}
		if command.Action == contracts.FileDelete {
			file.Path = "final.txt"
		}
		if _, err := core.executeFileCommand(command, project, file, command.Action != contracts.FileCreate); err != nil {
			t.Fatalf("ordinary %d: %v", command.Action, err)
		}
	}
}
