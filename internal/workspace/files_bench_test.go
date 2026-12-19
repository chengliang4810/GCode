package workspace

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkCollectProjectFiles(b *testing.B) {
	root := b.TempDir()
	for dir := range 24 {
		folder := filepath.Join(root, "nested-directory-for-project-index", fmt.Sprintf("directory-%03d", dir))
		if err := os.MkdirAll(folder, 0700); err != nil {
			b.Fatal(err)
		}
		for i := range 64 {
			if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("project-source-file-%04d.txt", i)), nil, 0600); err != nil {
				b.Fatal(err)
			}
		}
	}
	project := contracts.Project{ID: "project-benchmark-file-index", Path: root}
	b.ReportAllocs()
	for b.Loop() {
		files, err := Scan(b.Context(), project)
		if err != nil {
			b.Fatal(err)
		}
		runtime.KeepAlive(files)
	}
}

func BenchmarkWorkspaceSearch(b *testing.B) {
	b.Run("Names", func(b *testing.B) {
		core := &Files{config: b.TempDir()}
		var state contracts.Snapshot
		files := make([]contracts.File, 50000)
		for i := range files {
			name := fmt.Sprintf("data-%05d.txt", i)
			files[i] = contracts.File{ID: "p:" + name, ProjectID: "p", Name: name, Path: "nested/" + name, Kind: "file"}
		}
		state.Files = files
		request := contracts.WorkspaceSearchRequest{ProjectID: "p", Query: "data-49999", NamesOnly: true}
		b.ReportAllocs()
		for b.Loop() {
			got, err := searchFiles(b.Context(), core, &state, request)
			if err != nil || len(got.Files) != 1 {
				b.Fatalf("got %d names, err=%v", len(got.Files), err)
			}
		}
	})
	b.Run("Content", func(b *testing.B) {
		core := &Files{config: b.TempDir()}
		var state contracts.Snapshot
		project := contracts.Project{ID: "p", Path: b.TempDir()}
		payload := strings.Repeat("package benchmark\n", 1800)
		const count = 160
		for i := range count {
			content := payload
			if i == count-1 {
				content += "find the needle\n"
			}
			if err := os.WriteFile(filepath.Join(project.Path, fmt.Sprintf("data-%04d.txt", i)), []byte(content), 0600); err != nil {
				b.Fatal(err)
			}
		}
		files, err := Scan(b.Context(), project)
		if err != nil {
			b.Fatal(err)
		}
		state = contracts.Snapshot{Projects: []contracts.Project{project}, Files: files}
		request := contracts.WorkspaceSearchRequest{ProjectID: "p", Query: "needle"}
		b.ReportAllocs()
		b.SetBytes(int64(len(payload) * count))
		for b.Loop() {
			got, err := searchFiles(b.Context(), core, &state, request)
			if err != nil || len(got.Content) != 1 || got.Truncated {
				b.Fatalf("got %d matches, partial=%v err=%v", len(got.Content), got.Truncated, err)
			}
		}
	})
}
