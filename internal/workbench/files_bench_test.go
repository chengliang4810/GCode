package workbench

import (
	"fmt"
	"testing"

	"gcode/internal/contracts"
)

func BenchmarkFileTreeChildren(b *testing.B) {
	const project, directories, children = "project", 500, 10
	files := make([]contracts.File, 0, directories*(children+1))
	for i := range directories {
		id := fmt.Sprintf("dir-%d", i)
		files = append(files, contracts.File{ProjectID: project, ID: id, Name: id, Path: id, Kind: "directory"})
		for j := range children {
			name := fmt.Sprintf("file-%d.go", j)
			path := id + "/" + name
			files = append(files, contracts.File{ProjectID: project, ID: path, ParentID: id, Name: name, Path: path, Kind: "file"})
		}
	}
	walk := func(b *testing.B, s *State) {
		roots := s.filesIn("")
		if len(roots) != directories {
			b.Fatalf("got %d directories, want %d", len(roots), directories)
		}
		for _, dir := range roots {
			if n := len(s.filesIn(dir.ID)); n != children {
				b.Fatalf("%s has %d children, want %d", dir.ID, n, children)
			}
		}
	}
	b.Run("Rebuild", func(b *testing.B) {
		s := &State{ProjectID: project}
		s.snapshot.Files = files
		b.ReportAllocs()
		for b.Loop() {
			s.fileChildrenIndex, s.fileByID = nil, nil
			walk(b, s)
		}
	})
	b.Run("Cached", func(b *testing.B) {
		s := &State{ProjectID: project}
		s.snapshot.Files = files
		walk(b, s)
		b.ReportAllocs()
		for b.Loop() {
			walk(b, s)
		}
	})
}
