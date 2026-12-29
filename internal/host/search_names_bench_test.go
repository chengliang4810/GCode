package host

import (
	"fmt"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/workspace"
)

func BenchmarkSearchWorkspaceNames(b *testing.B) {
	for _, size := range []struct{ projects, files int }{{1, 512}, {20, 10000}} {
		b.Run(fmt.Sprintf("%dx%d", size.projects, size.files), func(b *testing.B) {
			core := &Host{Files: &workspace.Files{}}
			files := make([]contracts.File, 0, size.projects*size.files)
			for p := range size.projects {
				id := fmt.Sprint(p)
				core.state.Projects = append(core.state.Projects, contracts.Project{ID: id})
				for i := range size.files {
					name := fmt.Sprintf("file%05d.go", i)
					path := fmt.Sprintf("src/mod%d/%s", i%50, name)
					files = append(files, contracts.File{ProjectID: id, ID: id + ":" + path, Path: path, Name: name, Kind: "file"})
				}
			}
			// Alternate backing arrays to measure a first query after file replacement, excluding the scan itself.
			other := slices.Clone(files)
			for _, project := range []int{0, size.projects - 1} {
				for _, query := range []string{"file", "absent"} {
					req := contracts.WorkspaceSearchRequest{ProjectID: fmt.Sprint(project), Query: query, NamesOnly: true, FileLimit: 200}
					for _, mode := range []string{"cold", "warm"} {
						b.Run(fmt.Sprintf("project%d/%s/%s", project, query, mode), func(b *testing.B) {
							core.state.Files = files
							check := func() {
								got, err := core.SearchWorkspace(b.Context(), req)
								if err != nil || got.Truncated != (query == "file") ||
									query == "file" && (len(got.Files) != 200 || got.Files[199].FileID != files[project*size.files+199].ID) ||
									query == "absent" && len(got.Files) != 0 {
									b.Fatalf("files=%d truncated=%v err=%v", len(got.Files), got.Truncated, err)
								}
							}
							check()
							b.ReportAllocs()
							for b.Loop() {
								if mode == "cold" {
									files, other = other, files
									core.state.Files = files
									core.state.Revision++
								}
								check()
							}
						})
					}
				}
				if size.projects == 1 {
					break
				}
			}
		})
	}
}
