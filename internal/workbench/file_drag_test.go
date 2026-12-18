package workbench

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Both workspace file drag sources - the explorer tree and the search results -
// report their drag starting and ending through OnFileDrag, so a host with drop
// targets over its own hit areas, like the shell's seam handles, steps them
// aside while a file or directory travels.
func TestFileRowsReportDragActivity(t *testing.T) {
	s, _, _ := testWorkspace(t)
	s.ProjectID = "fieldnotes"
	s.SwitchSession("first")
	var heard []bool
	s.OnFileDrag = func(held bool) { heard = append(heard, held) }
	tt := ui.NewTester(s.FilesView, 286, 600)
	tt.Frame()
	drag := func(name string) {
		t.Helper()
		row, ok := tt.Find(name)
		if !ok {
			t.Fatalf("file row %q missing", name)
		}
		from := row.Center()
		heard = nil
		tt.Press(from, 0)
		tt.MoveTo(ui.Point{X: from.X + 8, Y: from.Y + 8})
		tt.Frame()
		if len(heard) != 1 || !heard[0] {
			t.Fatalf("dragging %q reported %v, want [true] while held", name, heard)
		}
		tt.Release(ui.Point{X: from.X + 8, Y: from.Y + 8})
		tt.Frame()
		if len(heard) != 2 || heard[1] {
			t.Fatalf("releasing %q reported %v, want true then false", name, heard)
		}
	}
	drag("README.md")
	if err := tt.Click("Search files"); err != nil {
		t.Fatal(err)
	}
	tt.Type("layout")
	tt.Frame()
	if len(s.search.rows) != 2 {
		t.Fatalf("fixture search returned %d rows, want 2", len(s.search.rows))
	}
	drag("layout.go")
}
